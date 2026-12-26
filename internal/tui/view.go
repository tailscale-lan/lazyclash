package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) resize(v tea.WindowSizeMsg) tea.Cmd {
	oldHeight := m.height
	m.overview.CancelDrag()
	m.cancelProfileDrag()
	if m.page == "settings" || m.page == "overview" || m.providersOpen || m.form == customizationForm || m.form == "profile-settings" || m.tooltip.pointer.ID != "" {
		m.hover = ""
	}
	if m.page == "proxies" {
		m.proxyFrame().PrepareResize(max(1, v.Width))
	}
	m.arrival.sized = true
	m.sidebar.reveal = true
	wasWide := m.customizationWide()
	m.width, m.height = max(1, v.Width), max(1, v.Height)
	m.keepWorkspacePreviewOnResize(wasWide)
	if m.focus == settingsSectionsID && !m.settingsPageHeader().owns(settingsSectionsID) {
		m.focus = "settings.language"
	}
	if m.form == "website-list" {
		m.websiteList.reveal = true
	} else if m.page == "overview" && m.form == "" {
		m.normalizeWebsiteCardFocus()
	}
	if m.page == "connections" {
		m.resizeConnectionSortFocus()
	}
	m.wizard.Reveal = true
	m.network.Reveal = true
	if m.page == "connections" && m.connections.Detail == nil && strings.HasPrefix(m.focus, "connection.") {
		m.revealConnection()
	}
	if m.page == "rules" && strings.HasPrefix(m.focus, "rule.") {
		m.revealRule()
	}
	m.revealContentFocus()
	if oldHeight > m.height && m.form == clientPreferenceForm && m.clientSetting.id == settings.AdvancedID {
		return tea.ClearScreen
	}
	return nil
}

func (m *Model) populatePageBody(o *dashboardOptions) frame.Geometry {
	g := dashboardGeometry(*o)
	if o.InlineInstall {
		card := m.inlineInstallCard(*o, g.Width)
		o.Body.Block = card.Block
		o.installClock = card.Clock
		if m.inlineInstallState().Step == core.Source && !core.CompactSetup(g.Width, m.width, g.Height) {
			// Preserve the status badge if the card's heading scrolls away.
			scroll, _ := o.Body.Viewport(o.Scroll, g.Height)
			o.Header.coreStatusInBody = scroll <= card.StatusRow && card.StatusRow < scroll+g.Height
		}
		return g
	}
	switch m.page {
	case "connections":
		view := m.connectionView()
		widget.ResizeInput(&m.connections.Search, view.SearchWidth(g.Width))
		o.Body = m.connectionWindow(g.Width, g.Height)
		if o.BodyTopRows > 0 {
			o.Body.Top = m.connectionView().Toolbar(g.Width, o.BodyTopRows)
		}
	case "logs":
		controls := m.logControls()
		m.logs.ResizeInput(g.Width, controls)
		if m.width >= 70 && m.logs.Reading().Paused {
			state, _ := m.corePageState()
			if m.logs.NeedsPauseSummary(state, o.BodyTopRows > 0) {
				o.Header.summary = m.tr("header.paused")
			}
		}
		if o.BodyTopRows > 0 {
			o.Body.Top = m.logs.Toolbar(g.Width, o.BodyTopRows, controls)
		}
		o.Body.Block = m.logs.View(m.logContext(g.Width))
	case "rules":
		rules := m.ruleFrame(g.Width, g.Height, o.BodyTopRows)
		widget.ResizeInput(&m.rules.Search, rules.SearchWidth(g.Width))
		o.Body = rules.Window(g.Width, m.scroll, g.Height)
		if o.BodyTopRows > 0 {
			o.Body.Top = rules.Toolbar(g.Width, o.BodyTopRows)
		}
	case "profiles":
		profiles := m.profileView()
		grid := profiles.Grid(g.Width)
		start := max(0, min(m.scroll, grid.Total-g.Height))
		o.Body.Block = profiles.Paint(grid, start, min(grid.Total, start+g.Height))
		o.Body.Start, o.Body.Total = start, grid.Total
	case "proxies":
		widget.ResizeInput(&m.proxies.Search, proxies.SearchInputWidth(g.Width))
		proxies := m.proxyFrameFor(*o)
		o.Body = proxies.Window()
		if o.BodyTopRows > 0 {
			o.Body.Top = proxies.FixedToolbar()
		}
	}
	return g
}

func (m *Model) layout()       { m.renderFrame(true) }
func (m *Model) renderLayout() { m.renderFrame(false) }

