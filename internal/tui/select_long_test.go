package tui

import (
	"image/color"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestSelectPagingHintUsesReadableTextBesideDivider(t *testing.T) {
	for _, preference := range []string{prefs.ThemeDark, prefs.ThemeLight} {
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
			t.Run(preference+"/"+profile.String(), func(t *testing.T) {
				m := Model{width: 24, height: 12, theme: preference, colorProfile: profile}
				d := widget.Select{Value: "node", Items: []widget.MenuItem{{ID: "node", Label: strings.Repeat("上海节点", 30)}}}
				d.Show(&m.menu, layout.Region{ID: "group", W: 12, H: 1})
				m.screen = m.renderMenu("", m.height)
				cells := themeViewCells(m)
				y := -1
				for row, line := range strings.Split(m.screen, "\n") {
					if strings.Contains(ansi.Strip(line), " PgUp/PgDn ") {
						y = row
						break
					}
				}
				if y < 0 {
					t.Fatal("long name did not open a paged reading area")
				}
				// Both cells are on the separator, immediately inside its left frame.
				x := m.menu.Bounds().X + 1
				hint, rule := cells.CellAt(x+1, y), cells.CellAt(x+len(" PgUp/PgDn "), y)
				if hint.Content != "P" || rule.Content != "─" || hint.Style.Bg == nil || hint.Style.Fg == nil || rule.Style.Fg == nil {
					t.Fatalf("missing styled hint or separator: %v / %v", hint, rule)
				}
				ink := func(role string) color.Color {
					return theme.ForegroundForProfile(lipgloss.Color(role), profile, preference == prefs.ThemeLight)
				}
				if ratio := terminalContrast(hint.Style.Fg, hint.Style.Bg); ratio < 4.5 {
					t.Errorf("paging hint contrast %.2f:1, want at least 4.5:1", ratio)
				}
				if rgba(hint.Style.Fg) != rgba(ink(theme.Muted)) || rgba(rule.Style.Fg) != rgba(ink(theme.Divider)) {
					t.Error("paging hint and adjacent rule lost their separate text and divider colors")
				}
			})
		}
	}
}
