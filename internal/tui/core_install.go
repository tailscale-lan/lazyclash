package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func (m *Model) requestInstall() tea.Cmd {
	m.wizard.InstallCancelled = false
	m.wizard.InstallRequested = true
	return m.resolveVersion(notificationOperation{Key: "install", Context: m.tr("notification.install")})
}

// A retry keeps the user's selected release and the plan already reviewed.
// InstallCore revalidates that plan under the instance lock on every attempt.
func (m *Model) retryInlineInstall() tea.Cmd {
	w := &m.wizard
	operation := notificationOperation{Key: "install", Context: m.tr("notification.install")}
	switch w.FailedKind {
	case "resolve":
		return m.requestInstall()
	case "prepare":
		w.InstallRequested = true
		w.Step = core.Source
		if m.focus == "setup.retry" {
			m.focus = "setup.install"
		}
		return m.preparePlan(operation)
	case "install":
		return m.installCore(operation)
	}
	if w.InstallRequested {
		return m.checkInstallVersion(operation)
	}
	return m.checkInstallVersion()
}

func (m *Model) resolveVersion(operation ...notificationOperation) tea.Cmd {
	if m.wizard.LocalMode {
		return m.preparePlan(operation...)
	}
	if m.wizard.Specific && strings.TrimSpace(m.wizard.Version.Value()) == "" {
		m.wizard.Problem = m.tr("wizard.version.required")
		return nil
	}
	if !m.wizard.Specific && m.wizard.UpdateCheck.LatestVersion == "" {
		return m.checkInstallVersion(operation...)
	}
	cfg, selection := m.downloads.Saved, m.wizard.Selection()
	if m.wizard.Inline {
		cfg = m.downloads.Base()
	}
	if !m.wizard.Specific {
		// Pin the shared version check, never look up mutable latest twice.
		selection = m.wizard.UpdateCheck.LatestVersion
	}
	ctx := m.newJob("resolve", operation...)
	id := m.id
	backend := m.backend
	m.wizard.Problem = ""
	m.wizard.FailedKind = ""
	m.wizard.Release = release.Info{}
	m.wizard.Plan = app.InstallPlan{}
	m.message = m.tr("wizard.version.querying")
	return tea.Batch(func() tea.Msg {
		r, err := backend.ResolveRelease(ctx, selection, cfg)
		return wizardMsg{id: id, kind: "resolve", release: r, err: err}
	}, m.spinner.Tick)
}
func (m *Model) preparePlan(operation ...notificationOperation) tea.Cmd {
	ctx := m.newJob("prepare", operation...)
	id := m.id
	backend := m.backend
	release := m.wizard.Release
	local := ""
	if m.wizard.LocalMode {
		local = strings.TrimSpace(m.wizard.Local.Value())
	}
	reinstall := m.wizard.Reinstall
	m.wizard.Problem = ""
	m.message = m.tr("wizard.preflight.checking")
	return tea.Batch(func() tea.Msg {
		p, err := backend.PrepareInstall(ctx, release, local, reinstall)
		return wizardMsg{id: id, kind: "prepare", plan: p, err: err}
	}, m.spinner.Tick)
}
func (m *Model) installCore(operation ...notificationOperation) tea.Cmd {
	m.wizard.Upgrading = false
	return m.runCoreInstall(operation...)
}

