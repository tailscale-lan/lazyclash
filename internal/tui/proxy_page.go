package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
)

func (m *Model) proxyFrame() *proxies.Frame {
	o := dashboardOptions{Page: m.page, Width: m.width, Height: m.height, Snapshot: m.snapshot,
		HideKeyHints: m.keyHints.hidden, InlineInstall: m.page == "overview" && m.inlineInstallVisible(),
		StateUnavailable: !m.snapshotReady || m.snapshotStale}
	return m.proxyFrameFor(o)
}

func (m *Model) proxyFrameFor(o dashboardOptions) *proxies.Frame {
	o.BodyRange, o.BodyTopRows = false, 0
	g := dashboardGeometry(o)
	backend, _ := m.backend.(proxies.DelayBackend)
	state, _ := m.corePageState()
	empty, hasEmpty := m.listEmptyState()
	selector := ""
	if m.menu.IsOpen() && m.menu.HasSelect() {
		selector = m.menu.Anchor().ID
	}
	return &proxies.Frame{
		Icons: m.icons(),
		Model: &m.proxies, Context: m.ctx, Snapshot: m.snapshot, Locale: m.locale,
		DelayBackend: backend, CoreState: state, CoreEmpty: empty, CoreIdle: m.coreListIdle(), HasCoreEmpty: hasEmpty,
		Page: m.page, PointerFocus: m.pagePointer, Focus: m.focus, Hover: m.hover, Scroll: m.scroll, Visible: m.targets,
		Width: m.width, Height: m.height, WideWidth: frame.SidebarMinWidth, BodyWidth: g.Width, BodyTop: g.Y, BodyHeight: g.Height,
		Shape: m.controlShape(), Theme: m.effectiveTheme(), Dim: m.dashboardDimmed(), Plain: m.lowColor(), Monochrome: m.monochrome(),
		Spinner: m.probeSpinner.View(), OpenSelect: selector,
		SnapshotReady: m.snapshotReady, SnapshotStale: m.listsStale(), Busy: m.busy, Quitting: m.quitting,
		SidebarOpen: m.sidebarOpen, MenuOpen: m.menu.IsOpen(),
		RevealBlocked: m.providersOpen || m.form != "" || m.wizard.Open || m.downloads.Open ||
			m.network.Open || m.notification.Panel.Open || m.sidebarOpen || m.menu.IsOpen() && !m.routeMenuOpen(),
		Bookmark: m.pageViews["proxies"].proxyBookmark(),
	}
}

func (state pageViewState) proxyBookmark() proxies.Bookmark {
	return proxies.Bookmark{Focus: state.focus, Scroll: state.scroll, Group: state.group, Node: state.node}
}

func proxyPageView(bookmark proxies.Bookmark) pageViewState {
	return pageViewState{focus: bookmark.Focus, scroll: bookmark.Scroll, group: bookmark.Group, node: bookmark.Node}
}

func (m *Model) applyProxyFrame(frame *proxies.Frame) tea.Cmd {
	m.focus, m.hover, m.scroll = frame.Focus, frame.Hover, frame.Scroll
	if frame.BookmarkChanged {
		if m.pageViews == nil {
			m.pageViews = make(map[string]pageViewState)
		}
		m.pageViews["proxies"] = proxyPageView(frame.Bookmark)
	}
	for _, report := range frame.Reports {
		if report.Err != nil {
			m.reportProxyDelayError(report.Err)
		} else {
			m.notifyProxyTestIssues(report)
		}
	}
	var refresh, selection tea.Cmd
	if frame.RefreshNeeded {
		refresh = m.requestCoreRefresh()
	}
	if frame.Selection.Node != "" {
		selection = m.selectProxyMember(frame.Selection.Group, frame.Selection.Node)
	}
	return tea.Batch(refresh, selection)
}

func (m *Model) syncProxies() tea.Cmd {
	frame := m.proxyFrame()
	cmd := frame.Sync()
	if frame.ObservedScope {
		switch {
		case frame.ScopeChanged:
			m.overview.Group = ""
			if m.routeMenuOpen() {
				m.menu.Dismiss()
			}
		case m.overview.Group != "" && m.snapshot.Mode.Actual == "rule" && frame.Ready() && m.snapshot.Mode.Error == "":
			if _, _, present := frame.Group(m.overview.Group); !present {
				m.overview.Group = ""
			}
		}
	}
	if m.providersOpen {
		// Catalog refresh can repair the page while the modal owns focus.
		frame.Focus = m.focus
	}
	return tea.Batch(m.applyProxyFrame(frame), cmd)
}

func (m *Model) proxyKey(key tea.KeyPressMsg) (bool, tea.Cmd) {
	frame := m.proxyFrame()
	handled, cmd := frame.Key(key)
	return handled, tea.Batch(m.applyProxyFrame(frame), cmd)
}

func (m *Model) proxySearchKey(key tea.KeyPressMsg) tea.Cmd {
	// Tab walks the shell's controls as well as the page's search field.
	switch key.String() {
	case "tab", "shift+tab":
		m.proxies.BlurSearch()
		if key.String() == "tab" {
			m.cycleFocus(1)
		} else {
			m.cycleFocus(-1)
		}
		return nil
	}
	frame := m.proxyFrame()
	cmd := frame.SearchKey(key)
	return tea.Batch(m.applyProxyFrame(frame), cmd)
}

func (m *Model) closeProxySearches() {
	frame := m.proxyFrame()
	frame.CloseSearches()
	m.applyProxyFrame(frame)
}

func (m *Model) openProxyLink(index int, fromRule bool) {
	m.browsePage("proxies")
	frame := m.proxyFrame()
	frame.OpenLink(index, fromRule)
	m.applyProxyFrame(frame)
}

func (m *Model) focusProxySearch() tea.Cmd {
	frame := m.proxyFrame()
	cmd := frame.FocusSearch()
	return tea.Batch(m.applyProxyFrame(frame), cmd)
}

func (m *Model) closeProxySearch() bool {
	frame := m.proxyFrame()
	closed := frame.CloseSearch()
	m.applyProxyFrame(frame)
	return closed
}

// A plain wheel event changes the viewport, not the data or keyboard focus.
// Popups and notifications keep their normal event and visibility handling.
func (m *Model) updateProxyWheel(event tea.MouseWheelMsg) bool {
	if m.page != "proxies" || m.menu.IsOpen() || m.network.Open || m.wizard.Open || m.downloads.Open || m.form != "" || m.notification.NeedsMouseUpdate() {
		return false
	}
	scroll, hover, sidebarOffset := m.scroll, m.hover, m.sidebar.viewport.YOffset()
	openTip := m.tooltip.open
	m.mouse(event)
	g := m.viewport()
	m.scroll = min(m.scroll, max(0, m.total-g.Height))
	if m.scroll != scroll || m.hover != hover || m.sidebar.viewport.YOffset() != sidebarOffset || m.tooltip.open != openTip {
		m.renderLayout()
	}
	return true
}
