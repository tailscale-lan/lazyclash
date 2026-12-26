package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func assertOptionHover(t *testing.T, m Model, row layout.Region) {
	t.Helper()
	cells := uv.NewScreenBuffer(m.width, m.height)
	uv.NewStyledString(m.screen).Draw(cells, cells.Bounds())
	for x := row.X; x < row.X+row.W; x++ {
		cell := cells.CellAt(x, row.Y)
		if cell.Width == 0 { // Continuation cell of a wide glyph.
			continue
		}
		if cell.Style.Underline != uv.UnderlineNone {
			t.Fatalf("hover underlined the option at (%d, %d)", x, row.Y)
		}
		expectThemeColor(t, "option hover background", cell.Style.Bg, theme.ButtonHoverBackground)
	}
}

func TestSettingsSelectShowsPendingChoiceAcrossColorProfiles(t *testing.T) {
	for _, tc := range []struct {
		name, theme  string
		profile      colorprofile.Profile
		markOwnerRow bool
	}{
		{"Mist ANSI16", prefs.ThemeLight, colorprofile.ANSI, true},
		{"Mariana ANSI16", prefs.ThemeDark, colorprofile.ANSI, false},
		{"Mist ANSI256", prefs.ThemeLight, colorprofile.ANSI256, true},
		{"Mist truecolor", prefs.ThemeLight, colorprofile.TrueColor, true},
		{"Mist no color", prefs.ThemeLight, colorprofile.ASCII, true},
		{"Mariana truecolor", prefs.ThemeDark, colorprofile.TrueColor, false},
		{"No color", prefs.ThemeDark, colorprofile.ASCII, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
			directionCleanup(t, &m)
			m.theme, m.colorProfile, m.noColor = tc.theme, tc.profile, tc.profile == colorprofile.ASCII
			m.page, m.focus, m.width, m.height = "settings", "settings.language", 120, 32
			m.layout()
			ownerMarker := func() bool {
				trigger := findTarget(t, m, "settings.language")
				line := strings.Split(m.View().Content, "\n")[trigger.Y]
				caption := ansi.Strip(ansi.Cut(line, 0, trigger.X))
				return strings.Contains(strings.Join(strings.Fields(caption), " "), "› "+m.tr("dashboard.language.title"))
			}
			if tc.markOwnerRow && !ownerMarker() {
				t.Fatal("closed language selector has no keyboard focus marker")
			}
			if tc.theme == prefs.ThemeLight && tc.profile == colorprofile.TrueColor {
				field := findTarget(t, m, "settings.language")
				screen := themeViewCells(m)
				gap := screen.CellAt(field.X-1, field.Y).Style.Bg
				face := screen.CellAt(field.X+widget.SelectGutter, field.Y).Style.Bg
				expectThemeColor(t, "space between setting name and trigger", gap, theme.MistCard)
				expectThemeColor(t, "dropdown keeps its field background", face, "#f8fafb")
			}
			m, _ = update(m, special(tea.KeyEnter))
			if !m.menu.IsOpen() || tc.markOwnerRow && ownerMarker() {
				t.Fatal("opening the menu did not transfer visible focus to the popup")
			}
			m, _ = update(m, special(tea.KeyHome))
			popupRow := func(index int) string {
				b := m.menu.OptionRegion(index)
				row := strings.Split(m.View().Content, "\n")[b.Y]
				return ansi.Cut(row, b.X, b.X+b.W)
			}
			before := popupRow(1)
			bounds := m.menu.Bounds()
			m, _ = update(m, special(tea.KeyDown))
			after := popupRow(1)
			saved := ansi.Strip(popupRow(0))
			if m.menu.Bounds() != bounds || m.menu.SelectedIndex() != 1 || before == after || !strings.Contains(ansi.Strip(after), "› ") ||
				strings.Contains(saved, "›") || !strings.Contains(saved, "✓") || strings.Contains(ansi.Strip(after), "✓") {
				t.Fatalf("arrow navigation did not indicate the pending option: before %q, after %q", before, after)
			}
			if tc.theme == prefs.ThemeLight && tc.profile == colorprofile.TrueColor {
				screen := themeViewCells(m)
				frame := screen.CellAt(bounds.X, bounds.Y).Style
				ink := theme.ForegroundForProfile(lipgloss.Color(theme.Border), tc.profile, true)
				if frame.Fg == nil || rgba(frame.Fg) != rgba(ink) {
					t.Fatalf("dropdown edge color %v, want theme border %v", frame.Fg, ink)
				}
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.menu.IsOpen() || m.focus != "settings.language" || tc.markOwnerRow && !ownerMarker() {
				t.Fatal("closing the menu did not restore focus to its field")
			}
		})
	}
}

