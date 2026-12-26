package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
)

func (a *App) terminalEndpoint(port int) shellproxy.Endpoint {
	return shellproxy.Endpoint{Namespace: a.proxyNamespace(), Host: proxy.Host, Port: port}
}

func (a *App) terminalProxyStatus() shellproxy.Status {
	m, err := shellproxy.New()
	if err != nil {
		return shellproxy.Status{State: "unsupported", Detail: err.Error()}
	}
	s, err := m.Current()
	if err != nil {
		s.Detail, s.Diagnostic = err.Error(), err
		s.State = "error"
		if errors.Is(err, shellproxy.ErrInstallPending) {
			s.State = "incomplete" // Enabling can resume this interrupted installation.
		}
	}
	return s
}

// SetTerminalProxy saves intent without changing the core's lifecycle.
func (a *App) SetTerminalProxy(ctx context.Context, enabled bool) error {
	return a.setTerminalProxy(ctx, enabled, false)
}

// EnsureTerminalProxy starts a stopped core if necessary. Only the calling
// shell's hook can apply the request when the prompt returns.
func (a *App) EnsureTerminalProxy(ctx context.Context) (shellproxy.Status, error) {
	if err := a.setTerminalProxy(ctx, true, true); err != nil {
		return shellproxy.Status{}, err
	}
	return a.terminalProxyStatus(), nil
}

func (a *App) setTerminalProxy(ctx context.Context, enabled, startIfStopped bool) error {
	m, err := shellproxy.New()
	if err != nil {
		return err
	}
	s, err := m.Current()
	// An interrupted startup-file transaction can be resumed by the next enable.
	if err != nil && !(enabled && errors.Is(err, shellproxy.ErrInstallPending)) {
		return err
	}
	if s.State == "unsupported" {
		return diag.New("diagnostic.shell.interactive", "Terminal proxy requires an interactive Bash, Zsh or Fish session on Linux")
	}
	if !enabled {
		if err := ctx.Err(); err != nil {
			return err
		}
		return m.Set(false, a.terminalEndpoint(0))
	}
	if startIfStopped && !s.Loaded && s.Diagnostic != nil {
		return s.Diagnostic
	}
	if !s.Installed && !s.Loaded {
		// Check the endpoint before editing startup files. A concurrent stop
		// during installation must win, so only the first check may start it.
		if err := a.locked(ctx, func() error {
			_, err := a.terminalEndpointLocked(ctx, startIfStopped)
			return err
		}); err != nil {
			return err
		}
		if err := m.Install(s.Shell); err != nil {
			return err
		}
		startIfStopped = false
	}
	return a.locked(ctx, func() error {
		endpoint, err := a.terminalEndpointLocked(ctx, startIfStopped)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return m.Set(true, endpoint)
	})
}

func (a *App) startTerminalCoreLocked(ctx context.Context, m manifest, status service.Status) error {
	if status.State == "activating" {
		return a.waitReady(ctx, m)
	}
	if !serviceStopped(status) {
		return diag.New("diagnostic.runtime.serviceChanging", "service is changing state; wait before starting or restarting it")
	}
	settings := manifestSettings(m)
	if settings.MixedPort == 0 {
		return diag.New("diagnostic.settings.mixedDisabled", "enable a mixed proxy port before exporting shell proxy settings")
	}
	if settings.LoopbackMixedPort() == 0 {
		return terminalLoopbackUnavailable()
	}
	finish := a.beginProxyChange(proxyCoreScope)
	defer finish()
	return a.startOrRestartLocked(ctx, "start")
}

// Inspect and probe under the same lock. A live core with a failed probe must
// never be restarted. Only an explicit enable may start a stopped core.
func (a *App) terminalEndpointLocked(ctx context.Context, startIfStopped bool) (shellproxy.Endpoint, error) {
	m, status, err := a.proxyCoreLocked(ctx)
	if startIfStopped && a.installationAbsent(err) {
		return shellproxy.Endpoint{}, diag.New("diagnostic.runtime.notInstalled", "Mihomo is not installed")
	}
	if err != nil {
		return shellproxy.Endpoint{}, err
	}
	if startIfStopped && !status.Active {
		if err := a.startTerminalCoreLocked(ctx, m, status); err != nil {
			return shellproxy.Endpoint{}, err
		}
		// Starting can publish a new generation. Verify its actual listener.
		return a.terminalEndpointLocked(ctx, false)
	}
	port, err := a.liveLoopbackPort(ctx, m, status, false)
	if err != nil {
		return shellproxy.Endpoint{}, err
	}
	return a.configuredTerminalEndpointLocked(ctx, port, m.proxyUsers)
}

