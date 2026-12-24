package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata"
)

type geoCandidate struct {
	Data          string
	Before, After map[string]string // Runtime filenames, including case and MMDB aliases, to content hashes.
	Sources       map[string]string // Logical database type to source identity.
	stage         string
	assetFreeSHA  string // For the exact validation input, never a list of private paths.
}

func (c *geoCandidate) Close() {
	if c != nil {
		_ = os.RemoveAll(c.stage)
	}
}

func geoFileKind(name string) string {
	switch {
	case strings.EqualFold(name, "Country.mmdb"), strings.EqualFold(name, "geoip.db"), strings.EqualFold(name, "geoip.metadb"):
		return "mmdb"
	case strings.EqualFold(name, "GeoIP.dat"):
		return "geoip"
	case strings.EqualFold(name, "GeoSite.dat"):
		return "geosite"
	case strings.EqualFold(name, "ASN.mmdb"):
		return "asn"
	}
	return ""
}

const geoStagePrefix = ".validate-geo-"
const geoStageOwner = "lazyclash isolated validation v1\n"

// The management lock excludes ongoing candidate preparation. An interrupted
// validator's data never participates in recovery of a published generation.
func (a *App) cleanGeoCandidates() error {
	items, err := os.ReadDir(a.Home)
	if err != nil {
		return err
	}
	for _, item := range items {
		if !item.IsDir() || !strings.HasPrefix(item.Name(), geoStagePrefix) {
			continue
		}
		dir := filepath.Join(a.Home, item.Name())
		f, err := os.OpenFile(filepath.Join(dir, "owner"), os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
		if err != nil {
			continue
		}
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(geoStageOwner)) {
			f.Close()
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(f, int64(len(geoStageOwner))+1))
		f.Close()
		if err == nil && string(raw) == geoStageOwner {
			if err := os.RemoveAll(dir); err != nil {
				return err
			}
		}
	}
	return nil
}

// prepareGeoCandidate validates once against private bytes. Its caller either
// discards them (for a preview) or publishes precisely the files -t used.
func (a *App) prepareGeoCandidate(ctx context.Context, bin string, m manifest, cfg []byte) (*geoCandidate, error) {
	sources, err := mihomo.GeoSources(cfg)
	if err != nil {
		return nil, err
	}
	_, _, live := a.paths()
	before, err := hashGeoFiles(ctx, live)
	if err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp(a.Home, geoStagePrefix)
	if err != nil {
		return nil, err
	}
	c := &geoCandidate{stage: stage, Data: filepath.Join(stage, "data"), Before: before, Sources: sources}
	ready := false
	defer func() {
		if !ready {
			c.Close()
		}
	}()
	if err := os.WriteFile(filepath.Join(stage, "owner"), []byte(geoStageOwner), 0600); err != nil {
		return nil, err
	}
	if err := os.Mkdir(c.Data, 0700); err != nil {
		return nil, err
	}
	if err := a.systemRuntime(c.Data); err != nil {
		return nil, err
	}
	if err := a.systemDirectory(stage); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(live)
	if err != nil {
		return nil, err
	}
	var paths []string
	inherited := make(map[string]string)
	for _, entry := range entries {
		name := entry.Name()
		if kind := geoFileKind(name); kind != "" {
			if m.GeoSources[kind] != sources[kind] {
				continue
			}
			inherited[name] = before[name]
		}
		// The profile cache is process-owned and may be mid-write. Sockets and
		// other device nodes are not inputs to a configuration parse.
		if name == "cache.db" || name == ".cache" || !(entry.Type().IsRegular() || entry.IsDir() || entry.Type() == os.ModeSymlink) {
			continue
		}
		paths = append(paths, filepath.Join(live, name))
	}
	probe, err := a.executionContext(ctx)
	if err != nil {
		return nil, err
	}
	if err := mihomo.CopyValidationAssets(probe, paths, c.Data); err != nil {
		return nil, err
	}
	if err := prepareValidationLinks(live, c.Data); err != nil {
		return nil, err
	}
	copied, err := hashGeoFiles(ctx, c.Data)
	if err != nil {
		return nil, err
	}
	if !maps.Equal(copied, inherited) {
		return nil, diag.New("diagnostic.geo.changed", "GEO data changed during validation")
	}
	// A corrupt unused database must not block MATCH-only profiles. Let -t
	// reacquire a corrupt inherited MMDB only when the candidate needs it.
	for name := range copied {
		if kind := geoFileKind(name); kind == "mmdb" || kind == "asn" {
			_, err := inspectGeoFile(ctx, c.Data, name, true)
			if errors.Is(err, errInvalidGeoMMDB) {
				err = os.Remove(filepath.Join(c.Data, name))
			}
			if err != nil {
				return nil, err
			}
		}
	}
	if err := a.addBundledGeo(ctx, cfg, c); err != nil {
		return nil, err
	}
	if err := a.validateGeoCandidateConfig(ctx, bin, cfg, c); err != nil {
		return nil, err
	}
	c.After, err = inspectGeoFiles(ctx, c.Data, true)
	if err != nil {
		return nil, err
	}
	ready = true
	return c, nil
}

