// Package bundle serves the Rain Core build and GEO databases embedded in a
// packaged client, so a first installation needs no network access.
package bundle

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
)

const maxGeoSize = 64 << 20

// File is one gzip member. SHA256 covers the stored bytes for the core, which
// match the published release asset, and the unpacked database for GEO files.
type File struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type manifest struct {
	Version string          `json:"version"`
	Arch    string          `json:"arch"`
	Core    File            `json:"core"`
	Geo     map[string]File `json:"geo"`
}

type Bundle struct {
	files    fs.FS
	manifest manifest
}

// New reads the manifest written by scripts/fetch-bundle.py.
func New(files fs.FS) (*Bundle, error) {
	raw, err := fs.ReadFile(files, "manifest.json")
	if err != nil {
		return nil, err
	}
	b := &Bundle{files: files}
	if err := json.Unmarshal(raw, &b.manifest); err != nil {
		return nil, err
	}
	if b.manifest.Version == "" || b.manifest.Core.Name == "" || b.manifest.Arch == "" {
		return nil, errors.New("incomplete bundle manifest")
	}
	return b, nil
}

// Embedded returns nil when this client was built without the bundle, or for
// another architecture. Callers then use the online release.
var Embedded = sync.OnceValue(func() *Bundle {
	if embedded == nil {
		return nil
	}
	b, err := New(embedded)
	if err != nil || b.manifest.Arch != runtime.GOARCH {
		return nil
	}
	return b
})

// Core describes the embedded asset like a resolved online release.
func (b *Bundle) Core() release.Info {
	m := b.manifest
	return release.Info{Version: m.Version, Asset: m.Core.Name, URL: release.AssetURL(m.Version, m.Core.Name),
		Size: m.Core.Size, Platform: "linux/" + m.Arch, Bundled: true}
}

func (b *Bundle) ExtractCore(ctx context.Context, dest string, info release.Info, progress func(download.Progress)) error {
	if info != b.Core() {
		return diag.New("diagnostic.bundle.changed", "the bundled core differs from the reviewed version; prepare installation again")
	}
	f, err := b.files.Open("core.gz")
	if err != nil {
		return damaged()
	}
	defer f.Close()
	// Files from embed.FS and os.DirFS are seekable.
	archive, ok := f.(io.ReadSeeker)
	if !ok {
		return damaged()
	}
	return release.Unpack(ctx, dest, archive, info, b.manifest.Core.SHA256, progress)
}

// HasGeo reports whether the default database of this kind is embedded.
func (b *Bundle) HasGeo(kind string) bool {
	_, ok := b.manifest.Geo[kind]
	return ok
}

// ExtractGeo has the contract of geodata.Download: dest must not exist yet.
func (b *Bundle) ExtractGeo(ctx context.Context, kind, dest string, progress func(download.Progress)) error {
	entry, ok := b.manifest.Geo[kind]
	if !ok {
		return diag.New("diagnostic.geo.seedKind", "unsupported default GEO asset")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	packed, err := b.files.Open(kind + ".gz")
	if err != nil {
		return damaged()
	}
	defer packed.Close()
	gz, err := gzip.NewReader(packed)
	if err != nil {
		return damaged()
	}
	defer gz.Close()
	file, err := os.CreateTemp(filepath.Dir(dest), ".geo-bundle-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	report := func(p download.Progress) {
		if progress != nil {
			progress(p)
		}
	}
	h := sha256.New()
	initial := download.Progress{Stage: "geodata", Detail: entry.Name, Total: entry.Size}
	report(initial)
	writer := download.NewProgressWriter(io.MultiWriter(file, h), time.Now(), initial, report)
	n, err := io.Copy(writer, io.LimitReader(gz, maxGeoSize+1))
	if err := ctx.Err(); err != nil {
		return err
	}
	if writer.WriteError() != nil {
		return writer.WriteError()
	}
	if err != nil || n != entry.Size || hex.EncodeToString(h.Sum(nil)) != entry.SHA256 {
		return damaged()
	}
	report(download.Progress{Stage: "geodata", Detail: entry.Name, Downloaded: n, Total: n})
	if err := errors.Join(file.Sync(), file.Close()); err != nil {
		return err
	}
	if err := geodata.Validate(ctx, kind, file.Name()); err != nil {
		return err
	}
	return os.Link(file.Name(), dest)
}

func damaged() error {
	return diag.New("diagnostic.bundle.damaged", "the files bundled with lazyclash are damaged; reinstall lazyclash")
}
