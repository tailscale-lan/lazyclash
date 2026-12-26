package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestContentScrollbarClicksMoveByPageAndRailPosition(t *testing.T) {
	m := proxyHoverModel(t, 48)
	m.width = 200
	m.layout()
	g := dashboardGeometry(m.dashboardOptions())
	maximum := max(0, m.total-g.Height)
	if maximum <= 0 {
		t.Fatal("fixture does not overflow the content viewport")
	}
	railX := min(m.width-1, g.X+g.Width)
	cell := ansi.Strip(ansi.Cut(strings.Split(m.screen, "\n")[g.Y], railX, railX+1))
	if cell != "│" && cell != "┃" {
		t.Fatalf("content scrollbar rail is not visible by default: %q", cell)
	}

	click := func(x, y int) {
		t.Helper()
		m, _ = update(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	}
	click(railX, g.Y+g.Height-1)
	if want := min(maximum, max(1, g.Height-1)); m.scroll != want {
		t.Fatalf("down marker moved to %d, want %d", m.scroll, want)
	}
	click(railX, g.Y)
	if m.scroll != 0 {
		t.Fatalf("up marker did not return to the top, got %d", m.scroll)
	}
	click(railX, g.Y+g.Height/2)
	if m.scroll <= 0 || m.scroll >= maximum {
		t.Fatalf("rail click did not select an interior position: %d/%d", m.scroll, maximum)
	}
	m.scroll = 0
	m.layout()
	markerX := min(m.width-1, g.X+g.Width)
	click(markerX, g.Y+g.Height-1)
	if m.scroll == 0 {
		t.Fatal("visible direction marker did not respond to a click")
	}
	m.scroll = maximum
	m.layout()
	click(markerX, g.Y+g.Height-1)
	if m.scroll >= maximum {
		t.Fatal("bottom up marker did not move the content upward")
	}
}

func TestSidebarScrollbarButtonsMoveCompactDrawer(t *testing.T) {
	m := proxyHoverModel(t, 48)
	m.width, m.height = 80, 9
	m.sidebarOpen = true
	m.layout()
	g := sidebarGeometry(m.dashboardOptions(), true)
	railCell := ansi.Strip(ansi.Cut(strings.Split(m.screen, "\n")[g.menuY], g.width-1, g.width))
	if railCell != "│" && railCell != "┃" {
		t.Fatalf("sidebar scrollbar rail is not visible by default: %q", railCell)
	}
	down := findTarget(t, m, sidebarScrollDownID)
	if down.W == 0 {
		t.Fatal("compact drawer did not expose a down button")
	}
	before := m.sidebar.viewport.YOffset()
	m, _ = update(m, tea.MouseClickMsg{X: down.X, Y: down.Y, Button: tea.MouseLeft})
	if m.sidebar.viewport.YOffset() <= before {
		t.Fatalf("down button did not move the drawer: %d -> %d", before, m.sidebar.viewport.YOffset())
	}
	up := findTarget(t, m, sidebarScrollUpID)
	m, _ = update(m, tea.MouseClickMsg{X: up.X, Y: up.Y, Button: tea.MouseLeft})
	if m.sidebar.viewport.YOffset() != before {
		t.Fatalf("up button did not move the drawer back: got %d, want %d", m.sidebar.viewport.YOffset(), before)
	}
	rail := findTarget(t, m, sidebarScrollRailID)
	m, _ = update(m, tea.MouseClickMsg{X: rail.X, Y: rail.Y + rail.H - 1, Button: tea.MouseLeft})
	if !m.sidebar.viewport.AtBottom() {
		t.Fatal("drawer rail did not jump to its last item")
	}
}