func TestLightSettingsCopyAddressMarksItsRowOnTab(t *testing.T) {
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI, colorprofile.ASCII} {
		t.Run(profile.String(), func(t *testing.T) {
			b := &fakeBackend{snapshot: settingsTestSnapshot()}
			b.snapshot.RuntimeSettings.ProxyUserCount = 1
			b.snapshot.RuntimeSettings.MixedPort = 7897
			m := focusedPortsEntry(b, 160, 45)
			m.theme, m.colorProfile, m.noColor = prefs.ThemeLight, profile, profile == colorprofile.ASCII
			focusControl(&m, "settings.copyProxyAddress")
			m, _ = update(m, shiftTab())
			if m.focus == "settings.copyProxyAddress" {
				t.Fatal("Shift+Tab did not leave the address action")
			}
			m, _ = update(m, special(tea.KeyTab))
			caption := strings.Join(strings.Fields(ansi.Strip(m.View().Content)), " ")
			if m.focus != "settings.copyProxyAddress" || !strings.Contains(caption, "› "+m.tr("settings.proxyAddress")) {
				t.Fatal("Tab returned to the address action without a visible row marker")
			}
		})
	}
}

func TestSettingsSelectArrowContrast(t *testing.T) {
	for _, preference := range []string{prefs.ThemeDark, prefs.ThemeLight} {
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
			m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
			directionCleanup(t, &m)
			m.page, m.focus, m.width, m.height = "settings", "settings.language", 120, 32
			m.theme, m.colorProfile, m.noColor = preference, profile, false
			m.layout()
			hit := findTarget(t, m, "settings.theme")
			x := hit.X + hit.W - 1
			for _, hovered := range []bool{false, true} {
				if hovered {
					m, _ = update(m, tea.MouseMotionMsg{X: x, Y: hit.Y})
				}
				cells := themeViewCells(m)
				arrow := cells.CellAt(x, hit.Y)
				if arrow.Content != widget.IconSelectClosed || arrow.Style.Fg == nil || arrow.Style.Bg == nil {
					t.Fatalf("missing dropdown arrow or colors for %s/%v", preference, profile)
				}
				if ratio := terminalContrast(arrow.Style.Fg, arrow.Style.Bg); ratio < 4.5 {
					t.Errorf("%s/%v hovered=%t: arrow contrast %.2f:1, want at least 4.5:1", preference, profile, hovered, ratio)
				}
			}
		}
	}
}

func TestSelectCheckAndScrollbarColors(t *testing.T) {
	d := widget.Select{Value: "DIRECT", Layout: widget.SelectField}
	for _, name := range strings.Fields("Auto DIRECT Work Group Proxy Office Home One Two Three Four Five") {
		d.Items = append(d.Items, widget.MenuItem{ID: name, Label: name})
	}
	for _, preference := range []string{prefs.ThemeDark, prefs.ThemeLight} {
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI, colorprofile.ASCII} {
			t.Run(preference+"/"+profile.String(), func(t *testing.T) {
				m := Model{width: 24, height: 8, theme: preference, colorProfile: profile}
				d.Show(&m.menu, layout.Region{ID: "policy", X: 2, W: 16, H: 1})
				check := func(ink string) {
					t.Helper()
					m.screen = m.renderMenu("", m.height)
					cells := themeViewCells(m)
					row := m.menu.OptionRegion(1)
					mark := cells.CellAt(row.X+row.W-1, row.Y)
					focus := m.menu.OptionRegion(m.menu.SelectedIndex())
					cursor := cells.CellAt(focus.X, focus.Y)
					if mark.Content != "✓" || cursor.Content != "›" {
						t.Fatalf("missing check or keyboard marker: %q %q", mark.Content, cursor.Content)
					}
					if profile == colorprofile.ASCII {
						if mark.Style.Fg != nil || cursor.Style.Fg != nil {
							t.Fatal("monochrome menu retained color")
						}
						return
					}
					light := preference == prefs.ThemeLight
					if rgba(mark.Style.Fg) != rgba(theme.ForegroundForProfile(lipgloss.Color(ink), profile, light)) ||
						rgba(cursor.Style.Fg) != rgba(theme.ForegroundForProfile(lipgloss.Color(theme.Focus), profile, light)) {
						t.Fatal("check or focus marker lost its semantic color")
					}
					if ratio := terminalContrast(mark.Style.Fg, mark.Style.Bg); ratio < 4.5 {
						t.Errorf("check on %s: contrast %.2f:1, want at least 4.5:1", ink, ratio)
					}
					b := m.menu.Bounds()
					left, right := cells.CellAt(b.X, b.Y+b.H-1), cells.CellAt(b.X+b.W-1, b.Y+b.H-1)
					if left.Content != "│" || right.Content != "│" || rgba(left.Style.Fg) != rgba(right.Style.Fg) ||
						cells.CellAt(b.X+b.W-1, b.Y).Content != "┃" {
						t.Fatal("scroll thumb or matching side borders missing from the long select")
					}
				}
				check(theme.SelectEmphasis)
				m.menu.Key(special(tea.KeyHome))
				check(theme.Accent)
				m.menu.Mouse(tea.MouseMotionMsg(menuMouse(m.menu, 1, tea.MouseLeft)))
				check(theme.SelectEmphasis)
			})
		}
	}
}
