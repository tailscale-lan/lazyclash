package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestSettingsHighlightsShareOnlyBlankRows(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.page, m.focus, m.width, m.height = "settings", "editor.configure", 160, 45
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.layout()
	first, second := findTarget(t, m, m.focus), findTarget(t, m, "network")
	if second.Y != first.Y+2 {
		t.Fatal("expected a single gap between controls")
	}
	before := m.screen
	m, _ = update(m, tea.MouseMotionMsg{X: second.X, Y: second.Y})
	cells := themeViewCells(m)
	for _, edge := range []struct {
		y                int
		glyph, ink, fill string
	}{
		{first.Y - 1, "▄", theme.SettingsRowHighlight, theme.Panel},
		{first.Y + 1, "▄", theme.SettingsRowHover, theme.SettingsRowHighlight},
		{second.Y + 1, "▀", theme.SettingsRowHover, theme.Panel},
	} {
		for x := second.X; x < second.X+second.W; x++ {
			cell := cells.CellAt(x, edge.y)
			if cell.Content != edge.glyph {
				t.Fatalf("wrong half-block at %d,%d: %q", x, edge.y, cell.Content)
			}
			expectThemeColor(t, "half-block ink", cell.Style.Fg, edge.ink)
			expectThemeColor(t, "half-block background", cell.Style.Bg, edge.fill)
		}
	}
	m, _ = update(m, tea.MouseMotionMsg{X: second.X, Y: second.Y + 1})
	if m.screen != before {
		t.Fatal("the gap captured hover or left a stale highlight")
	}
}

func TestSettingsSwitchAndSelectHoverHighlightsRowOnlyOverControl(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.page, m.focus, m.settings.Tab = "settings", "settings.language", settings.Resources
	m.width, m.height, m.noColor, m.colorProfile = 160, 45, false, colorprofile.TrueColor
	m.layout()
	idle := themeViewCells(m)
	for _, id := range []string{"key-hints.toggle", "settings.findProcessMode", "settings.etagSupport", settings.AutostartID} {
		hit := findTarget(t, m, id)
		check := func(x int, wantHover string) {
			t.Helper()
			m, _ = update(m, tea.MouseMotionMsg{X: x, Y: hit.Y})
			if m.hover != wantHover || m.focus != "settings.language" || findTarget(t, m, id) != hit {
				t.Fatalf("%s at x=%d: hover=%q, want %q, focus=%q", id, x, m.hover, wantHover, m.focus)
			}
			cells := themeViewCells(m)
			surface := theme.Panel
			if wantHover == id {
				surface = theme.SettingsRowHover
			}
			for _, sample := range []int{hit.X - 1, hit.X, hit.X + hit.W} {
				expectThemeColor(t, id, cells.CellAt(sample, hit.Y).Style.Bg, surface)
			}
			// This cell belongs to the rail or the dropdown fill in either state.
			sample := hit.X + hit.W - 3
			if changed := !cells.CellAt(sample, hit.Y).Equal(idle.CellAt(sample, hit.Y)); changed != (wantHover == id) {
				t.Fatalf("%s at x=%d: control changed=%t, hover=%q", id, x, changed, wantHover)
			}
		}
		start := hit.X + widget.SelectGutter
		if hit.Switch {
			start = hit.X + hit.W - 4
		}
		for x := start; x < hit.X+hit.W; x++ {
			check(x, id)
		}
		for _, x := range []int{start - 1, hit.X, hit.X - 1, hit.X + hit.W} {
			check(x, "")
		}
		if id != settings.AutostartID {
			icon := findTarget(t, m, layout.TooltipPrefix+id)
			check(icon.X-2, "")
			check(icon.X, icon.ID)
			expectThemeColor(t, "help icon", themeViewCells(m).CellAt(icon.X, icon.Y).Style.Fg, theme.Accent)
		}
		for _, x := range []int{hit.X - 1, hit.X + hit.W} {
			check(start, id)
			m, _ = update(m, tea.MouseClickMsg{X: x, Y: hit.Y, Button: tea.MouseLeft})
			if m.focus != "settings.language" || m.menu.IsOpen() || m.busy {
				t.Fatalf("click outside %s at x=%d activated a control or moved focus", id, x)
			}
		}
	}
}

