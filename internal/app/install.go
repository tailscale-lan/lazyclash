package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
)

func copyBinary(ctx context.Context, src, dest string) error {
	info, err := os.Stat(src)
	if err != nil {
		return diag.New("diagnostic.install.localRead", "cannot read local Mihomo binary")
	}
	if !info.Mode().IsRegular() || info.Size() > 256<<20 {
		return diag.New("diagnostic.install.localRegular", "local binary must be a regular file at most 256 MiB")
	}
	in, err := os.Open(src)
	if err != nil {
		return diag.New("diagnostic.install.localOpen", "cannot open local Mihomo binary")
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		return err
	}
	defer out.Close()
	buf := make([]byte, 128<<10)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := in.Read(buf)
		if n > 0 {
			if _, err := out.Write(buf[:n]); err != nil {
				return err
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return diag.New("diagnostic.install.localCopy", "cannot copy local Mihomo binary")
		}
	}
	return out.Sync()
}

func (a *App) installFreshLocked(ctx context.Context, stagedBin, version string, progress func(string)) (result error) {
	if err := a.requireService(); err != nil {
		return err
	}
	if err := a.Service.Check(ctx); err != nil {
		return err
	}
	if err := a.Service.Available(ctx); err != nil {
		return err
	}
	final := filepath.Join(a.Home, "installation")
	if _, err := os.Lstat(final); !errors.Is(err, os.ErrNotExist) {
		return diag.New("diagnostic.install.exists", "installation path already exists; refusing to overwrite")
	}
	if err := a.checkControlSocketLength(); err != nil {
		return err
	}
	m := manifest{Backend: a.backendName(), ID: randomID(), Service: a.Name, Version: version, Secret: NewControllerSecret(), Port: defaultMixedPort, Applied: "default"}
	// Installation writes and validates files but does not open runtime ports.
	// Occupied defaults can be changed in Settings before the first start.
	stage, err := a.stageFreshInstallation(ctx, m, stagedBin, progress)
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage.path)
	raw, err := json.Marshal(installJournal{manifest: stage.manifest, Tree: stage.tree})
	if err != nil {
		return err
	}
	journal := filepath.Join(a.Home, "install-pending.json")
	if err := a.bindUserInstance(); err != nil {
		return err
	}
	installed := false
	defer func() {
		if !installed {
			c, cancel := cleanupContext()
			defer cancel()
			if err := a.recoverInstall(c, raw); err != nil {
				result = errors.Join(result, diag.New("diagnostic.install.recoveryPending", "installation recovery remains pending: %w", err))
			} else if _, err := os.Lstat(final); errors.Is(err, os.ErrNotExist) {
				result = errors.Join(result, a.releaseUserInstance())
			}
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := store.Replace(journal, raw, nil, 0600); err != nil {
		return err
	}
	if err := os.Rename(stage.path, final); err != nil {
		return errors.Join(err, store.Remove(journal, raw))
	}
	if err := store.SyncDir(a.Home); err != nil {
		return err
	}
	if progress != nil {
		progress("Registering the core manager…")
	}
	if err := a.registerService(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := store.Remove(journal, raw); err != nil {
		return err
	}
	installed = true
	a.retainGenerations("", stage.generation)
	if progress != nil {
		progress("Mihomo installed.")
	}
	return nil
}

type stagedInstallation struct {
	path       string
	manifest   manifest
	tree       map[string]string
	generation generationFiles
}

// stageFreshInstallation builds a complete installation around the verified
// binary. The caller owns the returned private tree and registers the service.
func (a *App) stageFreshInstallation(ctx context.Context, m manifest, stagedBin string, progress func(string)) (stagedInstallation, error) {
	stage, err := os.MkdirTemp(a.Home, ".install-*")
	if err != nil {
		return stagedInstallation{}, err
	}
	prepared := false
	defer func() {
		if !prepared {
			_ = os.RemoveAll(stage)
		}
	}()
	if err := a.systemDirectory(stage); err != nil {
		return stagedInstallation{}, err
	}
	bin := filepath.Join(stage, "mihomo")
	if progress != nil {
		progress("Copying and validating local Mihomo binary…")
	}
	if err := copyBinary(ctx, stagedBin, bin); err != nil {
		return stagedInstallation{}, err
	}
	if err := a.systemFile(bin, 0750); err != nil {
		return stagedInstallation{}, err
	}
	record, err := json.Marshal(service.InstanceRecord{ID: m.ID, Backend: m.Backend, TUNKey: randomID() + randomID()})
	if err != nil {
		return stagedInstallation{}, err
	}
	if err := store.Replace(filepath.Join(stage, service.InstanceFile), record, nil, 0600); err != nil {
		return stagedInstallation{}, err
	}
	if _, systemd := a.Service.(*service.Systemd); a.systemService() != nil || systemd {
		executable, err := os.Executable()
		if err != nil {
			return stagedInstallation{}, err
		}
		if runtime.GOOS == "linux" {
			// Copy the running image even if its original, user-owned pathname
			// has been replaced since sudo started this process.
			executable = "/proc/self/exe"
		}
		lifecycle := filepath.Join(stage, "lazyclash")
		if err := copyBinary(ctx, executable, lifecycle); err != nil {
			return stagedInstallation{}, err
		}
		m.LifecycleSHA, err = fileDigest(lifecycle)
		if err != nil {
			return stagedInstallation{}, err
		}
	}
	m.BinarySHA, err = fileDigest(bin)
	if err != nil {
		return stagedInstallation{}, err
	}
	lib, _, err := a.library().Load()
	if err != nil {
		return stagedInstallation{}, err
	}
	recipe, _, err := a.recipeRecord(lib, "default")
	if err != nil {
		return stagedInstallation{}, err
	}
	m.Build = &recipe
	m.accessRules = mihomo.AccessRules{LANAllowedIPs: mihomo.DefaultLANAllowedIPs}
	m.Mode = mihomo.DefaultMode
	m.CoreSettings = mihomo.DefaultGeneralSettings()
	saved, _, err := prefs.Read(a.SettingsDir)
	if err != nil {
		return stagedInstallation{}, err
	}
	m.Bypass = saved.BypassRules.CommonBypass
	built, err := a.buildProfileRecipe(ctx, recipe, m, false)
	if err != nil {
		return stagedInstallation{}, err
	}
	cfg := built.config
	m.EditNotices = built.notices
	m.GeoSources, err = mihomo.GeoSources(cfg)
	if err != nil {
		return stagedInstallation{}, err
	}
	generation, err := a.createGeneration(stage, m, cfg)
	if err != nil {
		return stagedInstallation{}, err
	}
	if err := store.Dir(filepath.Join(stage, "runtime")); err != nil {
		return stagedInstallation{}, err
	}
	if err := a.systemRuntime(filepath.Join(stage, "runtime")); err != nil {
		return stagedInstallation{}, err
	}
	if progress != nil {
		progress("Validating runtime configuration…")
	}
	if err := a.validateBinaryConfig(ctx, bin, filepath.Join(stage, generation.target, "config.yaml"), filepath.Join(stage, "runtime")); err != nil {
		return stagedInstallation{}, err
	}
	if err := store.Switch(filepath.Join(stage, "current"), generation.target, ""); err != nil {
		return stagedInstallation{}, err
	}
	if err := ctx.Err(); err != nil {
		return stagedInstallation{}, err
	}
	tree, err := installationTree(stage)
	if err != nil {
		return stagedInstallation{}, err
	}
	prepared = true
	return stagedInstallation{path: stage, manifest: m, tree: tree, generation: generation}, nil
}