func (m *Model) runCoreInstall(operation ...notificationOperation) tea.Cmd {
	if m.busy {
		return nil
	}
	if !m.wizard.Upgrading && m.wizard.Plan.BlockedReason != "" {
		m.wizard.Problem = m.locale.Diagnostic(m.wizard.Plan.BlockedReason, m.wizard.Plan.BlockedDiagnostic)
		return nil
	}
	ctx := m.newJob("install", operation...)
	id := m.id
	backend := m.backend
	plan, cfg := m.wizard.Plan, m.downloads.Saved
	if m.wizard.Inline && !m.wizard.LocalMode {
		cfg = m.downloads.Base()
	}
	upgrading, check := m.wizard.Upgrading, m.wizard.UpgradeCheck
	m.wizard.RefreshError = ""
	m.wizard.UpgradeCancelled = false
	m.wizard.Step = core.Installing
	if m.wizard.Inline && m.inlineInstallFocused() {
		// Start at the active transfer. Tab reaches Cancel when the user chooses it.
		m.focus, m.scroll = "content", 0
	}
	m.wizard.Cancelling = false
	m.wizard.Problem = ""
	m.wizard.FailedStage = ""
	m.wizard.Progress = download.Progress{Stage: "deploy", Detail: "Rechecking installation requirements"}
	m.wizard.Transfers = m.wizard.Transfers.Start(plan, time.Now())
	m.wizard.Logs = nil
	m.wizard.Scroll = 0
	m.wizard.Focus = "cancel"
	m.wizard.Reveal = true
	updates := make(chan progressMsg, 32)
	var latestMu sync.Mutex
	latest := progressMsg{id: id, progress: m.wizard.Progress, transfers: m.wizard.Transfers}
	publish := func() {
		select {
		case updates <- latest:
			return
		default:
		}
		// Keep the newest snapshot even when rendering lags behind the GEO
		// downloads. The reader may have freed a slot since the first select.
		select {
		case <-updates:
		default:
		}
		updates <- latest
	}
	report := func(p download.Progress) {
		latestMu.Lock()
		defer latestMu.Unlock()
		latest.progress = p
		latest.transfers = latest.transfers.Observe(p, time.Now())
		publish()
	}
	inline := m.wizard.Inline
	run := func() tea.Msg {
		defer close(updates)
		var result app.InstallResult
		var upgraded app.CoreUpgradeResult
		var err error
		kind := "install"
		if upgrading {
			kind = "upgrade"
			upgraded, err = backend.UpgradeCore(ctx, check, cfg, report)
		} else {
			result, err = backend.InstallCore(ctx, plan, cfg, report)
		}
		latestMu.Lock()
		latest.transfers.Stopped = time.Now()
		latest.transfers.Retryable = err != nil && !errors.Is(err, context.Canceled)
		if inline {
			// The readback can take seconds. Publish the stopped clock before it starts.
			publish()
		}
		finalProgress := latest
		latestMu.Unlock()
		installCommitted := !upgrading && err == nil
		s, se := snapshotAfterAction(ctx, backend)
		if se != nil && !upgrading {
			err = errors.Join(err, diag.New("diagnostic.wizard_refresh", "refresh dashboard: %w", se))
		}
		return wizardMsg{id: id, kind: kind, result: result, installCommitted: installCommitted, upgradeResult: upgraded, snapshot: s, hasSnapshot: se == nil, refreshError: se, progress: finalProgress.progress, transfers: finalProgress.transfers, err: err}
	}
	return tea.Batch(run, waitProgress(m.ctx, updates), m.spinner.Tick)
}