func (m *Model) renderFrame(repairFocus bool) {
	if m.page == "connections" && m.connections.Frame == nil {
		defer m.beginConnectionFrame()()
	}
	cache := &dashboardFrame{}
	if repairFocus {
		m.repairPageFocus(cache)
	}
	m.prepareFrame()
	o := m.navigationOptions()
	o.tooltips = &m.tooltip
	o.Sidebar = &m.sidebar
	o.settingsPointerFocus = m.settings.PointerFocus
	// Lay out the expanded controls before deriving their keyboard hints.
	p := &m.notification.Panel
	var expanded string
	if p.Open {
		expanded, _ = p.Render(m.notification.Items, m.width, m.height, notice.View{Locale: m.locale, PlainButtons: m.lowColor(), Icons: m.icons()})
	}
	o.Scroll = m.scroll
	_, _, o.EditingInput = m.activeInputField()
	modal := o.Dim
	o.OverlayOwnsKeys = modal || p.Open || m.menu.IsOpen() || m.connections.Detail != nil
	o.Header = m.pageHeader()
	// The overview uses foreground and background colors as pixels. Render
	// its complete layer before dimming, including the install card and chart.
	if modal && !m.lowColor() && o.Page == "overview" {
		o.Dim = false
	}
	g := m.populatePageBody(&o)
	if !modal && !o.HideKeyHints && !o.suppressFooter {
		o.Hints = m.contextHints()
		if !o.OverlayOwnsKeys && !m.quitting && m.inlineInstallFocused() &&
			m.installLanguageAvailable() && !core.CompactSetup(g.Width, m.width, g.Height) {
			_, o.installLanguageName = m.alternateLanguage()
		}
	}
	hoveredIcon := m.tooltip.pointer.ID
	if o.OverlayOwnsKeys {
		// The active dialog owns the anchors. Paint its backdrop independently.
		o.tooltips = nil
		m.tooltip.anchors, m.tooltip.offscreen = m.tooltip.anchors[:0], layout.Region{}
	}
	base, hits, total, notifications := drawDashboardFrame(o, cache)
	m.notification.layoutWidth, m.notification.layoutHeight, m.notification.layoutPage = m.width, m.height, m.page
	if modal {
		// Keep contrast for pixel graphics and capsule ends while dimming.
		if !o.Dim || o.CapsuleSwitches && !o.PlainSwitches {
			base = theme.ShadeBackdrop(base, m.colorProfile, o.EffectiveTheme == prefs.ThemeLight)
		} else {
			base = theme.Backdrop(base)
		}
	}
	m.total = total
	m.scroll = min(m.scroll, max(0, total-g.Height))
	m.screen, m.targets = base, hits
	if !modal && !m.sidebarOpen && !m.menu.IsOpen() {
		cards := cache.overview.Cards
		if overviewSetupVisible(o) {
			cards = nil // Setup focuses its install control directly.
		}
		m.decorateContentFocus(g, notifications, cards)
		m.rememberPageView()
	}
	if strings.HasPrefix(m.focus, "notification.") && !m.notification.Panel.Open && !modal && !m.sidebarOpen {
		if _, ok := layout.Find(hits, m.focus); !ok {
			m.restoreNotificationFocus()
			m.layout()
			return
		}
	}
	m.renderOverlay(base, &o)
	if m.dialogLayerOpen() {
		if len(m.targets) == 0 {
			// A resize notice replaced the dialog; its scoped results end.
			m.discardScope()
		}
		// The notification layer sits above the dialog drawn this frame.
		notifications = m.renderDialogNotifications(o)
	}
	if p.Open {
		// Details replace the cards and own input above the page or dialog.
		m.screen = layout.Overlay(m.screen, expanded, p.Bounds.X, p.Bounds.Y, m.width, m.height)
		m.targets = p.Targets
	}
	m.notification.Overlays = notifications
	if o.OverlayOwnsKeys {
		targets := m.targets
		if m.dialogLayerOpen() {
			targets = append(slices.Clone(targets), m.notification.Targets()...)
		}
		if m.menu.IsOpen() {
			targets = nil
		}
		m.tooltip.sync(targets, m.tooltipFocus(), m.hover, m.locale)
	}
	if modal && m.modalHeight() < m.height {
		// Modal layout can change focus or the available actions on this frame.
		o.Help, o.Dim = m.contextHelp(), false
		if !m.busy && len(m.targets) == 0 {
			o.Help = m.tr("navigation.hints.dialogBack")
			if m.form == "profile-document" {
				o.Help = m.tr("navigation.hints.quit")
			}
		}
		o.tooltips, o.Focus = &m.tooltip, m.tooltipFocus()
		o.EditingInput = o.EditingInput || m.network.Open && m.network.EditingText()
		footer, _ := dashboardKeyHints(o)
		line := theme.Render(layout.Pad("  "+footer, o.Width), theme.Foreground, theme.ShellBackground, false)
		m.screen = m.screen[:strings.LastIndexByte(m.screen, '\n')+1] + line
	}
	if hoveredIcon != "" && m.hover == hoveredIcon && m.tooltip.pointer.ID == "" {
		// A layout change moved the icon out from beneath a stationary pointer.
		m.hover = ""
		m.renderLayout()
		return
	}
	m.paintTooltip(&o, g, cache)
}

