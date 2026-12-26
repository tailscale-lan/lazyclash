package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestProxyDelayClickRetestsWithoutSelectingWithHistory(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	defer func() { m.proxies.StopTests() }()
	const delay = "proxies.delay.0.1"
	proxy := m.snapshot.Proxies["HK 01"]
	url := m.snapshot.ClientSettings.DelayURL()
	proxy.DelayByURL = map[string]controller.ProxyURLHistory{url: {History: []controller.ProxyHistory{{Delay: 149}, {Delay: 150}, {}, {Delay: 87}}}}
	m.snapshot.Proxies["HK 01"] = proxy
	m.layout()
	if label := visibleProxyReading(t, m, delay); label != "87" {
		t.Fatalf("unexpected delay label %q", label)
	}
	readout := findTarget(t, m, delay)
	selected, focus := m.snapshot.Groups[0].Now, m.focus
	m, cmd := update(m, tea.MouseMotionMsg{X: readout.X, Y: readout.Anchor().Y})
	if cmd == nil || m.tooltip.open != "" || m.tooltip.pointer.ID != delay {
		t.Fatal("history should use the usual hover delay")
	}
	m, _ = update(m, m.tooltip.generation)
	screen := ansi.Strip(m.screen)
	if m.tooltip.open != delay || !strings.Contains(screen, "Latency history (ms)") || !strings.Contains(screen, "149  150  Failed  87") ||
		m.focus != focus || m.snapshot.Groups[0].Now != selected || visibleProxyReading(t, m, delay) != "87" {
		t.Fatalf("hover did not show the ordered history while keeping the delay visible: %+v", m.tooltip.bounds)
	}
	if box := m.tooltip.bounds; box.Y+box.H != readout.Anchor().Y {
		t.Fatalf("history %+v is not immediately above the delay row %d", box, readout.Anchor().Y)
	}
	cells := themeViewCells(m)
	x, y := m.tooltip.bounds.X+1, m.tooltip.bounds.Y
	expectThemeColor(t, "history heading", cells.CellAt(x, y).Style.Fg, theme.Foreground)
	for _, tc := range []struct {
		offset int
		color  string
	}{
		{0, theme.ProxyNodeEmphasizedFast},
		{5, theme.ProxyNodeEmphasizedSlow},
		{10, theme.ProxyNodeEmphasizedError},
		{18, theme.ProxyNodeEmphasizedFast},
	} {
		cell := cells.CellAt(x+tc.offset, y+1)
		expectThemeColor(t, "history value", cell.Style.Fg, tc.color)
		expectThemeColor(t, "history background", cell.Style.Bg, theme.TooltipBackground)
	}
	m, cmd = update(m, tea.MouseClickMsg{X: readout.X, Y: readout.Y, Button: tea.MouseLeft})
	if cmd == nil || m.tooltip.open != "" || m.focus != delay || !m.probeSpinnerVisible() || m.snapshot.Groups[0].Now != selected || m.proxies.PendingNode != "" {
		t.Fatalf("delay did not retest in place, focus %q, pending %q", m.focus, m.proxies.PendingNode)
	}
}
