package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func menuMouse(m widget.Menu, index int, button tea.MouseButton) tea.MouseClickMsg {
	r := m.OptionRegion(index)
	return tea.MouseClickMsg{X: r.X, Y: r.Y, Button: button}
}

func selectProfileMenuItem(t *testing.T, m *Model, id string) {
	t.Helper()
	for range m.menu.Items() {
		if m.menu.SelectedItem().ID == id {
			return
		}
		m.menu.Key(special(tea.KeyDown))
	}
	t.Fatalf("menu action %q is unavailable", id)
}
