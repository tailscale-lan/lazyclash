package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

type inlineVersionMsg struct {
	ctx   context.Context
	check app.CoreUpdateCheck
	err   error
}

func (m *Model) stopInlineVersionCheck() {
	if m.inlineVersionCancel != nil {
		m.inlineVersionCancel()
		m.inlineVersionCtx, m.inlineVersionCancel = nil, nil
	}
}

func (m *Model) acceptInlineVersion(v inlineVersionMsg) {
	if v.ctx != m.inlineVersionCtx || m.inlineVersionCtx == nil {
		return
	}
	m.stopInlineVersionCheck()
	w := &m.wizard
	if !w.Inline || m.downloads.Open || w.Step != core.Source || w.LocalMode || w.Specific || m.snapshot.Installed || m.quitting {
		return
	}
	w.UpdateCheck = v.check
	if v.err != nil {
		w.Problem, w.FailedKind = m.localizeError(v.err), "install-check"
		if m.inlineInstallFocused() && m.focus == "setup.install" {
			m.focus = "setup.resolve"
			m.revealContentFocus()
		}
	}
}

func (m *Model) checkCoreUpdate() tea.Cmd {
	if m.busy || !m.wizard.Open || m.quitting {
		return nil
	}
	w := &m.wizard
	w.Upgrading = false
	w.UpgradeCheck = app.CoreUpdateCheck{}
	w.InstallRequested = false
	w.Step, w.Focus, w.Scroll, w.Reveal = core.Manage, "cancel", 0, true
	return m.queryCoreVersion("check-update", "")
}

func (m *Model) checkInstallVersion(operation ...notificationOperation) tea.Cmd {
	if m.busy || m.installPlatformUnavailable() || m.snapshot.ReleaseDownloadDiagnostic != nil {
		return nil
	}
	w := &m.wizard
	if w.Inline && !w.LocalMode && m.downloads.Changed() {
		return nil
	}
	if w.Inline && !w.InstallRequested && m.inlineVersionCtx != nil {
		return nil
	}
	if w.Inline && m.focus == "setup.resolve" {
		// Retry disappears while checking. Use the same focus as the initial query.
		m.focus = "setup.install"
	}
	w.Upgrading = false
	w.Step, w.Focus, w.Reveal = core.Source, "install", true
	w.Release, w.Plan = release.Info{}, app.InstallPlan{}
	w.UpdateCheck = app.CoreUpdateCheck{}
	if w.Inline && !w.InstallRequested {
		w.Problem, w.FailedKind, w.RefreshError = "", "", ""
		ctx, cancel := context.WithCancel(m.ctx)
		m.inlineVersionCtx, m.inlineVersionCancel = ctx, cancel
		backend, cfg := m.backend, m.downloads.Base()
		return func() tea.Msg {
			check, err := readCoreVersion(ctx, backend, mihomo.ChannelStable, cfg, "install-check")
			return inlineVersionMsg{ctx: ctx, check: check, err: err}
		}
	}
	m.stopInlineVersionCheck()
	return m.queryCoreVersion("install-check", mihomo.ChannelStable, operation...)
}

// Installation and upgrades share the same read-only version query. Only an
// explicit install action proceeds from this observation to asset resolution.
func (m *Model) queryCoreVersion(kind string, channel mihomo.Channel, operation ...notificationOperation) tea.Cmd {
	w := &m.wizard
	w.Problem, w.FailedKind, w.RefreshError = "", "", ""
	ctx := m.newJob("check-update", operation...)
	id, backend, cfg := m.id, m.backend, m.downloads.Saved
	if kind == "install-check" && w.Inline {
		cfg = m.downloads.Base()
	}
	m.message = m.tr("core_update.checking")
	return tea.Batch(func() tea.Msg {
		check, err := readCoreVersion(ctx, backend, channel, cfg, kind)
		return wizardMsg{id: id, kind: kind, updateCheck: check, err: err}
	}, m.spinner.Tick)
}

func readCoreVersion(ctx context.Context, backend Backend, channel mihomo.Channel, cfg download.Config, kind string) (app.CoreUpdateCheck, error) {
	check, err := backend.CheckUpdate(ctx, channel, cfg)
	if err == nil && kind == "install-check" && check.LatestVersion == "" {
		err = diag.New("diagnostic.release.versionChoice", "choose latest or a stable Rain Core version such as v1.19.35-rain.2")
	}
	return check, err
}