func (m *Model) prepareFrame() {
	m.dialogBounds = layout.Region{}
	switch m.inputLayer() {
	case layerPage, layerDrawer, layerNumber:
		m.dialogPointer = ""
	}
	if m.sidebarVisible() {
		m.sidebarOpen = false
		if m.focus == "menu" {
			m.focus = "nav." + m.page
		}
	} else if !m.sidebarOpen && strings.HasPrefix(m.focus, "nav.") {
		// Folding navigation leaves content visible; only an explicit menu
		// action opens the compact drawer.
		m.focus = "menu"
	}
	// The inspector shares the page footer. Repair its focus before deriving
	// the active command so a resize or a closed connection takes effect now.
	if m.page == "connections" && m.connections.Detail != nil && m.focus == "conn.close" &&
		(connections.DismissOnly(m.width, m.height) || !m.canCloseDetail()) {
		m.focus = "conn.back"
	}
}

func (m *Model) renderOverlay(base string, o *dashboardOptions) {
	switch m.contentLayer() {
	case layerNetwork:
		m.screen, m.targets = m.renderNetwork(base)
	case layerWizard:
		m.screen, m.targets = m.renderWizard(base)
	case layerMirrorGuide:
		if m.downloads.Open {
			base, _ = m.renderWizard(base)
			base = theme.ShadeBackdrop(base, m.colorProfile, o.EffectiveTheme == prefs.ThemeLight)
		}
		m.screen, m.targets = m.renderMirrorGuide(base)
	case layerProviders:
		m.screen, m.targets = m.renderProviders(base)
	case layerConnection:
		if m.connections.Detail != nil {
			m.screen, m.targets = m.connectionInspector(m.detailActive()).Render(base, m.width, m.height)
			m.coverDialog(m.connections.DetailBounds)
		} else {
			m.screen, m.targets = m.renderConnectionsCloseAll(base)
		}
	case layerForm:
		switch m.form {
		case "website-list":
			m.screen, m.targets = m.renderWebsiteList(base)
			if m.menu.IsOpen() {
				m.reanchorMenu(m.targets)
				m.screen = m.renderMenu(m.screen, m.modalHeight())
			}
		case "website-editor":
			m.screen, m.targets = m.renderWebsiteEditor(base)
		case clientUpdateForm:
			if m.about != nil {
				base = theme.ShadeBackdrop(m.about.View().Content, m.colorProfile, o.EffectiveTheme == prefs.ThemeLight)
			}
			m.screen, m.targets = m.renderClientUpdate(base)
		case terminalForm:
			m.screen, m.targets = m.renderTerminalPrompt(base)
		case iconPreviewForm:
			m.screen, m.targets = m.renderIconPreview(base)
		case lingerForm:
			m.screen, m.targets = m.renderLingerConfirmation(base)
		case "tun-confirm":
			m.screen, m.targets = m.renderTUNConfirmation(base)
		default:
			m.screen, m.targets = m.renderProfileForm(base)
			if m.form == "profile-delete" && m.menu.IsOpen() {
				m.renderReplacementMenu()
			}
			if m.ownsIncrementalMenu() && m.menu.IsOpen() && len(m.targets) == 0 {
				m.dismissMenu()
			}
		}
	default:
		if m.menu.IsOpen() {
			m.reanchorMenu(m.targets)
			m.screen = m.renderMenu(base, dashboardContentBottom(*o))
		}
	}
}

func (m Model) View() tea.View {
	if m.about != nil && m.form != clientUpdateForm {
		return m.about.View()
	}
	profile := m.colorProfile
	if m.noColor {
		profile = colorprofile.ASCII
	}
	// Style the canvas cells only. View's foreground/background properties emit
	// OSC 10/11 and change the terminal's default palette, which we do not own.
	light := m.effectiveTheme() == prefs.ThemeLight
	screen, noticeY := m.ctrlCNotice(m.arrivalScreen())
	view := tea.NewView(theme.Adapt(theme.Render(screen, theme.Foreground, m.canvasBackground(), false), profile, light))
	view.Images = m.switchImages(screen, light)
	view.KeyboardEnhancements.ReportEventTypes = true
	view.ReportFocus = true // Blurring disarms a pending Ctrl+C confirmation.
	view.AltScreen = true
	view.MouseMode = tea.MouseModeAllMotion
	view.Cursor = m.inputCursor()
	if view.Cursor != nil {
		if view.Cursor.Position.Y >= noticeY {
			view.Cursor = nil
		} else {
			view.Cursor.Color = theme.ForegroundForProfile(view.Cursor.Color, profile, light)
		}
	}
	return view
}