func TestSettingsPointerFocus(t *testing.T) {
	newSettings := func(t *testing.T) Model {
		t.Helper()
		m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
		m.snapshot.CoreSettings.GeoAutoUpdate = "on"
		directionCleanup(t, &m)
		m.page, m.focus = "settings", "nav.settings"
		m.width, m.height = 160, 45
		m.noColor, m.colorProfile = false, colorprofile.TrueColor
		m.layout()
		return m
	}
	checkRow := func(t *testing.T, m Model, id string, highlighted bool) {
		t.Helper()
		assertFocus(t, m, id)
		hit := findTarget(t, m, id)
		row := uv.NewScreenBuffer(m.width, 1)
		uv.NewStyledString(strings.Split(m.screen, "\n")[hit.Y]).Draw(row, row.Bounds())
		// Include the gap before switches and dropdowns to sample their row background.
		found := false
		for x := max(0, hit.X-1); x < hit.X+hit.W; x++ {
			style := row.CellAt(x, 0).Style
			want := style
			want.Bg = lipgloss.Color(theme.SettingsRowHighlight)
			found = found || style.Equal(&want)
		}
		if found != highlighted {
			t.Errorf("%s has focus background = %t, want %t", id, found, highlighted)
		}
	}

	t.Run("switch and Tab", func(t *testing.T) {
		m := newSettings(t)
		const id = "key-hints.toggle"
		m, save := clickTarget(t, m, id)
		m = finishKeyHintsSave(t, m, save)
		if !m.keyHints.hidden {
			t.Fatal("switch did not hide the footer")
		}
		checkRow(t, m, id, false)
		m, _ = update(m, special(tea.KeyF1))
		if m.tooltip.bounds.W == 0 {
			t.Fatal("mouse-focused switch lost its keyboard tooltip")
		}
		m, _ = update(m, special(tea.KeyEscape))
		checkRow(t, m, id, false)
		m, _ = update(m, special(tea.KeyTab))
		checkRow(t, m, "editor.configure", true)
	})
	t.Run("dropdown", func(t *testing.T) {
		m := newSettings(t)
		const id = "settings.theme"
		m, _ = clickTarget(t, m, id)
		if !m.menu.IsOpen() {
			t.Fatal("theme menu did not open")
		}
		m, _ = update(m, special(tea.KeyUp), special(tea.KeyEscape))
		if m.menu.IsOpen() {
			t.Fatal("Esc did not close the menu")
		}
		checkRow(t, m, id, false)
		m, _ = update(m, special(tea.KeyTab))
		checkRow(t, m, "settings.iconStyle", true)
		m, _ = update(m, special(tea.KeyTab))
		checkRow(t, m, "key-hints.toggle", true)
	})
	t.Run("proxy ports", func(t *testing.T) {
		m := newSettings(t)
		const id = "runtime-settings"
		m, cmd := clickTarget(t, m, id)
		m, _ = update(m, actionCmd(t, cmd)())
		if !m.network.Open || m.network.Step != "edit" {
			t.Fatal("port editor did not open")
		}
		m, _ = update(m, special(tea.KeyEscape))
		if m.network.Open {
			t.Fatal("Esc did not close the port editor")
		}
		checkRow(t, m, id, false)
	})
	t.Run("tab strip", func(t *testing.T) {
		m := newSettings(t)
		m, _ = click(m, findTarget(t, m, settings.Network.ID()))
		checkTab := func(tab settings.Tab, keyboard bool) {
			t.Helper()
			id := settings.Tab(tab).ID()
			if m.settings.Tab != tab || m.focus != id {
				t.Fatalf("expected active tab and focus on %s", id)
			}
			hit := findTarget(t, m, id)
			screen := uv.NewScreenBuffer(m.width, m.height)
			uv.NewStyledString(m.screen).Draw(screen, screen.Bounds())
			label := screen.CellAt(hit.X+1, hit.Y)
			underline := screen.CellAt(hit.X+1, hit.Y+1)
			focusMarker := screen.CellAt(hit.X, hit.Y).Content
			if underline.Content != "━" || underline.Style.Fg != lipgloss.Color(theme.Accent) || label.Style.Attrs&uv.AttrBold == 0 {
				t.Errorf("%s did not retain its accent rail and bold title", id)
			}
			if (focusMarker == "›") != keyboard {
				t.Errorf("%s focus marker = %q, want keyboard focus = %t", id, focusMarker, keyboard)
			}
			stops := m.contentTargets()
			for _, other := range settingsTabs {
				if hasAction(stops, other) != (other == id) {
					t.Errorf("%s: expected only the open pane to participate in Tab navigation", other)
				}
				if other == id {
					continue
				}
				hit := findTarget(t, m, other)
				label := screen.CellAt(hit.X+1, hit.Y)
				rail := screen.CellAt(hit.X+1, hit.Y+1)
				if label.Style.Attrs&uv.AttrBold != 0 || rail.Content != "─" || rail.Style.Fg != lipgloss.Color(theme.TabDivider) {
					t.Errorf("%s has active styling while %s is selected", other, id)
				}
			}
		}
		checkTab(settings.Network, false)
		m, _ = update(m, special(tea.KeyRight))
		checkTab(settings.Resources, true)
		// Selecting a pane while a numeric edit is pending also commits the edit.
		m, _ = clickTarget(t, m, "settings.geoUpdateInterval")
		m, _ = update(m, special(tea.KeyEscape), special(tea.KeyEnter))
		m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
		m, _ = update(m, key("5"))
		m, _ = click(m, findTarget(t, m, settings.Network.ID()))
		if m.settings.Number.ID != "" || !m.busy {
			t.Fatal("clicking another tab did not submit the pending edit")
		}
		checkTab(settings.Network, false)
	})
	t.Run("inline number", func(t *testing.T) {
		m := newSettings(t)
		m, _ = click(m, findTarget(t, m, settings.Resources.ID()))
		const id = "settings.geoUpdateInterval"
		m, _ = clickTarget(t, m, id)
		m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
		m, _ = update(m, key("5"))
		if m.settings.Number.ID != id || m.settings.Number.Input.Value() != "5" {
			t.Fatal("mouse-opened inline editor did not accept keyboard input")
		}
		m, _ = update(m, special(tea.KeyEscape))
		if m.settings.Number.ID != "" {
			t.Fatal("Esc did not close the inline editor")
		}
		checkRow(t, m, id, false)
		m, _ = update(m, special(tea.KeyTab))
		checkRow(t, m, "settings.geodataLoader", true)
	})
}
