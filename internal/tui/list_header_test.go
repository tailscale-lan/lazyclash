package tui

import (
	"testing"

	"github.com/nelvko/lazyclash/internal/prefs"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func checkListHeader(t *testing.T, m *Model, searchID string, actions ...string) {
	t.Helper()
	m.colorProfile, m.noColor = colorprofile.TrueColor, false
	m.layout()
	search := findTarget(t, *m, searchID)
	g := dashboardGeometry(m.dashboardOptions())
	screen := themeViewCells(*m)
	for _, id := range actions {
		hit := findTarget(t, *m, id)

		if hit.Y != g.HeaderY || hit.H != 1 || hit.InputWidth != 0 {
			t.Fatalf("%s must be a button on one row: %+v", id, hit)
		}
		stops := 0
		for _, stop := range m.focusTargets() {
			if stop.ID == id {
				stops++
			}
		}
		if stops != 1 {
			t.Fatalf("%s has %d keyboard stops", id, stops)
		}

		x, y := hit.X+hit.W-1, hit.Y
		above, face, below := screen.CellAt(x, y-1), screen.CellAt(x, y), screen.CellAt(x, y+1)
		if above.Content != " " || below.Content != " " || above.Style.Bg != below.Style.Bg ||
			face.Style.Bg == nil || face.Style.Bg == above.Style.Bg {
			t.Fatalf("%s must paint only its shallow face: %+v %+v %+v", id, above, face, below)
		}
	}

	m.noColor = true
	m.layout()
	if got := findTarget(t, *m, searchID); got != search {
		t.Fatalf("color fallback displaced search: %+v → %+v", search, got)
	}
}

func clickAroundHeader(t *testing.T, m Model, hits ...layout.Region) Model {
	t.Helper()
	for _, hit := range hits {
		for _, dy := range []int{-1, 1} {
			m, _ = update(m, tea.MouseClickMsg{X: hit.X + hit.W/2, Y: hit.Y + dy, Button: tea.MouseLeft})
		}
	}
	return m
}

func TestLogsHeaderButtonsStayOnOneRow(t *testing.T) {
	m := redesignedLogsModel(120, 32, 8)
	defer m.stopRuntime()
	checkListHeader(t, &m, "logs.search", "logs.clear", "logs.follow")
	for _, size := range [][2]int{{120, 24}, {60, 32}} {
		m.width, m.height = size[0], size[1]
		m.layout()
		for _, id := range []string{"logs.clear", "logs.follow"} {
			if hit := findTarget(t, m, id); hit.H != 1 {
				t.Fatalf("%dx%d must keep %s on one row: %+v", size[0], size[1], id, hit)
			}
		}
	}
}

func TestConnectionsHeaderButtonsStayOnOneRow(t *testing.T) {
	for _, palette := range []string{prefs.ThemeDark, prefs.ThemeLight} {
		t.Run(palette, func(t *testing.T) {
			m := connectionsModel(t, &fakeBackend{})
			m.width, m.height, m.theme, m.locale = 160, 32, palette, i18n.New(i18n.Chinese)
			checkListHeader(t, &m, "conn.search", "conn.pause", "conn.close-all")
		})
	}
}
