package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestProviderIconActionsShowTooltips(t *testing.T) {
	m, b := proxyProviderPanelModel(t)
	for _, tc := range []struct{ id, key string }{
		{"provider.update." + b.proxies[0].Name, "providers.update"},
		{"provider.update." + b.proxies[4].Name, "providers.reload"},
		{"providers.all", "providers.update_all"},
	} {
		hit := findTarget(t, m, tc.id)
		model, _ := m.Update(tea.MouseMotionMsg{X: hit.X + hit.W/2, Y: hit.Y})
		m = model.(Model)
		if m.hover != tc.id || m.tooltip.pointer.ID != tc.id {
			t.Fatalf("hovering %s did not arm its tooltip: hover=%q pointer=%q", tc.id, m.hover, m.tooltip.pointer.ID)
		}
		model, _ = m.Update(m.tooltip.generation)
		m = model.(Model)
		if m.tooltip.open != tc.id || !strings.Contains(ansi.Strip(m.screen), m.tr(tc.key)) {
			t.Fatalf("%s tooltip did not show %q", tc.id, m.tr(tc.key))
		}
	}
}
