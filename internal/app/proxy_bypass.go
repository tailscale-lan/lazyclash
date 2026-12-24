package app

import (
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/proxy/sysproxy"
)

// BypassPreview contains display-safe observations for the local settings editor.
type BypassPreview struct {
	Custom, Inherited, Current string
	Hidden, Reversed           bool
}

func (p BypassPreview) Effective(scope proxy.BypassScope, custom string) string {
	list := proxy.MergeBypass(p.Inherited, proxy.Bypass, custom)
	if scope == proxy.TerminalBypass && slices.Contains(strings.Split(list, ","), "*") {
		return "*"
	}
	return list
}

// BypassApplied requires a matching desktop readback. The proxy can be on
// while the previous list is still active after a failed reconciliation.
func (s SystemProxyStatus) BypassApplied() bool {
	p := s.Bypass
	return s.State == "on" && !p.Hidden && !p.Reversed && p.Current == p.Effective(proxy.SystemBypass, p.Custom)
}

func terminalBypassPreview(custom string, status shellproxy.Status) BypassPreview {
	current, hidden := proxy.DisplayBypass(os.Getenv("no_proxy"), os.Getenv("NO_PROXY"))
	preview := BypassPreview{Custom: custom, Current: current, Inherited: current, Hidden: hidden}
	var owner string
	if status.Loaded {
		owner = status.SessionID
	} else if shellproxy.ManualShell(status.Shell) {
		owner = "manual:" + strconv.Itoa(os.Getppid())
	}
	if owner != "" {
		if base, ok := strings.CutPrefix(os.Getenv("LAZYCLASH_SHELL_BYPASS_BASE"), owner+"|"); ok {
			var omitted bool
			preview.Inherited, omitted = proxy.DisplayBypass(base)
			preview.Hidden = preview.Hidden || omitted
		}
	}
	return preview
}

func configuredSystemBypass(custom string) []string {
	return strings.Split(proxy.MergeBypass(proxy.Bypass, custom), ",")
}

func (a *App) publishTerminalBypass(value string) error {
	manager, err := shellproxy.New()
	if err == nil {
		err = manager.PublishBypass(a.proxyNamespace(), value)
	}
	return err
}

// SaveBypassRules commits all three fields once. Each independent consumer
// gets a chance to synchronize even when another one is unavailable.
func (a *App) SaveBypassRules(ctx context.Context, original, draft proxy.BypassRules) error {
	next, _, err := draft.Normalized()
	if err != nil {
		return err
	}
	return a.locked(ctx, func() error {
		p, raw, err := prefs.Read(a.SettingsDir)
		if err != nil {
			return err
		}
		if p.BypassRules != next {
			if p.BypassRules != original {
				return diag.New("bypass.stale", "The saved rules changed. Reopen the editor to load them.")
			}
			p.BypassRules = next
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := prefs.Write(ctx, a.SettingsDir, p, raw); err != nil {
				return err
			}
		}
		var terminalErr, desktopErr error
		coreErr := a.applyCoreBypass(ctx, next.CommonBypass)
		if value := next.For(proxy.TerminalBypass); value != original.For(proxy.TerminalBypass) {
			terminalErr = a.publishTerminalBypass(value)
		}
		if value := next.For(proxy.SystemBypass); value != original.For(proxy.SystemBypass) {
			status, inspectErr := sysproxy.Inspect(ctx, a.proxyNamespace())
			desktopErr = inspectErr
			if inspectErr == nil && status.Owned && !status.Conflict && status.Applied {
				desktopErr = sysproxy.Reconcile(ctx, a.proxyNamespace(), status.Port, configuredSystemBypass(value))
			}
		}
		if err := errors.Join(coreErr, terminalErr, desktopErr); err != nil {
			return diag.New("bypass.sync", "Rules saved. Synchronization failed: %w", err)
		}
		return nil
	})
}
