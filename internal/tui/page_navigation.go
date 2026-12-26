package tui

import (
	"cmp"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type pageViewState struct {
	scroll               int
	focus                string
	profile, group, node string
}

func pageControl(id string) bool {
	return id != "menu" && !strings.HasPrefix(id, "nav.") && !strings.HasPrefix(id, "notification.")
}

func (m *Model) rememberPageView() {
	// Inspector controls have their own focus. Remember the underlying list.
	if m.page == "connections" && (m.connections.Detail != nil || m.connections.Confirming) {
		return
	}
	// Search results are temporary. Keep the underlying navigation position
	// available when search is closed while the sidebar owns focus.
	if m.page == "proxies" && m.proxies.SearchReturn != nil {
		return
	}
	if m.pageViews == nil {
		m.pageViews = make(map[string]pageViewState)
	}
	state := m.pageViews[m.page]
	state.scroll = m.scroll
	if pageControl(m.focus) {
		state.focus = m.focus
		state.profile, state.group, state.node = "", "", ""
		if _, index, ok := profiles.CardAction(m.focus); m.page == "profiles" && ok {
			if ids := profileview.IDs(m.snapshot.Profiles); index < len(ids) {
				state.profile = ids[index]
			}
		}
		if m.page == "proxies" {
			f := m.proxyFrame()
			if !f.Direct() {
				identity := f.FocusIdentity()
				state.group, state.node = identity.Group, identity.Node
			}
		}
	}
	m.pageViews[m.page] = state
}

// Browsing changes the page while retaining ownership of the navigation keys.
func (m *Model) browsePage(page string) {
	m.settings.Shortcut = ""
	if m.providersOpen {
		m.closeProviders()
	}
	m.sidebar.reveal = true
	if page != m.page {
		m.proxies.StopTests()
		if m.page == "proxies" {
			m.closeProxySearches()
		}
		m.rememberPageView()
		m.blurInlineInput()
		m.dismissMenu()
		m.blurPageEditors()
		m.rules.Stop()
		m.page = page
		m.scroll = m.pageViews[page].scroll
		m.checkRuleReturn(false)
		m.hover = ""
	}
	m.focus = "nav." + page
}

func (m *Model) returnToNavigation() {
	m.pagePointer = ""
	if m.providersOpen {
		m.closeProviders()
	}
	m.rememberPageView()
	m.blurInlineInput()
	m.blurPageEditors()
	m.sidebar.reveal = true
	if m.viewport().Sidebar {
		m.focus = "nav." + m.page
	} else {
		m.focus = "menu"
		m.sidebarOpen = false
	}
}

// Keyboard targets include controls outside the visible viewport. Mouse targets
// remain clipped by renderDashboard and never include the logical containers.
func (m *Model) contentTargets() []layout.Region {
	return m.frameTargets(&dashboardFrame{})
}

func (m *Model) frameTargets(cache *dashboardFrame) []layout.Region {
	if m.page == "overview" || m.page == "settings" {
		o := m.navigationOptions()
		g := dashboardGeometry(o)
		if o.InlineInstall {
			return m.inlineInstallCard(o, g.Width).Targets
		}
		o.tooltips = &m.tooltip
		o.settingsPointerFocus = m.settings.PointerFocus
		return cache.keyboardTargets(o, g)
	}
	width := m.viewport().Width
	switch m.page {
	case "connections":
		return m.connectionTargets(width)
	case "rules":
		return m.rulesView().Targets(width)
	case "profiles":
		return m.profileView().Targets(width)
	case "proxies":
		return m.proxyFrame().Targets(width, false)
	case "logs":
		return m.logs.View(m.logContext(width)).Targets
	}
	return nil
}

func (m *Model) fixedContentTargets() []layout.Region {
	o := m.layoutOptions()
	if o.BodyTopRows == 0 {
		return nil
	}
	g := dashboardGeometry(o)
	var b layout.Block
	switch m.page {
	case "proxies":
		b = m.proxyFrameFor(o).FixedToolbar()
	case "rules":
		b = m.ruleFrame(g.Width, g.Height, o.BodyTopRows).Toolbar(g.Width, o.BodyTopRows)
	case "connections":
		b = m.connectionView().Toolbar(g.Width, o.BodyTopRows)
	case "logs":
		b = m.logs.Toolbar(g.Width, o.BodyTopRows, m.logControls())
	}
	for i := range b.Targets {
		b.Targets[i].X += g.X
		b.Targets[i].Y += g.ContentY
	}
	return b.Targets
}

func (m *Model) restoredContentFocus(state pageViewState) string {
	if state.profile != "" {
		return profiles.RestoreFocus(m.snapshot.Profiles, state.focus, state.profile)
	}
	if state.group != "" {
		return m.proxyFrame().RestoreFocus(state.proxyBookmark())
	}
	return state.focus
}

func (m *Model) enterContent() {
	m.sidebarOpen = false
	state := m.pageViews[m.page]
	remembered := m.restoredContentFocus(state)
	hit := m.entryTarget(remembered, state.profile)
	m.focus = cmp.Or(hit.ID, "content")
	if m.focus == "profiles.url" {
		m.profilesUI.FocusURL()
	}
	if hit.H > 0 {
		// A partly visible expanded rule still marks the saved position.
		if hit.ID != remembered || !strings.HasPrefix(hit.ID, "rule.") || hit.Y >= m.scroll+m.viewport().Height || hit.Y+hit.H <= m.scroll {
			m.revealBodyTarget(hit)
		}
	}
	m.rememberPageView()
}

// Entry is a single lookup on large pages. Full keyboard order is only
// needed when explicitly traversing all controls.
func (m *Model) entryTarget(saved, profile string) layout.Region {
	var targets []layout.Region
	switch m.page {
	case "overview", "settings", "logs":
		targets = m.contentTargets()
	}
	if m.page == "overview" && m.inlineInstallVisible() {
		hit := m.installStatus().EntryTarget(m.inlineInstallState(), saved, targets)
		if hit.ID == "" {
			m.scroll = 0
		}
		return hit
	}
	if saved == "content" && m.page != "settings" || saved == profileGlobalOverrideAction && m.pageHeader().enabled(saved) {
		return layout.Region{ID: saved}
	}
	if saved != "" {
		if saved == "network.configure" && m.page == "overview" && !m.navigationOptions().networkView().CanConfigure() {
			saved = "overview.card.dashboard.overview.network"
		}
		var hit layout.Region
		var ok bool
		if targets != nil {
			hit, ok = layout.Find(targets, saved)
		} else {
			hit, ok = m.contentTarget(saved)
		}
		if ok {
			return hit
		}
		if _, ok := layout.Find(m.fixedContentTargets(), saved); ok {
			return layout.Region{ID: saved}
		}
	}
	switch m.page {
	case "overview":
		if !m.snapshotReady {
			if m.initialSnapshotState().Error {
				return layout.Region{ID: "snapshot.retry"}
			}
			break
		}
		if overviewSetupVisible(m.navigationOptions()) {
			return layout.Region{ID: "core.install"}
		}
		for _, hit := range targets {
			if strings.HasPrefix(hit.ID, "overview.card.") {
				return hit
			}
		}
	case "profiles":
		return m.profileView().EntryTarget(profile)
	case "connections":
		if id := m.connections.Selected; id != "" {
			hit, _ := m.contentTarget("connection." + id)
			hit.ID = "connection." + id
			return hit
		}
	case "rules":
		if id := m.rules.SelectedID(m.coreListIdle()); id != "" {
			hit, _ := m.rulesView().Target(id)
			return hit
		}
	case "proxies":
		return m.proxyFrame().NearestTarget("")
	case "logs":
		hit, _ := layout.Find(targets, "logs.list")
		hit.ID = "logs.list"
		return hit
	case "settings":
		if len(targets) > 0 {
			return targets[0]
		}
	}
	return layout.Region{}
}

// Reveal just the control, so selecting a tab keeps a manually scrolled
// settings card in place when the tab and underline are already visible.
func (m *Model) focusBodyControl(id string) {
	m.focus = id
	if hit, ok := m.contentTarget(id); ok {
		m.revealBodyTarget(hit)
	}
}

func (m *Model) revealContentFocus() {
	if m.providersOpen || m.form != "" || m.wizard.Open || m.downloads.Open || m.network.Open || m.notification.Panel.Open || m.sidebarOpen {
		return
	}
	if m.menu.IsOpen() && !m.routeMenuOpen() && !m.menu.SelectOpen(settingsSectionsID) {
		return
	}
	if m.page == "settings" {
		m.revealSettingsFocus()
		return
	}
	if target, ok := m.contentTarget(m.focus); ok {
		m.revealBodyTarget(target)
	}
}

// Resolving one scrolled control should not allocate a target for every
// member of a directory. Keep the full order for explicit Tab traversal.
func (m *Model) contentTarget(id string) (layout.Region, bool) {
	switch m.page {
	case "profiles":
		v := m.profileView()
		return v.Target(v.BodyWidth, id)
	case "rules":
		return m.rulesView().Target(id)
	case "connections":
		width := m.viewport().Width
		list := m.filteredConnections()
		leading := m.connectionBodyPrefix(width, len(list) > 0)
		return m.connectionListView().Target(leading, list, width, id, m.connections.SelectedIndex)
	case "proxies":
		frame := m.proxyFrame()
		frame.Focus = id
		return frame.FocusTarget()
	}
	return layout.Find(m.contentTargets(), id)
}

func (m *Model) segmentNavigation(key string) bool {
	if m.sidebarOpen || m.busy || m.quitting {
		return false
	}
	var step int
	switch key {
	case "left", "h":
		step = -1
	case "right", "l":
		step = 1
	default:
		return false
	}
	var control widget.Segmented
	switch {
	case m.page == "overview" && (strings.HasPrefix(m.focus, "mode.") || m.focus == overview.ReapplyModeID):
		control, _ = m.overviewFrame().ModeControl()
	case m.page == "proxies" && strings.HasPrefix(m.focus, "mode."):
		control = m.proxyFrame().ModeControl()
	case m.page == "connections" && (m.focus == "conn.active" || m.focus == "conn.closed"):
		control = m.connectionView().Tabs()
	default:
		return false
	}
	next := control.NextFocus(step)
	if next == "" {
		return false
	}
	m.focus, m.hover = next, ""
	if !slices.ContainsFunc(m.targets, func(hit layout.Region) bool { return hit.ID == next }) {
		m.revealContentFocus()
	}
	return true
}

func (m *Model) contentNavigationKey(k tea.KeyPressMsg) bool {
	if m.overviewScrollKey(k) {
		return true
	}
	if m.page == "overview" && isRoutePicker(m.focus) && !m.busy && (k.String() == "up" || k.String() == "down") {
		m.activate(m.focus)
		return true
	}
	if strings.HasPrefix(m.focus, "overview.card.") {
		return m.overviewCardKey(k.String())
	}
	if m.focus == "content" {
		switch k.String() {
		case "enter", "space", " ":
			return true
		case "down", "j":
			for _, target := range m.contentTargets() {
				if listTarget(target.ID) {
					m.focus = target.ID
					if strings.HasPrefix(target.ID, "connection.") {
						m.connections.Selected = strings.TrimPrefix(target.ID, "connection.")
					}
					if strings.HasPrefix(target.ID, "rule.") {
						m.selectRule(target.ID)
					}
					m.revealBodyTarget(target)
					return true
				}
			}
		}
	}
	return false
}

func (m *Model) overviewCardPage() overview.PageLayout {
	o := m.navigationOptions()
	if o.InlineInstall || overviewSetupVisible(o) {
		return overview.PageLayout{}
	}
	g := dashboardGeometry(o)
	return o.overviewView(g).Page(g.Width)
}

func (m *Model) overviewCards() []layout.Region {
	return m.overviewCardPage().Cards
}

func (m *Model) overviewCardKey(key string) bool {
	hit, handled := m.overviewCardPage().CardKey(m.focus, key)
	if hit.ID != "" {
		m.focus = hit.ID
		m.revealBodyTarget(hit)
	}
	return handled
}

func (m *Model) decorateContentFocus(g frame.Geometry, overlays []notice.Overlay, cards []layout.Region) {
	if m.pagePointer.Keyboard(m.focus) == "" {
		return
	}
	covered := func(x, y int) bool {
		for _, overlay := range overlays {
			b := overlay.Bounds
			if b.Contains(x, y) {
				return true
			}
		}
		return false
	}
	if m.focus == "content" {
		if g.X == 0 || m.page == "proxies" || m.page == "rules" || m.page == "connections" {
			return
		}
		rows := strings.Split(m.screen, "\n")
		x := g.X - 1
		if !covered(x, g.Y) {
			layout.PutRows(rows, x, g.Y, theme.Render(widget.IconFocus, theme.Focus, theme.Background, false), m.width)
		}
		m.screen = strings.Join(rows, "\n")
		return
	}
	if !strings.HasPrefix(m.focus, "overview.card.") {
		return
	}
	rows := strings.Split(m.screen, "\n")
	outline := func(x, y int, value string) {
		width := ansi.StringWidth(value)
		for offset := 0; offset < width; {
			if covered(x+offset, y) {
				offset++
				continue
			}
			start := offset
			for offset < width && !covered(x+offset, y) {
				offset++
			}
			part := ansi.Cut(value, start, offset)
			layout.PutRows(rows, x+start, y, theme.Render(part, theme.Focus, theme.Panel, false), m.width)
		}
	}
	for _, card := range cards {
		if card.ID != m.focus {
			continue
		}
		for row := 0; row < card.H; row++ {
			y := g.Y + card.Y + row - m.scroll
			if y < g.Y || y >= g.Y+g.Height {
				continue
			}
			x := g.X + card.X
			if row == 0 {
				outline(x, y, "┌"+strings.Repeat("─", card.W-2)+"┐")
			} else if row == card.H-1 {
				outline(x, y, "└"+strings.Repeat("─", card.W-2)+"┘")
			} else {
				outline(x, y, "│")
				outline(x+card.W-1, y, "│")
			}
		}
	}
	m.screen = strings.Join(rows, "\n")
}

func (m *Model) requestQuit() tea.Cmd {
	m.stopInlineVersionCheck()
	m.dismissMenu()
	m.overview.Stop()
	m.providers.Stop()
	m.proxies.CloseTests()
	m.stopRuntime()
	m.rules.Stop()
	m.stopCoreStatus()
	m.quitting = true
	if m.busy {
		m.cancelTask(true)
		return nil
	}
	if m.keyHints.pending {
		return nil
	}
	return tea.Quit
}

func (m *Model) repairPageFocus(cache *dashboardFrame) {
	if m.page == "connections" && (m.connections.Detail != nil || m.connections.Confirming) || m.providersOpen || m.form != "" || m.wizard.Open || m.downloads.Open || m.network.Open || m.notification.Panel.Open || m.menu.IsOpen() {
		return
	}
	if m.page == "connections" && !m.canSortConnections() {
		m.resizeConnectionSortFocus()
	}
	state := m.pageViews[m.page]
	if state.profile != "" && state.focus == m.focus && m.restoredContentFocus(state) != m.focus {
		// Resolve before checking the numeric target: the old slot may still
		// exist while the subscription and its controls moved off screen.
		m.enterContent()
		return
	}
	if !m.busy && (m.focus != "content" || m.page == "settings") && pageControl(m.focus) {
		// A preference save disables activation while the originating control keeps focus.
		valid := m.pageHeader().enabled(m.focus) || m.page == "settings" && m.focus == "key-hints.toggle" && m.keyHints.pending
		if m.page == "overview" && m.focus == "setup.install" && m.inlineVersionCtx != nil {
			valid = true
		}
		if !valid {
			switch {
			case m.page == "proxies" && listTarget(m.focus):
				valid = m.proxyFrame().ListFocusValid()
			case m.page == "connections":
				valid = m.connectionFocusValid()
			case m.page == "rules":
				valid = m.rulesView().FocusValid()
			case m.page == "profiles":
				_, valid = m.contentTarget(m.focus)
			default:
				if _, valid = layout.Find(m.frameTargets(cache), m.focus); !valid {
					_, valid = layout.Find(m.fixedContentTargets(), m.focus)
				}
			}
		}
		if !valid {
			// Stay in Core Management without transferring focus from Start to Restart.
			if m.page == "settings" && (m.focus == "start" || m.focus == "restart" || m.focus == settings.AutostartID) {
				if _, ok := m.contentTarget("install"); ok {
					m.focusBodyControl("install")
					return
				}
			}
			if m.page == "overview" && (isRoutePicker(m.focus) || m.focus == overview.ReapplyModeID) {
				m.focus = "overview.card.dashboard.control.routingMode"
				m.revealContentFocus()
				return
			}
			m.enterContent()
			return
		}
	}
	if state.focus != m.focus || state.group == "" {
		return
	}
	restored := m.restoredContentFocus(state)
	if restored != "" {
		m.focus = restored
		return
	}
	m.focus = cmp.Or(m.proxyFrame().NearestTarget(state.focus).ID, "content")
}

func (m *Model) navigate(page string) {
	m.browsePage(page)
	m.enterContent()
}

func (m *Model) cycleFocus(delta int) {
	if m.providersOpen {
		frame := m.providerFrame()
		frame.CycleFocus(delta)
		m.applyProviderFrame(frame, nil)
		return
	}
	targets, body := m.tabTargets()
	if len(targets) == 0 {
		return
	}
	current := slices.IndexFunc(targets, func(r layout.Region) bool { return r.ID == m.focus })
	// Starting a job removes disabled toolbar actions. Traverse from their
	// place immediately after the address field, not the end of the library.
	if current < 0 && m.page == "profiles" && m.busy && (m.focus == "profiles.add" || m.focus == "profiles.create") {
		current = slices.IndexFunc(targets, func(r layout.Region) bool { return r.ID == "profiles.url" })
		if current >= 0 && delta < 0 {
			current++
		}
	}
	previous := m.focus
	m.focus = targets[widget.NextFocusIndex(current, len(targets), delta < 0)].ID
	if !m.inlineInputActive() {
		m.blurInlineInput()
	}
	if strings.HasPrefix(m.focus, "nav.") {
		m.sidebar.reveal = true
	}
	if strings.HasPrefix(m.focus, "notification.") && !strings.HasPrefix(previous, "notification.") {
		m.notification.restoreFocus = previous
	}
	if m.focus == "profiles.url" {
		m.profilesUI.FocusURL()
	} else {
		m.profilesUI.Blur()
	}
	if strings.HasPrefix(m.focus, "connection.") {
		m.connections.Selected = strings.TrimPrefix(m.focus, "connection.")
		m.reconcileConnections()
	}
	if m.focus != "menu" && !strings.HasPrefix(m.focus, "nav.") {
		// Focusing a search bar can change geometry on other pages.
		if m.page == "profiles" || m.page == "settings" {
			if target, ok := layout.Find(body, m.focus); ok {
				m.revealBodyTarget(target)
			}
		} else if target, ok := m.contentTarget(m.focus); ok {
			m.revealBodyTarget(target)
		}
	}
	if strings.HasPrefix(m.focus, "rule.") {
		m.selectRule(m.focus)
	}
}

func (m *Model) blurPageEditors() {
	m.profilesUI.Blur()
	m.connections.Editing = false
	m.connections.Search.Blur()
	m.proxies.BlurSearch()
	m.rules.Blur()
	m.logs.Blur()
}