func (a *App) configuredTerminalEndpointLocked(ctx context.Context, port int, users []string) (shellproxy.Endpoint, error) {
	saved, _, err := prefs.Read(a.SettingsDir)
	if err != nil {
		return shellproxy.Endpoint{}, err
	}
	return a.probeTerminalEndpoint(ctx, port, users, saved.BypassRules.For(proxy.TerminalBypass))
}

func (a *App) probeTerminalEndpoint(ctx context.Context, port int, users []string, bypass string) (shellproxy.Endpoint, error) {
	endpoint := a.terminalEndpoint(port)
	endpoint.Bypass = bypass
	if port == 0 {
		return endpoint, nil
	}
	err := a.probeProxy(ctx, port)
	if errors.Is(err, errTerminalAuthRequired) {
		if user := mihomo.FirstProxyUser(users); user != nil {
			_, config, _ := a.paths()
			endpoint.UseCredentials(config, user)
			return endpoint, nil
		}
	}
	return endpoint, err
}

func publishTerminalEndpoint(ctx context.Context, endpoint shellproxy.Endpoint) error {
	m, err := shellproxy.New()
	if err != nil {
		return err
	}
	return m.PublishEndpoint(ctx, endpoint)
}

// UpdateTerminalIntegration refreshes managed startup files without toggling the session.
func (a *App) UpdateTerminalIntegration(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	manager, err := shellproxy.New()
	if err != nil {
		return err
	}
	return manager.UpdateCurrent()
}

func prepareTerminalIntegration(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	manager, err := shellproxy.New()
	if err != nil {
		return err
	}
	s, err := manager.Current()
	if err != nil {
		return err
	}
	if s.State != "unsupported" {
		return manager.Install(s.Shell)
	}
	return nil
}

func (a *App) saveTerminalDefaultLocked(ctx context.Context, enabled *bool) error {
	if enabled == nil {
		return nil
	}
	values, old, err := prefs.Read(a.SettingsDir)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if values.TerminalDefault == *enabled {
		return nil
	}
	values.TerminalDefault = *enabled
	return prefs.Write(ctx, a.SettingsDir, values, old)
}

func (a *App) TerminalDefaultNamespace(ctx context.Context) string {
	// Startup must stay responsive when another management operation owns the lock.
	// A combined port/default save publishes preferences before removing its journal.
	for range 3 {
		enabled, retry := a.observeTerminalDefault(ctx)
		if !retry {
			if enabled {
				return a.proxyNamespace()
			}
			break
		}
	}
	return ""
}

func (a *App) observeTerminalDefault(ctx context.Context) (enabled, retry bool) {
	path := filepath.Join(a.SettingsDir, prefs.Filename)
	// Pin the inode across both reads. A rollback can replace preferences and
	// remove its journal between reads, even if neither read returns an error.
	file, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return false, false
	}
	defer file.Close()
	before, err := file.Stat()
	if err != nil || !before.Mode().IsRegular() {
		return false, false
	}
	saved, err := a.ReadPreferences(ctx)
	if err != nil {
		return false, false
	}
	enabled = saved.TerminalDefault
	raw, err := store.Read(filepath.Join(a.Home, "apply-pending.json"))
	switch {
	case err == nil:
		var entry pending
		if json.Unmarshal(raw, &entry) != nil || !generationName.MatchString(entry.Old) || !generationName.MatchString(entry.New) {
			return false, false
		}
		if entry.PreviousTerminalDefault != nil && (entry.Geo == nil || !entry.Geo.Committed) {
			enabled = *entry.PreviousTerminalDefault
		}
	case !errors.Is(err, os.ErrNotExist):
		return false, false
	}
	after, err := os.Lstat(path)
	if err != nil {
		return false, false
	}
	if !os.SameFile(before, after) {
		return false, true
	}
	return enabled, false
}

// ResolveTerminalDefault observes the live endpoint before a waiting shell takes over.
func (a *App) ResolveTerminalDefault(ctx context.Context, m *shellproxy.Manager) error {
	// A prompt must yield to management operations and must never run their recovery.
	if a.systemService() != nil {
		if err := trustedRootAncestors(a.Home); err != nil {
			return err
		}
	}
	unlock, err := store.TryReadLock(ctx, a.Home)
	if err != nil {
		return err
	}
	defer unlock()
	pending, err := a.hasRecoveryJournal()
	if err != nil {
		return err
	}
	if pending {
		return errors.New("terminal proxy is waiting for installation recovery")
	}
	endpoint, err := a.terminalEndpointLocked(ctx, false)
	if err != nil {
		return err
	}
	return m.ResolveDefault(ctx, endpoint)
}
