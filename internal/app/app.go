// Package app implements the use cases shared by the TUI and CLI.
package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/bundle"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
)

// DefaultService is overridden at link time only by the competing system instance in scope tests.
var DefaultService = "lazyclash-mihomo"

type Services interface {
	BackendName() string
	Check(context.Context) error
	Available(context.Context) error
	Registration() (service.Registration, error)
	VerifyRemoved(context.Context) error
	Inspect(context.Context) (service.Status, error)
	service.Managed
}

type App struct {
	Home, Name, SettingsDir string
	userBinding             string
	Service                 Services
	PlatformError           error
	// Replacements are narrow seams for deterministic business/HTTP tests.
	Version         func(context.Context, string) (string, error)
	Validate        func(context.Context, string, string, string) error
	HTTP            *http.Client
	controlClient   func(manifest) controller.Client
	tunNetwork      func(string, string) (tunControl, error)
	proxyMutations  proxyMutations
	CheckPorts      func(controller string, mixedPort int) error
	ProbeProxy      func(context.Context, int) error
	ProbeUDP        func(int, []int) bool
	Resolve         func(context.Context, string, download.Config) (release.Info, error)
	QueryLatest     func(context.Context, mihomo.Channel, download.Config) (string, error)
	DownloadRelease func(context.Context, string, release.Info, download.Config, func(download.Progress)) error
	DownloadGeo     func(context.Context, string, string, download.Config, func(download.Progress)) error
	TestFile        func(context.Context, release.Info, download.Config) error
	DiskSpace       func(string) (uint64, error)
	Bundle          *bundle.Bundle // Nil when this client carries no offline files.
}

func New(home, name string) (*App, error) {
	defaultUser := home == "" && name == "" && runtime.GOOS == "linux" && os.Geteuid() != 0
	if name == "" {
		name = DefaultService
	}
	if !service.ValidName(name) {
		return nil, diag.New("diagnostic.app.serviceName", "invalid lazyclash service name")
	}
	root, err := store.HomeForService(home, name)
	if err != nil {
		return nil, err
	}
	settingsDir, err := prefs.Directory(home, root)
	if err != nil {
		return nil, err
	}
	svc, platformErr := selectCoreManager(root, name)
	if platformErr != nil && runtime.GOOS == "linux" {
		return nil, platformErr
	}
	a := &App{Home: root, SettingsDir: settingsDir, Name: name, Service: svc, PlatformError: platformErr, Version: mihomo.BinaryVersion, Validate: mihomo.Validate, Bundle: bundle.Embedded()}
	if defaultUser {
		if err := a.resolveUserBinding(); err != nil {
			return nil, err
		}
	}
	return a, nil
}

// Only a new installation consults the host's init system. A recorded manager
// remains authoritative while its bus, service or current generation is down.
func selectCoreManager(home, name string) (Services, error) {
	if runtime.GOOS != "linux" {
		return nil, diag.New("diagnostic.service.platform", "core management requires Linux")
	}
	installation := filepath.Join(home, "installation")
	backend, err := coreManagerName(installation, "/run/systemd/system")
	if err != nil {
		return nil, err
	}
	return managerForBackend(home, name, backend)
}

func managerForBackend(home, name, backend string) (Services, error) {
	if backend == service.BuiltinBackend {
		return service.NewBuiltin(home, name), nil
	}
	if backend != service.SystemdBackend {
		return nil, errors.New("unknown core manager")
	}
	s, err := service.NewSystemd(name)
	if err != nil {
		return nil, err
	}
	s.Home = home
	s.Lifecycle = filepath.Join(home, "installation", "lazyclash")
	return s, nil
}

func coreManagerName(installation, systemdBootMarker string) (string, error) {
	backend, err := installedManager(installation)
	if err != nil || backend != "" {
		return backend, err
	}
	// A missing user bus or a broken systemctl does not mean the host booted
	// without systemd and must never start a second manager for the instance.
	info, err := os.Stat(systemdBootMarker)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return service.BuiltinBackend, nil
	case err != nil:
		return "", err
	case !info.IsDir():
		return "", errors.New("invalid systemd boot marker")
	default:
		return service.SystemdBackend, nil
	}
}

func installedManager(installation string) (string, error) {
	if err := existingDir(installation); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	if service.CurrentScope() == service.System {
		if err := trustedRootAncestors(installation); err != nil {
			return "", err
		}
		if err := trustedRootFile(filepath.Join(installation, service.InstanceFile)); err != nil {
			return "", err
		}
	}
	record, err := service.ReadInstance(installation)
	return record.Backend, err
}

// Supervise is entered only by the detached child of the built-in manager.
func (a *App) Supervise(ctx context.Context) error {
	if err := a.requireService(); err != nil {
		return err
	}
	b, ok := a.Service.(*service.Builtin)
	if !ok {
		return errors.New("supervision requires an installation using the built-in core manager")
	}
	if _, _, err := a.load(); err != nil {
		return err
	}
	return b.Supervise(ctx)
}

func (a *App) backendName() string {
	if a.Service == nil {
		return ""
	}
	return a.Service.BackendName()
}

// Control also needs the home lock when recovery is blocked. Keep both
// ownership checks around acquisition independent of journal handling.
func (a *App) lockHome(ctx context.Context) (func(), error) {
	if a.systemService() == nil {
		return store.Lock(ctx, a.Home)
	}
	if err := trustedRootAncestors(a.Home); err != nil {
		return nil, err
	}
	unlock, err := store.Lock(ctx, a.Home)
	if err != nil {
		return nil, err
	}
	if err := trustedRootAncestors(a.Home); err != nil {
		unlock()
		return nil, err
	}
	return unlock, nil
}

func (a *App) locked(ctx context.Context, fn func() error) error {
	return a.lockedAfterRecovery(ctx, func(string) error { return fn() })
}

// A repeated uninstall must recognize completion of its original request.
// Only this entry point holds the account binding lock before the home lock.
func (a *App) lockedAfterRecovery(ctx context.Context, fn func(removedID string) error) error {
	var needsBinding bool
	if a.userBinding != "" {
		unlock, err := store.Lock(ctx, a.userBinding)
		if err != nil {
			return err
		}
		defer unlock()
		registered, err := a.registeredUserHome()
		if err != nil {
			return err
		}
		needsBinding = registered == ""
	}
	unlock, err := a.lockHome(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	removedID, err := a.recoverRemovalLocked(ctx)
	if err != nil {
		return err
	}
	if err := a.cleanGeoCandidates(); err != nil {
		return err
	}
	if err := a.recover(ctx); err != nil {
		return err
	}
	if needsBinding {
		// An existing installation can claim the binding only when its
		// manifest identifies this service as its owner.
		if _, _, err := a.load(); err == nil {
			if err := a.bindUserInstance(); err != nil {
				return err
			}
		}
	}
	return fn(removedID)
}
