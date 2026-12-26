package tui

import (
	"errors"
	"strings"

	bubbleskey "charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/panels/downloads"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// First installation uses the shared installation state machine, while the
// overview owns its layout, scrolling and navigation. Installed-core management
// keeps the modal because replacement and upgrades need an impact review.
func (m *Model) inlineInstallVisible() bool {
	rechecking := m.wizard.FailedKind == "prepare" || m.wizard.Step == core.Confirm && m.wizard.Plan.ExistingVersion != ""
	return m.completedInstall != nil || m.wizard.Inline && m.snapshotReady &&
		(m.wizard.Step == core.Installing || m.wizard.Step == core.Result || !m.snapshotStale && (!m.snapshot.Installed || rechecking))
}

func (m *Model) inlineInstallRunning() bool {
	return m.job == "install" && m.page == "overview" && m.inlineInstallVisible()
}

func (m *Model) inlineInstallFocused() bool {
	return m.page == "overview" && !m.sidebarOpen && m.inlineInstallVisible() &&
		(strings.HasPrefix(m.focus, "setup.") || m.focus == "content" && m.inlineInstallState().Step == core.Installing)
}

// The overview owns the result until acknowledgement. Settings can use the
// shared wizard for unrelated network and core-management dialogs meanwhile.
func (m *Model) inlineInstallState() *core.Model {
	if m.completedInstall != nil {
		return m.completedInstall
	}
	return &m.wizard
}

func (m *Model) syncInlineInstall() tea.Cmd {
	m.reconcileInstallResult()
	if m.snapshot.Installed {
		m.downloads.FinishFirstInstall()
	}
	if m.inlineVersionCtx != nil && (!m.wizard.Inline || m.snapshot.Installed || m.snapshotStale || m.installPlatformUnavailable() || m.snapshot.ReleaseDownloadDiagnostic != nil) {
		m.stopInlineVersionCheck()
	}
	if m.completedInstall != nil || m.wizard.Inline || m.busy || m.quitting || m.page != "overview" || m.feedbackDialogOpen() || !overviewSetupVisible(m.navigationOptions()) {
		return nil
	}
	return m.beginInlineInstall(false, false)
}

func (m *Model) installPlatformUnavailable() bool {
	return corestatus.InstallIssue(m.snapshot, m.locale) != ""
}

func (m *Model) beginInlineInstall(local, takeFocus bool) tea.Cmd {
	if m.job == "install" || m.quitting {
		return nil
	}
	if m.busy {
		if !m.wizard.Inline || (m.job != "check-update" && m.job != "resolve" && m.job != "prepare") {
			return nil
		}
		m.abortLookup()
	}
	if !m.wizard.Inline || m.wizard.Step == core.Result {
		cfg, mirror := m.downloads.Saved, m.downloads.FirstInstallMirror
		m.wizard, m.downloads = core.New(), downloads.New()
		m.downloads.Saved, m.downloads.FirstInstallMirror = cfg, mirror
		m.downloads.Reset()
		m.downloads.Prefix.Placeholder = m.tr("wizard.network.prefix_placeholder")
		m.wizard.Inline = true
	}
	m.wizard.Open, m.downloads.Open = false, false
	m.wizard.Step = core.Source
	m.wizard.Focus, m.wizard.InstallRequested = "install", false
	if takeFocus {
		m.browsePage("overview")
		m.focus, m.scroll = "setup.install", 0
	} else if m.page == "overview" && m.focus == "core.install" {
		m.focus = "setup.install"
	}
	if m.installPlatformUnavailable() {
		m.blurInlineInput()
		if strings.HasPrefix(m.focus, "setup.") {
			m.focus, m.scroll = "content", 0
		}
		return nil
	}
	if local || m.snapshot.ReleaseDownloadDiagnostic != nil {
		if !m.wizard.LocalMode {
			m.wizardActivate("local-mode")
			m.message, m.failure = "", ""
		}
		if local || takeFocus || m.focus == "setup.install" {
			m.focus, m.wizard.Focus = "setup.local", "local"
			m.wizard.Local.Focus()
			m.revealContentFocus()
			return textinput.Blink
		}
		return nil
	}
	m.wizard.LocalMode = false
	if m.wizard.UpdateCheck.LatestVersion != "" || m.wizard.Specific {
		return nil
	}
	return m.checkInstallVersion()
}

func (m *Model) openWizard(local bool) tea.Cmd {
	if !m.snapshotReady || m.snapshotStale && !m.snapshot.Installed {
		return nil
	}
	if m.snapshotReady && !m.snapshot.Installed {
		return m.beginInlineInstall(local, true)
	}
	if m.busy || m.quitting {
		return nil
	}
	m.wizard.Inline = false
	return m.openManagementWizard(local)
}

func (m *Model) handleInlineWizardResult(v wizardMsg) tea.Cmd {
	previous := m.focus
	focused := m.inlineInstallFocused()
	// A failed follow-up read cannot undo the completed installation.
	// Update still receives the original error for its status notification.
	if m.wizard.Inline && v.installCommitted && v.refreshError != nil {
		v.err = nil
	}
	cmd := m.handleWizardResult(v)
	if !m.wizard.Inline || v.kind == "save-network" {
		return cmd
	}
	var transport *download.Error
	if v.kind == "install" && m.wizard.FailedStage == "download" && v.refreshError == nil &&
		errors.As(v.err, &transport) && !diag.RequiresAttention(v.err) && !m.wizard.Cancelling {
		m.wizard.Problem = m.tr("dashboard.setup.packageInterrupted")
	}
	if v.kind == "install" && m.wizard.Cancelling && diag.CancellationOnly(v.err) && !m.snapshot.Installed {
		m.wizard.Step, m.wizard.Focus = core.Source, "install"
		m.wizard.Problem, m.wizard.FailedKind, m.wizard.FailedStage = "", "", ""
		m.wizard.Cancelling, m.wizard.InstallCancelled = false, true
		m.wizard.Transfers = core.Transfers{}
		m.message = m.tr("dashboard.setup.installCancelled")
	}
	// Results may arrive after a page switch or a Tab. Only replace the control
	// that owned this operation; a background result never moves page focus.
	if focused && !m.downloads.Open {
		switch v.kind {
		case "install-check":
			switch previous {
			case "setup.install", "setup.resolve", "setup.change-route", "setup.choose-file":
				m.focus = "setup.install"
				if v.err != nil {
					m.focus = "setup.resolve"
				}
			}
		case "install", "upgrade":
			m.focus = m.installStatus().ResultFocus()
			if m.wizard.InstallCancelled {
				m.focus = "setup.install"
			} else if m.wizard.Problem != "" {
				m.focus = "setup.retry"
			}
		case "prepare":
			if m.wizard.Step == core.Confirm && m.wizard.Focus == "back" {
				m.focus = "setup.back"
			}
		}
		if m.wizard.Problem != "" && (previous == "setup.install" || previous == "setup.resolve") && (v.kind == "resolve" || v.kind == "prepare") {
			m.focus = "setup.resolve"
			if v.kind == "prepare" && m.wizard.LocalMode {
				m.focus = "setup.local"
				m.wizard.Local.Focus()
			}
		}
		if m.focus != previous {
			m.revealContentFocus()
		}
	}
	if m.wizard.Problem != "" {
		m.failure = m.wizard.Problem
	} else {
		m.failure = ""
	}
	if v.kind == "install" && v.err == nil {
		m.downloads.FinishFirstInstall()
		w := &m.wizard
		m.completedInstall = &core.Model{Step: core.Result, Result: v.result, LocalMode: w.LocalMode,
			Transfers: w.Transfers, Progress: w.Progress, Plan: w.Plan}
		m.wizard.Inline = false
	}
	return cmd
}

func (m *Model) inlineInputActive() bool {
	return m.page == "overview" && m.inlineInstallVisible() && !m.sidebarOpen &&
		!m.wizard.Open && !m.downloads.Open &&
		!m.inlineInstallCompact() &&
		m.inlineField(m.focus) != nil
}

func (m *Model) inlineField(id string) *textinput.Model {
	w := &m.wizard
	if w.Step != core.Source {
		return nil
	}
	switch id {
	case "setup.local":
		if w.LocalMode {
			return &w.Local
		}
	case "setup.version-input":
		if !w.LocalMode && w.Specific {
			return &w.Version
		}
	case "setup.prefix", "setup.proxy-url":
		if !w.LocalMode {
			return m.downloads.Field(strings.TrimPrefix(id, "setup."))
		}
	}
	return nil
}

func (m *Model) inlineInstallCompact() bool {
	g := m.viewport()
	return core.CompactSetup(g.Width, m.width, g.Height)
}

func (m *Model) updateInlineInput(msg tea.Msg) tea.Cmd {
	if !m.inlineInputActive() {
		return nil
	}
	if !m.inputVisible(m.focus) {
		// A wheel event can move the focused field offscreen. Discard
		// hidden edits and only scroll back on an explicit user gesture.
		switch msg.(type) {
		case tea.KeyPressMsg, tea.PasteMsg, nil:
			m.revealContentFocus()
		}
		return nil
	}
	m.wizard.Focus = strings.TrimPrefix(m.focus, "setup.")
	return m.updateWizardInput(msg)
}

func (m *Model) blurInlineInput() {
	m.wizard.Local.Blur()
	m.wizard.Version.Blur()
	m.downloads.Prefix.Blur()
	m.downloads.Proxy.Blur()
}

func (m *Model) inlineCanInstall() bool {
	return !m.inlineInstallCompact() && !m.installPlatformUnavailable() && m.installReady()
}

func (m *Model) installReady() bool {
	return !m.busy && !m.quitting && m.wizard.CanInstall(m.snapshot.ReleaseDownloadDiagnostic != nil, m.downloads.Route(), m.downloads.Base())
}

func (m *Model) inlineInstallHint() string {
	if m.inlineInstallCompact() && m.job != "install" {
		return m.tr("navigation.hints.back")
	}
	switch m.focus {
	case "setup." + networkview.MirrorGuide:
		return m.controlActionHelp(m.tr("wizard.network.mirrors"))
	case "setup." + networkview.CopyMirrorGuide:
		return m.controlActionHelp(m.tr("wizard.network.copy_mirror_link"))
	}
	if m.inlineInputActive() {
		if m.focus == "setup.prefix" || m.focus == "setup.proxy-url" {
			return m.controlActionHelp(m.tr("dashboard.setup.finishAddress"))
		}
		if m.wizard.Problem != "" && (m.wizard.FailedKind == "resolve" || m.wizard.FailedKind == "prepare") {
			return m.controlActionHelp(m.tr("empty.retry"))
		}
		if !m.inlineCanInstall() {
			return m.tr("navigation.hints.browse")
		}
		return m.tr("dashboard.setup.inputHint")
	}
	w := m.inlineInstallState()
	if m.focus == "setup.install" {
		if !m.inlineCanInstall() {
			return m.tr("navigation.hints.browse")
		}
		if o := m.layoutOptions(); w.Step == core.Source && m.installGuideAvailable(o, dashboardGeometry(o)) {
			hint := m.tr("dashboard.setup.installHint")
			if m.arrival.active() {
				hint += " · " + m.tr("navigation.hints.back")
			}
			return hint
		}
	}
	if w.ReadingStatus() {
		return m.tr("navigation.content")
	}
	if w.Step == core.Installing {
		return ""
	}
	if m.completedInstall != nil && !m.busy {
		var label string
		switch m.focus {
		case "setup.start":
			label = m.tr("dashboard.action.start")
		case "setup.import":
			label = m.tr("dashboard.setup.importSubscription")
		case "setup.refresh":
			label = m.tr("header.refresh")
		case "setup.done":
			label = m.tr("dashboard.setup.viewOverview")
		case "setup.geo-details":
			if w.Details {
				label = m.tr("wizard.details_hide")
			} else {
				label = m.tr("wizard.details_show")
			}
		}
		if label != "" {
			return m.tr("dashboard.setup.resultActionHint", label)
		}
	}
	if w.Step == core.Result {
		return m.tr("dashboard.setup.resultHint")
	}
	return m.tr("dashboard.setup.hint")
}

func (m *Model) inlineInstallKey(k tea.KeyPressMsg) (bool, tea.Cmd) {
	if !m.inlineInstallFocused() {
		return false, nil
	}
	key := k.String()
	if key == "esc" && m.completedInstall != nil && !m.busy {
		m.dismissInstallResult()
		return true, nil
	}
	if key == "esc" && m.wizard.ReadingStatus() {
		m.returnToNavigation()
		return true, nil
	}
	if m.inlineInstallCompact() {
		if key == "esc" {
			if m.job == "install" {
				m.cancelTask(false)
			} else {
				m.returnToNavigation()
			}
			return true, nil
		}
		switch key {
		case "q", "tab", "shift+tab", "1", "2", "3", "4", "5", "6", "7":
			return false, nil
		default:
			return !bubbleskey.Matches(k, toggleKeyHintsKey), nil
		}
	}
	editing := m.completedInstall == nil && m.inlineInputActive()
	if !editing && shortcuts.InstallLanguage.Matches(k) && m.installLanguageAvailable() {
		if k.IsRepeat {
			return true, nil
		}
		return true, m.switchInstallLanguage()
	}
	if key == "enter" || !editing && (key == "space" || key == " ") {
		if k.IsRepeat && (m.completedInstall != nil || m.focus == "setup."+networkview.MirrorGuide || m.focus == "setup."+networkview.CopyMirrorGuide) {
			return true, nil
		}
		if m.revealBeforeActivation(k) || !m.targetVisible(m.focus) {
			return true, nil
		}
		if editing {
			if !m.inputVisible(m.focus) {
				m.revealContentFocus()
				return true, nil
			}
			if m.focus == "setup.prefix" || m.focus == "setup.proxy-url" {
				if m.busy {
					return true, nil
				}
				if err := m.downloads.Route().ValidateForSave(); err != nil {
					m.downloadFieldError(err)
					m.wizard.FailedKind = "save-network"
					return true, nil
				}
				m.blurInlineInput()
				m.focus, m.wizard.Focus = "setup.install", "install"
				m.revealContentFocus()
				return true, nil
			}
			if m.wizard.Problem != "" && (m.wizard.FailedKind == "prepare" || m.wizard.FailedKind == "resolve") {
				return true, m.inlineInstallActivate("setup.resolve")
			}
			return true, m.inlineInstallActivate("setup.install")
		}
		return true, m.inlineInstallActivate(m.focus)
	}
	if m.completedInstall != nil {
		return false, nil
	}
	if editing {
		switch key {
		case "tab", "shift+tab":
			delta := 1
			if key == "shift+tab" {
				delta = -1
			}
			m.blurInlineInput()
			m.cycleFocus(delta)
			return true, textinput.Blink
		case "esc":
			m.blurInlineInput()
			m.returnToNavigation()
			return true, nil
		default:
			return true, m.updateInlineInput(k)
		}
	}
	// A read-only first-run query must not trap users who want to import a
	// profile, choose another route, or use an executable they already have.
	if key == "n" && m.job != "install" {
		m.openDownloads()
		return true, nil
	}
	if m.job != "install" && (key == "a" || key == "b" || key == "i") {
		if m.busy {
			m.abortLookup()
		}
		m.wizard.InstallRequested = false
		return false, nil
	}
	switch key {
	case "esc":
		if m.job == "install" {
			m.cancelTask(false)
			return true, nil
		}
	}
	return false, nil
}

func (m *Model) inlineInstallActivate(id string) tea.Cmd {
	if handled, cmd := m.clearInputField(id); handled {
		return cmd
	}
	if !strings.HasPrefix(id, "setup.") || m.page != "overview" || !m.inlineInstallVisible() || m.quitting {
		return nil
	}
	w := &m.wizard
	action := strings.TrimPrefix(id, "setup.")
	if m.completedInstall != nil {
		switch action {
		case "geo-details":
			m.completedInstall.Details = !m.completedInstall.Details
			m.revealContentFocus()
		case "done":
			if !m.startingInstalledCore() {
				m.dismissInstallResult()
			}
		case "import":
			if !m.busy && m.installStatus().CanImport() {
				m.dismissInstallResult()
				m.navigate("profiles")
				m.focusBodyControl("profiles.url")
				_, cmd := m.profileAction("profiles.url")
				return cmd
			}
		case "start":
			if !m.busy && m.installStatus().ResultAction() == "start" {
				cmd := m.setCoreRunning(true)
				m.completedInstall.StartRequest = m.id
				m.completedInstall.StartError = ""
				m.notification.operation.Inline = true
				return cmd
			}
		case "refresh":
			if !m.busy && m.installStatus().ResultAction() == "refresh" {
				return m.refresh()
			}
		}
		return nil
	}
	w.Focus = action
	if m.installPlatformUnavailable() && w.Step != core.Installing {
		return nil
	}
	if m.job == "install" {
		if action == "cancel" {
			return m.wizardActivate(action)
		}
		return nil
	}
	if m.busy {
		switch action {
		case "network", "version", "method", networkview.MirrorGuide, networkview.CopyMirrorGuide:
		case "local", "version-input", "prefix", "proxy-url":
			if m.job != "resolve" && m.job != "prepare" && m.job != "check-update" {
				return nil
			}
			m.abortLookup()
		default:
			return nil
		}
	}
	switch action {
	case networkview.MirrorGuide, networkview.CopyMirrorGuide:
		if w.Step == core.Source && !w.LocalMode && (!m.busy || m.job == "check-update") {
			return m.mirrorGuideAction(action)
		}
	case "version", "method":
		if w.Step == core.Source {
			m.openPageSelectionMenu("overview", id, m.installSelect(id))
		}
	case "back":
		if w.Step != core.Confirm {
			return nil
		}
		return m.beginInlineInstall(w.LocalMode, true)
	case "done":
		if w.Step != core.Result {
			return nil
		}
		if w.Problem != "" {
			w.Transfers = core.Transfers{}
			m.returnToInstallForm()
			break
		}
		w.Inline = false
		m.failure, m.message = "", ""
		m.scroll = 0
		m.blurInlineInput()
		m.returnToNavigation()
	case "job-route":
		if w.Step == core.Result && w.Problem != "" && !w.LocalMode {
			m.openDownloads()
		}
	case "network":
		m.openDownloads()
	case "change-route":
		if w.FailedKind == "install-check" {
			w.Focus, m.focus = "method", "setup.method"
			m.revealContentFocus()
		}
	case "choose-file":
		if w.FailedKind == "install-check" {
			return m.beginInlineInstall(true, false)
		}
	case "local", "version-input", "prefix", "proxy-url":
		m.focus = id
		return m.updateInlineInput(nil)
	case "install", "retry", "resolve":
		if action == "install" {
			if !m.inlineCanInstall() {
				return nil
			}
			if w.Step == core.Source && !w.LocalMode && m.downloads.Changed() {
				m.stopInlineVersionCheck()
				w.InstallRequested = true
				return m.saveInlineRoute()
			}
		}
		cmd := m.wizardActivate(action)
		m.revealContentFocus()
		return cmd
	}
	return nil
}

func (m *Model) inlineInstallCard(o dashboardOptions, width int) core.InstallCard {
	w := m.inlineInstallState()
	g := dashboardGeometry(o)
	status, _, color := headerCoreState(o)
	guided := m.installGuideAvailable(o, g)
	v := core.SetupView{
		SetupStatus: m.installStatus(), Model: w, Now: o.Now,
		Controls: widget.ControlState{Focus: m.focus, PointerFocus: m.pagePointer, Hover: m.hover, Plain: o.PlainButtons, Dim: o.Dim, Surface: theme.Panel},
		Status:   status, StatusColor: color, Busy: m.busy,
		Compact: core.CompactSetup(width, m.width, g.Height),
		Guided:  guided && w.ShowSummary(),
		Light:   o.EffectiveTheme == prefs.ThemeLight,
		Bar:     m.downloadBar(0, theme.Panel, widget.ProgressStrip),
	}
	switch w.Step {
	case core.Source:
		v.Issue = corestatus.InstallIssue(m.snapshot, m.locale)
		v.CanInstall = v.Issue == "" && !v.Compact && m.installReady()
		v.Form = m.installSourceForm(width, true)
		v.RouteChanged = m.downloads.Changed()
		v.InstallWidth = max(m.installLabelWidth("wizard.download_install"), m.installLabelWidth("dashboard.setup.installLocal"))
		if !o.StateUnavailable && !o.Snapshot.Installed && o.CoreAction == "" {
			v.Status = "○ " + m.tr("dashboard.status.notInstalled")
		}
		if m.busy && (m.job == "resolve" || m.job == "prepare") {
			v.Preparing = o.Spinner + " " + layout.Clean(m.message)
		}
	case core.Confirm:
		v.CanInstall = !v.Compact && !m.installPlatformUnavailable() && m.installReady()
	case core.Installing, core.Result:
		v.Method = m.downloads.Base().Method
	}
	return v.Card(width, g.Height, o.BodyTopRows, o.installOnly)
}
