package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func (m *Model) startingInstalledCore() bool {
	return m.busy && m.completedInstall != nil && m.completedInstall.StartRequest == m.id
}

func (m *Model) installStatus() core.SetupStatus {
	return core.SetupStatus{TransferView: core.TransferView{Locale: m.locale, Icons: m.icons()}, Snapshot: &m.snapshot, Fresh: m.snapshotReady && !m.snapshotStale, Starting: m.startingInstalledCore()}
}

func (m *Model) reconcileInstallResult() {
	if m.completedInstall == nil {
		return
	}
	focused := m.inlineInstallFocused() && !m.feedbackDialogOpen()
	if m.snapshotReady && !m.snapshotStale && !m.snapshot.Installed {
		m.completedInstall = nil
		if focused {
			m.focus, m.scroll = "setup.install", 0
		}
		return
	}
	if !m.snapshotStale && core.Running(m.snapshot) {
		m.completedInstall.StartError = ""
	}
	if focused {
		status := m.installStatus()
		switch m.focus {
		case "setup.import":
			if status.CanImport() {
				return
			}
		case "setup.start", "setup.refresh", "setup.done":
		default:
			return
		}
		if action := status.ResultFocus(); m.focus != action {
			m.focus = action
			m.revealContentFocus()
		}
	}
}

func (m *Model) dismissInstallResult() {
	m.completedInstall = nil
	if m.page == "overview" && !m.feedbackDialogOpen() {
		m.scroll = 0
		if strings.HasPrefix(m.focus, "setup.") {
			m.returnToNavigation()
		}
	}
}

func (m *Model) finishInstallStart(v resultMsg) {
	w := m.completedInstall
	if w == nil || w.StartRequest == 0 || w.StartRequest != v.id {
		return
	}
	w.StartRequest = 0
	if v.actionSucceeded && v.snapshotErr != nil {
		// The result card already shows the failed read until a fresh status arrives.
		return
	}
	if v.err != nil {
		w.StartError = m.localizeError(v.err)
		return
	}
	s := m.snapshot
	if v.actionSucceeded && v.hasSnapshot && core.Running(s) {
		m.dismissInstallResult()
		return
	}
	w.StartError = m.tr("dashboard.setup.startUnconfirmed")
	if v.hasSnapshot && s.ServiceError != "" {
		w.StartError = m.locale.Diagnostic(s.ServiceError, s.ServiceDiagnostic)
	}
	m.message, m.notification.warning = w.StartError, true
}

func (m *Model) returnToInstallForm() {
	w := &m.wizard
	w.Step, w.Focus = core.Source, "install"
	w.Problem, w.FailedKind, w.FailedStage = "", "", ""
	w.Cancelling, w.InstallRequested = false, false
	m.message, m.failure = "", ""
	m.focus, m.scroll = "setup.install", 0
	if !m.inlineInstallVisible() {
		m.returnToNavigation()
	}
}

type wizardMsg struct {
	installCommitted bool
	updateCheck      app.CoreUpdateCheck
	upgradeResult    app.CoreUpgradeResult
	refreshError     error
	progress         download.Progress
	transfers        core.Transfers
	id               uint64
	kind             string
	release          release.Info
	plan             app.InstallPlan
	result           app.InstallResult
	snapshot         app.Snapshot
	hasSnapshot      bool
	err              error
}

type progressMsg struct {
	id        uint64
	progress  download.Progress
	transfers core.Transfers
}

type nextProgressMsg struct {
	progressMsg
	ctx     context.Context
	updates <-chan progressMsg
}

func waitProgress(ctx context.Context, updates <-chan progressMsg) tea.Cmd {
	return func() tea.Msg {
		select {
		case <-ctx.Done():
			return nil
		case msg, ok := <-updates:
			if !ok {
				return nil
			}
			return nextProgressMsg{progressMsg: msg, ctx: ctx, updates: updates}
		}
	}
}

func (m *Model) advanceInstallProgress(v nextProgressMsg) tea.Cmd {
	if v.id == m.id && m.job == "install" {
		m.wizard.Progress = v.progress
		m.wizard.Transfers = v.transfers
		if m.wizard.ReadingStatus() {
			m.message = m.tr("dashboard.setup.readingStatus")
			if m.page == "overview" && m.focus == "setup.cancel" {
				m.focus = "content"
			}
		} else {
			m.wizard.Logs = append(m.wizard.Logs, core.StageLabel(m.locale, v.progress.Stage)+": "+layout.Clean(m.localizeDetail(v.progress.Detail)))
			if len(m.wizard.Logs) > 80 {
				m.wizard.Logs = m.wizard.Logs[len(m.wizard.Logs)-80:]
			}
		}
		return waitProgress(v.ctx, v.updates)
	}
	return nil
}

func (m *Model) acceptWizardResult(v wizardMsg) tea.Cmd {
	if v.hasSnapshot {
		m.adoptSnapshot(v.snapshot)
	}
	cmd := m.handleInlineWizardResult(v)
	if v.kind == "install" || v.kind == "upgrade" {
		m.notification.operation.Context = m.tr("notification.install")
		if v.kind == "upgrade" {
			m.notification.operation.Context = m.tr("core_update.title")
		}
		m.notification.critical = diag.RequiresAttention(v.err)
		if !v.hasSnapshot && m.snapshotReady {
			m.markOperationStateUnknown()
		}
		if m.notification.critical || m.notification.retainDialog {
			m.notification.details = m.locale.Error(v.err)
			m.failure = m.localizeError(v.err)
		}
	}
	return cmd
}
