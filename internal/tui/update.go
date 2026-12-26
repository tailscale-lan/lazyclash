package tui

import (
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/about"
	"github.com/nelvko/lazyclash/internal/tui/pages/logs"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	"github.com/nelvko/lazyclash/internal/tui/pages/rules"
	"github.com/nelvko/lazyclash/internal/tui/panels/downloads"
	"github.com/nelvko/lazyclash/internal/tui/panels/providers"
)

// Foreground preferences use the active job. Key hints can save concurrently
// and track their own generation.
type preferenceSaved interface {
	preferenceJobID() uint64
	applyPreference(*Model) tea.Cmd
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, tick := msg.(about.Tick); tick || m.about != nil {
		if handled, cmd := m.updateAbout(msg); handled {
			return m, cmd
		}
	}
	if m.arrival.phase == arrivalPending {
		switch msg.(type) {
		case tea.KeyPressMsg, tea.BlurMsg, tea.PasteMsg, tea.MouseClickMsg, tea.MouseWheelMsg:
			m.arrival.phase = arrivalOff
		}
	}
	if tick, ok := msg.(switchTick); ok {
		cmd := m.advanceSwitchMotion(tick)
		return m, cmd
	}
	if batch, ok := msg.(runtimeResultMsg); ok && m.backgroundLogBatch(batch) {
		next := m.acceptRuntime(batch)
		return m, tea.Batch(next, m.syncNotificationTimers(time.Now()))
	}
	m.profileDialogs.detachEditors()
	// The terminal owns copying. Handle only Ctrl+C that reaches LazyClash,
	// before ordinary input can end a selection or a clipboard request.
	if key, ok := msg.(tea.KeyPressMsg); ok && key.String() == "ctrl+c" {
		cmd := m.pressCtrlC(key, time.Now())
		return m, cmd
	}
	if event, ok := msg.(ctrlCExpired); ok {
		if !m.ctrlQuit.waiting && m.ctrlQuit.deadline == event.deadline {
			m.ctrlQuit = ctrlCState{}
		}
		return m, nil
	}
	if m.ctrlQuit.waiting {
		switch msg.(type) {
		case tea.KeyPressMsg, tea.MouseMsg, tea.PasteMsg:
			if m.isInstallCancelOnExit(msg) {
				m.cancelTask(false)
				m.layout()
			}
			return m, nil
		}
	} else if m.ctrlQuit.hint != "" {
		switch msg.(type) {
		case tea.KeyPressMsg, tea.MouseClickMsg, tea.PasteMsg, tea.BlurMsg:
			m.ctrlQuit = ctrlCState{}
		}
	}
	switch msg.(type) {
	case tea.BlurMsg, tea.KeyPressMsg, tea.PasteMsg, tea.MouseClickMsg:
		m.profileDialogs.yamlPaste.abandon()
	}
	switch msg.(type) {
	case tea.BlurMsg, tea.WindowSizeMsg, tea.KeyPressMsg, tea.PasteMsg:
		m.endProfileTextareaSelection()
	}
	if mouse, ok := msg.(tea.MouseMsg); ok && m.page == "overview" && (m.form == "" || m.form == "website-list") {
		wasDragging := m.overview.Dragging()
		handled, cmd := m.overviewWebsiteDragMouse(mouse)
		if handled {
			m.layout()
			return m, cmd
		}
		if wasDragging && !m.overview.Dragging() {
			// A lost release may be followed by a hover on empty space.
			// Repaint the cleared gesture even when hover itself stays empty.
			m.layout()
		}
	}
	if motion, ok := msg.(tea.MouseMotionMsg); ok {
		if handled, cmd := m.updateDashboardHover(motion); handled {
			return m, cmd
		}
	}
	if mouse, ok := msg.(tea.MouseMsg); ok && m.updateRulesMouse(mouse) {
		return m, nil
	}
	if wheel, ok := msg.(tea.MouseWheelMsg); ok && m.updateProxyWheel(wheel) {
		return m, nil
	}
	var cmd tea.Cmd
	previousPage, initialFocus := m.page, m.tooltipFocus()
	wasProbeVisible := m.probeSpinnerVisible()
	switch v := msg.(type) {
	case tooltipDelayMsg:
		if !m.tooltip.showAfterDelay(v) {
			return m, nil
		}
		m.renderLayout()
		return m, m.syncNotificationTimers(time.Now())
	case *tooltipFocusMsg:
		if !m.tooltip.showFocused(v, m.tooltipFocus()) {
			return m, nil
		}
		m.renderLayout()
		return m, m.syncNotificationTimers(time.Now())
	case tea.FocusMsg:
		m.blurred = false
	case tea.BlurMsg:
		m.blurred = true
		m.switchMotion = switchMotion{}
		m.overview.CancelDrag()
		m.cancelProfileDrag()
		if strings.HasPrefix(m.hover, overview.WebsiteDragPrefix) {
			m.hover = ""
		}
	case websiteListSavedMsg:
		cmd = m.acceptWebsiteList(v)
	case websiteChangeMsg:
		cmd = m.acceptWebsiteChange(v)
	case mirrorOpenFailedMsg:
		if !m.quitting && m.targetVisible(v.target) {
			m.showMirrorGuideURL()
		}
	case manualCommandViewedMsg:
		if v.err != nil && m.network.Open {
			m.network.Problem = layout.Clean(m.localizeError(v.err))
		}
	case customizationResult:
		cmd = m.acceptCustomization(v)
	case workspaceLocalDiff:
		m.acceptWorkspaceLocalDiff(v)
	case lingerAuthorizationMsg:
		cmd = m.finishLingerAuthorization(v)
	case tunAuthorizationMsg:
		cmd = m.finishTUNAuthorization(v)
	case profileEditorOpenedMsg:
		cmd = m.acceptProfileEditor(v)
	case overrideEditorPreparedMsg:
		cmd = m.acceptOverrideExternal(v)
	case runtimeConfigLoadedMsg:
		cmd = m.acceptRuntimeConfig(v)
	case profileEditorExitedMsg:
		cmd = m.finishProfileEditor(v)
	case profileSettingsLoadedMsg:
		cmd = m.acceptProfileSettings(v)
	case proxies.DelayWake:
		frame := m.proxyFrame()
		cmd = frame.AcceptDelay(v)
		cmd = tea.Batch(m.applyProxyFrame(frame), cmd)
	case proxies.TestCanceledExpired:
		m.proxies.ExpireCanceledTest(v)
	case keyHintsProgressMsg:
		if !m.keyHints.pending || m.keyHints.generation != v.generation {
			return m, nil
		}
		m.keyHints.showPending = true
	case keyHintsSavedMsg:
		cmd = m.acceptKeyHintsSaved(v)
	case preferenceSaved:
		if !m.finishJob(v.preferenceJobID()) {
			return m, nil
		}
		cmd = v.applyPreference(&m)
		if m.quitting && !m.keyHints.pending {
			return m, tea.Quit
		}
	case clientInstalled:
		m.finishClientInstall(v)
		if m.quitting && !m.busy && !m.keyHints.pending {
			return m, tea.Quit
		}
	case clientUpdateResult:
		m.acceptClientUpdate(v)
	case notice.Expired:
		m.expireNotification(v)
	case networkMsg:
		if v.id != m.id || !m.network.Open {
			return m, nil
		}
		cmd = m.acceptNetwork(v)
		if m.quitting && !m.busy && !m.keyHints.pending {
			return m, tea.Quit
		}
	case controlCopyMsg:
		cmd = m.acceptControlCopy(v)
	case proxyCopyMsg:
		cmd = m.acceptProxyCopy(v)
	case coreStatusMsg:
		m.acceptCoreStatus(v)
	case tea.ColorProfileMsg:
		m.colorProfile = v.Profile
		m.arrival.colored = true
	case tea.ImageSupportMsg, tea.ModeReportMsg, tea.EnvMsg, uv.UnknownOscEvent, uv.UnknownApcEvent, uv.PrimaryDeviceAttributesEvent:
		cmd = m.updateSwitchCapabilities(v)
		return m, cmd
	case tea.BackgroundColorMsg:
		if v.Color != nil && m.theme == prefs.ThemeAuto {
			m.terminalLight = !v.IsDark()
		}
	case providers.ReadResult, providers.Poll, providers.UpdateResult:
		cmd = m.updateProviders(v)
	case rules.ReadResult:
		if m.acceptRules(v) && v.Err == nil {
			cmd = m.observeCoreState(v.Snapshot.State)
		}
	case runtimeResultMsg:
		cmd = m.acceptRuntime(v)
	case overview.IPResult:
		m.overview.AcceptIP(v)
	case overview.WebsiteTestResult:
		cmd = m.overview.AcceptWebsiteTest(m.ctx, m.backend.TestWebsite, v)
	case logs.RecoveryExpired:
		m.logs.ExpireRecovery(v)
	case runtimeEndedMsg:
		cmd = m.acceptRuntimeEnded(v)
	case runtimeRetryMsg:
		if v.generation == m.runtime.generation && !m.runtime.active {
			cmd = m.syncRuntime()
		}
	case parentCanceledMsg:
		m.overview.Stop()
		m.proxies.CloseTests()
		m.stopRuntime()
		m.rules.Stop()
		m.providers.Stop()
		m.stopCoreStatus()
		if m.busy {
			m.cancelTask(true)
		} else {
			return m, tea.Quit
		}
	case tea.WindowSizeMsg:
		cmd = tea.Batch(cmd, m.resize(v))
	case resultMsg:
		customDocumentSaved := m.form == "profile-document" && m.profileDialogs.customization.returnFromDoc && v.actionSucceeded && v.id == m.id
		var done bool
		cmd, done = m.acceptActionResult(v)
		if done {
			return m, cmd
		}
		if customDocumentSaved {
			cmd = tea.Batch(cmd, m.refreshCustomizationDocument(v.err))
		}
	case wizardMsg:
		if !m.finishJob(v.id) {
			return m, nil
		}
		cmd = m.acceptWizardResult(v)
		if m.quitting && !m.keyHints.pending {
			return m, tea.Quit
		}
	case inlineVersionMsg:
		m.acceptInlineVersion(v)
	case downloads.Result:
		if v.ID != m.id {
			return m, nil
		}
		cmd = m.handleDownloadResult(v)
		if m.quitting && !m.busy && !m.keyHints.pending {
			return m, tea.Quit
		}
	case nextProgressMsg:
		if m.job == "client-install" && v.id == m.id && v.ctx.Err() == nil {
			m.clientUpdate.detail = m.tr("client_update.progress", float64(v.progress.Downloaded)/(1<<20))
			if v.progress.Stage == "verify" {
				m.clientUpdate.detail = m.tr("client_update.verify")
			}
			cmd = waitProgress(v.ctx, v.updates)
		} else {
			cmd = m.advanceInstallProgress(v)
		}
	case spinner.TickMsg:
		if v.ID == m.probeSpinner.ID() {
			if m.probeSpinnerVisible() {
				m.probeSpinner, cmd = m.probeSpinner.Update(v)
				if cmd != nil {
					m.renderLayout()
				}
			}
			return m, cmd
		}
		if next, handled := m.providers.Tick(v); handled {
			if next != nil {
				m.renderLayout()
			}
			return m, next
		}
		if m.busy {
			m.spinner, cmd = m.spinner.Update(v)
		}
	case profiles.PathMatchesMsg:
		if m.pathForm() {
			m.paths.Accept(v)
		}
	case tea.ClipboardMsg:
		if v.Clipboard() == ansi.SystemClipboard {
			cmd = m.acceptTerminalClipboard(v.Content)
		}
	case yamlPasteTimeout:
		m.expireYAMLClipboard(v)
	case profiles.PasteTimeout:
		if v.Deadline == m.profilesUI.PasteDeadline {
			cmd = m.finishProfilePaste("")
		}
	case tea.MouseMsg:
		previousScroll := m.scroll
		cmd = m.mouse(v)
		if _, wheel := v.(tea.MouseWheelMsg); wheel && m.page == "rules" && m.scroll != previousScroll {
			g := m.viewport()
			m.scroll = min(m.scroll, max(0, m.total-g.Height))
			point := v.Mouse()
			m.hover = m.rulesPointerTarget(point.X, point.Y)
		}
	case tea.PasteMsg:
		cmd = m.forwardTextInput(v)
	case tea.KeyPressMsg:
		if e := m.activeYAMLClipboardEditor(); e != nil && yamlPasteKey(e, v) {
			cmd = m.requestYAMLClipboard(e)
			break
		}
		var quit bool
		cmd, quit = m.handleKey(v)
		if quit {
			return m, cmd
		}
	default:
		cmd = m.forwardTextInput(msg)
	}
	if m.about != nil {
		switch msg.(type) {
		case tea.WindowSizeMsg, tea.BlurMsg, tea.FocusMsg, tea.ColorProfileMsg:
			_, animation := m.about.Handle(msg)
			cmd = tea.Batch(cmd, animation)
		}
	}
	if m.ctrlQuit.waiting && !m.busy && !m.keyHints.pending {
		exit := m.ctrlCWorkSettled()
		if m.quitting {
			return m, exit
		}
		cmd = tea.Batch(cmd, exit)
	}
	m.reconcileStartPort()
	m.syncNotification()
	inline := m.syncInlineInstall()
	m.reconcileProfiles()
	previousFocus := m.focus
	nextProxies := m.syncProxies()
	if result, ok := msg.(resultMsg); ok && result.actionSucceeded && result.hasSnapshot && m.page == "proxies" &&
		previousFocus == m.notification.operation.Key && previousFocus == "mode."+m.snapshot.Mode.Actual {
		// An explicitly activated mode keeps Enter while its list restores its scroll.
		m.focus = previousFocus
	}
	m.reconcileMenu()
	var completion tea.Cmd
	if m.pathForm() {
		completion = m.paths.Request(m.pathInputValue())
	} else {
		m.paths.Reset()
	}
	next := m.syncRuntime()
	if lookup := m.syncIPInfo(false); lookup != nil {
		cmd = tea.Batch(cmd, lookup)
	}
	nextRules := m.syncRules()
	var nextProviders tea.Cmd
	if m.providersOpen {
		nextProviders = m.providerFrame().Sync()
	}
	if expiry := m.syncProfileExpiry(msg, previousPage); expiry != nil {
		cmd = tea.Batch(cmd, expiry)
	}
	if m.page != previousPage {
		m.cancelClientUpdate()
		m.tooltip.dismiss()
	}
	if m.overview.Dragging() && (!m.websiteInteractionsAvailable() || m.menu.IsOpen()) {
		m.overview.CancelDrag()
	}
	if m.profilesUI.Drag.Active() && !m.profileDragAvailable() {
		m.cancelProfileDrag()
	}
	var focusRequest string
	if key, ok := msg.(tea.KeyPressMsg); ok && m.tooltipFocus() != initialFocus {
		switch key.String() {
		case "tab", "shift+tab", "left", "right", "up", "down", "h", "j", "k", "l", "home", "end", "pgup", "pgdown":
			m.tooltip.leaveIcon()
			focusRequest = m.tooltipFocus()
		}
	}
	if !wasProbeVisible && m.probeSpinnerVisible() {
		// A fresh spinner ignores ticks left over from an earlier run.
		m.probeSpinner = spinner.New(spinner.WithSpinner(spinner.MiniDot))
		cmd = tea.Batch(cmd, m.probeSpinner.Tick)
	}
	if tick := m.providers.TakeFirstTick(); tick != nil {
		cmd = tea.Batch(cmd, tick)
	}
	cmd = tea.Batch(cmd, m.loadWorkspaceLocalDiff())
	m.prepareArrival()
	m.layout()
	if focusRequest != "" && focusRequest == m.tooltipFocus() {
		cmd = tea.Batch(cmd, m.tooltip.delayFocus(focusRequest))
	}
	if animation := m.syncSwitchMotion(); animation != nil {
		cmd = tea.Batch(cmd, animation)
	}
	timers := m.syncNotificationTimers(time.Now())
	if inline != nil || timers != nil || completion != nil || next != nil || nextRules != nil || nextProviders != nil || nextProxies != nil {
		return m, tea.Batch(cmd, inline, timers, completion, next, nextRules, nextProviders, nextProxies)
	}
	return m, cmd
}
