package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
)

// Motion and wheel messages only change pointer styling and the viewport.
// Avoid data reconciliation and focus repair for these high frequency events.
func (m *Model) updateRulesMouse(event tea.MouseMsg) bool {
	if m.page != "rules" || m.providersOpen || m.menu.IsOpen() || m.network.Open || m.wizard.Open || m.downloads.Open || m.form != "" || m.notification.NeedsMouseUpdate() {
		return false
	}
	switch event.(type) {
	case tea.MouseMotionMsg:
		previous := m.hover
		m.mouse(event)
		if m.sidebarOpen && event.Mouse().X >= min(frame.SidebarWidth, m.width) {
			m.hover = ""
		}
		if m.hover != previous {
			m.renderLayout()
		}
		return true
	case tea.MouseWheelMsg:
		scroll, hover, sidebarOffset := m.scroll, m.hover, m.sidebar.viewport.YOffset()
		m.mouse(event)
		g := m.viewport()
		m.scroll = min(m.scroll, max(0, m.total-g.Height))
		point := event.Mouse()
		m.hover = m.rulesPointerTarget(point.X, point.Y)
		if m.sidebarOpen || m.sidebar.viewport.YOffset() != sidebarOffset {
			m.hover = ""
		}
		if m.scroll != scroll || m.hover != hover || m.sidebar.viewport.YOffset() != sidebarOffset {
			m.renderLayout()
		}
		return true
	}
	return false
}

// A wheel event also contains the current pointer position. Resolve its target
// against the new logical offset, including rules newly entering the viewport.
func (m *Model) rulesPointerTarget(x, y int) string {
	g := m.viewport()
	if x >= g.X && x < g.X+g.Width && y >= g.Y && y < g.Y+g.Height {
		x, y = x-g.X, y-g.Y+m.scroll
		// Resolve link cells on the row under the pointer without styling the
		// rest of the viewport a second time.
		for _, target := range m.ruleFrame(g.Width, g.Height, m.layoutOptions().BodyTopRows).Window(g.Width, y, 1).Targets {
			if target.Contains(x, y) {
				return target.ID
			}
		}
		return ""
	}
	for _, target := range m.targets {
		if target.Contains(x, y) {
			return target.ID
		}
	}
	return ""
}
