package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Paging is a browsing action. Keep its focus on visible content, so Enter
// cannot unexpectedly return to a control on the page the user just left.
func (m *Model) overviewScrollKey(key tea.KeyPressMsg) bool {
	if m.page != "overview" || m.inlineInstallVisible() || key.String() != "pgdown" && key.String() != "pgup" {
		return false
	}
	g := m.viewport()
	delta := max(1, g.Height-1)
	if key.String() == "pgup" {
		delta = -delta
	}
	m.scroll = max(0, min(m.scroll+delta, max(0, m.total-g.Height)))
	if m.focus == "menu" || m.focus == "logo" || strings.HasPrefix(m.focus, "nav.") || strings.HasPrefix(m.focus, "notification.") {
		return true
	}
	m.focus = m.overviewCardPage().PageFocus(m.focus, m.scroll, g.Height)
	return true
}