func (m *Model) handleWizardResult(v wizardMsg) tea.Cmd {
	w := &m.wizard
	if v.progress.Stage != "" {
		w.Progress = v.progress
		w.Transfers = v.transfers
	}
	if v.kind == "upgrade" && v.refreshError != nil {
		w.RefreshError = m.tr("core_update.refresh_failed")
	}
	if v.err != nil {
		// A failed startup check was read-only. A check requested by Install
		// can continue that explicit action if the user chooses Retry.
		if !(w.Inline && v.kind == "install-check") {
			w.InstallRequested = false
		}
		w.Problem = layout.Clean(m.localizeError(v.err))
		if v.kind == "save-network" {
			w.Problem = m.tr("wizard.preferences_not_saved", w.Problem)
			if w.Inline && !m.downloads.Open {
				w.FailedKind = v.kind
				return nil
			}
			w.Focus, w.Reveal = "save-network", true
			return nil
		}
		w.FailedKind = v.kind
		if v.kind == "check-update" {
			w.Focus = "check-update"
		} else if v.kind == "install-check" || v.kind == "resolve" || v.kind == "prepare" {
			w.Focus = "resolve"
			if v.kind == "prepare" {
				w.Step, w.Plan, w.Focus = core.Source, app.InstallPlan{}, "install"
			}
			if w.LocalMode {
				w.Focus = "local"
			}
			if w.Replacing {
				w.Focus, w.Scroll = "install", 0
			}
		}
		m.message = m.tr("wizard.operation_failed")
		if v.kind == "install" || v.kind == "upgrade" {
			if w.Inline && v.kind == "install" {
				var d *diag.Error
				if errors.As(v.err, &d) {
					switch d.Code {
					case "diagnostic.install.preflightChanged", "diagnostic.install.planChanged", "diagnostic.install.localChanged":
						w.FailedKind = "prepare"
					}
				}
			}
			w.FailedStage = w.Progress.Stage
			w.Step = core.Result
			w.Focus = "retry"
			if v.kind == "upgrade" {
				w.Focus, w.Cancelling = "check-update", false
				if diag.CancellationOnly(v.err) {
					w.UpgradeCancelled = true
					w.Problem, w.FailedKind, w.Focus = "", "", "done"
					m.message = m.tr("core_update.cancelled")
				}
			} else if errors.Is(v.err, context.Canceled) {
				w.Problem = m.tr("wizard.install_cancelled", w.Problem)
				w.Focus = "done"
			}
		}
		w.Reveal = true
		return nil
	}
	w.Problem = ""
	w.FailedKind = ""
	switch v.kind {
	case "install-check":
		w.UpdateCheck = v.updateCheck
		w.Focus = "install"
		m.message = m.tr("core_update.checked")
		if w.InstallRequested {
			return m.resolveVersion(m.notification.operation)
		}
	case "check-update":
		w.UpgradeCheck = v.updateCheck
		w.Focus = "check-update"
		if m.wizard.UpgradeAvailable() {
			w.Focus = "back"
		}
		m.message = m.tr("core_update.checked")
	case "upgrade":
		w.UpgradeResult = v.upgradeResult
		w.Step, w.Focus, w.Cancelling = core.Result, "done", false
		m.message = m.tr("core_update.succeeded")
	case "resolve":
		w.Release = v.release
		w.CachedRelease, w.CachedSelection = v.release, m.wizard.Selection()
		m.message = m.tr("wizard.version_resolved", v.release.Version)
		w.Focus = "install"
		if w.InstallRequested {
			return m.preparePlan(m.notification.operation)
		}
	case "prepare":
		w.Plan = v.plan
		w.Release = v.plan.Release
		if w.InstallRequested && !w.Replacing && v.plan.BlockedReason == "" && v.plan.ExistingVersion == "" {
			w.InstallRequested = false
			return m.installCore(m.notification.operation)
		}
		w.InstallRequested = false
		w.Step = core.Confirm
		w.Focus = "install"
		if w.Replacing || v.plan.BlockedReason != "" || v.plan.ExistingVersion != "" && v.plan.Operation != "use existing" {
			w.Focus = "back"
		}
		w.Scroll = 0
		m.message = m.tr("wizard.preflight.completed")
	case "install":
		w.Result = v.result
		w.Step = core.Result
		w.Focus = "done"
		w.Cancelling = false
		m.message = m.tr("wizard.installed")
		if geo := v.result.GeoData; geo != nil && (geo.Cancelled || len(geo.Failed) > 0 || geo.Warning != "") {
			m.message += " · " + geo.Summary(m.locale)
		}
	case "save-network":
		cfg := m.downloads.Saved.WithRoute(m.downloads.Draft)
		previous := m.downloads.Saved.ForInstall(m.downloads.FirstInstallMirror)
		m.downloads.FirstInstallMirror = ""
		if w.Inline && !m.downloads.Open {
			m.downloads.Saved = cfg
			m.downloads.Reset()
			if w.InstallRequested {
				w.UpdateCheck = app.CoreUpdateCheck{}
				return m.requestInstall()
			}
			if !w.Specific && !w.LocalMode {
				m.stopInlineVersionCheck()
				return m.checkInstallVersion()
			}
			return nil
		}
		failedLookup := m.downloads.ReturnFailure == "install-check" && m.downloads.ReturnProblem != ""
		editingSource := m.downloads.ReturnFocus == "method" || m.downloads.EditingSettings && w.Step == core.Source
		recheck := failedLookup || editingSource && m.downloads.ReturnFailure == "" && !w.LocalMode && !w.Specific
		if w.Inline && recheck && cfg.Normalized() != previous {
			m.downloads.ResumeVersionCheck = true
			if failedLookup && m.page == "overview" && m.focus == "setup.method" {
				m.focus = "setup.resolve"
			}
		}
		m.downloads.Saved = cfg
		m.message = m.tr("wizard.network.saved")
		return m.closeDownloads()
	}
	w.Reveal = true
	return nil
}