// addBundledGeo supplies missing databases that the configuration refers to.
// An installation from a local binary has none, and may have no network.
func (a *App) addBundledGeo(ctx context.Context, cfg []byte, c *geoCandidate) error {
	if a.Bundle == nil {
		return nil
	}
	defaults, err := mihomo.GeoSources([]byte("{}"))
	if err != nil {
		return err
	}
	present, err := hashGeoFiles(ctx, c.Data)
	if err != nil {
		return err
	}
	existing := make(map[string]bool)
	for name := range present {
		existing[geoFileKind(name)] = true
	}
	needed, err := mihomo.ReferencedGeo(cfg)
	if err != nil {
		return err
	}
	for _, asset := range geodata.Defaults() {
		if !needed[asset.Kind] || existing[asset.Kind] || c.Sources[asset.Kind] != defaults[asset.Kind] || !a.Bundle.HasGeo(asset.Kind) {
			continue
		}
		path := filepath.Join(c.Data, asset.Filename)
		if err := a.Bundle.ExtractGeo(ctx, asset.Kind, path, nil); err != nil {
			return err
		}
		if err := a.systemFile(path, 0640); err != nil {
			return err
		}
	}
	return nil
}

// Use the same candidate-relative configuration for the incoming core and
// any second pass that checks whether rollback can use these exact files.
func (a *App) validateGeoCandidateConfig(ctx context.Context, bin string, cfg []byte, c *geoCandidate) error {
	_, _, live := a.paths()
	raw, assets, err := mihomo.ValidationConfig(cfg, live)
	if err != nil {
		return err
	}
	c.assetFreeSHA = ""
	if len(assets) == 0 {
		c.assetFreeSHA = digest(cfg)
	}
	config := filepath.Join(c.stage, "config.yaml")
	if err := os.WriteFile(config, raw, 0600); err != nil {
		return err
	}
	if err := a.systemFile(config, 0640); err != nil {
		return err
	}
	return a.validateBinaryConfig(ctx, bin, config, c.Data)
}

// cp -P preserves links without following them. Rebase links to the original
// runtime before checking chains, since an earlier link can refer to a later one.
func prepareValidationLinks(live, dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	var links []string
	err = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type() != os.ModeSymlink {
			return nil
		}
		target, err := root.Readlink(path)
		if err != nil {
			return err
		}
		if filepath.IsAbs(target) {
			rel, err := filepath.Rel(live, target)
			if err != nil || !filepath.IsLocal(rel) {
				return invalidValidationLink()
			}
			target, err = filepath.Rel(filepath.Dir(path), rel)
			if err != nil {
				return err
			}
			if err := root.Remove(path); err != nil {
				return err
			}
			if err := root.Symlink(target, path); err != nil {
				return err
			}
		}
		links = append(links, path)
		return nil
	})
	if err != nil {
		return err
	}
	for _, link := range links {
		_, err := root.Stat(link)
		if errors.Is(err, fs.ErrNotExist) {
			// The target may be an optional asset from a previous profile. The
			// candidate must still fail if Mihomo tries to open the missing input.
			if err := root.Remove(link); err != nil {
				return err
			}
		} else if err != nil {
			return invalidValidationLink()
		}
	}
	return nil
}

func invalidValidationLink() error {
	return diag.New("diagnostic.geo.assetLink", "a runtime asset link cannot be resolved inside the isolated validation directory")
}

func hashGeoFiles(ctx context.Context, data string) (map[string]string, error) {
	return inspectGeoFiles(ctx, data, false)
}

func inspectGeoFiles(ctx context.Context, data string, verify bool) (map[string]string, error) {
	root, err := os.OpenRoot(data)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	hashes := make(map[string]string)
	for _, entry := range entries {
		name := entry.Name()
		kind := geoFileKind(name)
		if kind == "" {
			continue
		}
		hash, err := inspectGeoFile(ctx, data, name, verify && (kind == "mmdb" || kind == "asn"))
		if err != nil {
			return nil, err
		}
		hashes[name] = hash
	}
	return hashes, ctx.Err()
}

var errInvalidGeoDAT = errors.New("invalid GEO database entries")

var errInvalidGeoMMDB = diag.New("diagnostic.geo.mmdb", "invalid or oversized GEO MaxMind database")

// GEO files are direct children of a directory anchored by the private
// installation or stage parent. Reject the final symlink at open time.
func inspectGeoFile(ctx context.Context, dir, name string, verify bool) (string, error) {
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return "", diag.New("diagnostic.geo.file", "GEO assets must be regular files without links")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || stat.Nlink != 1 {
		return "", diag.New("diagnostic.geo.file", "GEO assets must be regular files without links")
	}
	h := sha256.New()
	reader := geoContextReader{ctx, f}
	if verify {
		// The core may report success after downloading an invalid MMDB on
		// its second initialization attempt. Open these bytes independently.
		const limit = 256 << 20
		if info.Size() > limit {
			return "", errInvalidGeoMMDB
		}
		raw, err := io.ReadAll(io.LimitReader(io.TeeReader(reader, h), limit+1))
		if err != nil {
			return "", err
		}
		if len(raw) > limit {
			return "", errInvalidGeoMMDB
		}
		kind := geoFileKind(name)
		if kind == "geosite" || kind == "geoip" {
			if !geodata.ValidDAT(ctx, kind, raw) {
				if ctx.Err() != nil {
					return "", ctx.Err()
				}
				return "", errInvalidGeoDAT
			}
		} else if !geodata.ValidMMDB(ctx, kind, raw) {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", errInvalidGeoMMDB
		}
	} else if _, err := io.Copy(h, reader); err != nil {
		return "", err
	}
	now, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !now.ModTime().Equal(info.ModTime()) || now.Size() != info.Size() {
		return "", diag.New("diagnostic.geo.changed", "GEO data changed during validation")
	}
	return hex.EncodeToString(h.Sum(nil)), ctx.Err()
}

type geoContextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r geoContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}
