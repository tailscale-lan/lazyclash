package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestIncrementalFocusMarkerUsesThemeFocusColor(t *testing.T) {
	for _, palette := range []struct{ name, focus string }{
		{prefs.ThemeDark, theme.Focus},
		{prefs.ThemeLight, theme.MistAmber},
	} {
		for _, category := range []string{"rules", "proxies", "groups"} {
			t.Run(palette.name+"/"+category, func(t *testing.T) {
				m, _ := customizationFixtureModel(t)
				m.theme, m.colorProfile, m.noColor = palette.name, colorprofile.TrueColor, false
				m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
				m = openWorkspaceEditorFromCard(t, m, category)
				first := findTarget(t, m, overrides.RowID(0))
				m, _ = click(m, first)
				m, _ = update(m, tea.MouseMotionMsg{})
				count := findTarget(t, m, overrides.ListID)
				screen := themeViewCells(m)
				if screen.CellAt(first.X, first.Y).Content == widget.IconFocus || screen.CellAt(count.X, count.Y).Content == widget.IconFocus {
					t.Fatal("click left a keyboard focus marker on the row or list count")
				}
				m, _ = update(m, special(tea.KeyHome))
				check := func(id string, target layout.Region) {
					t.Helper()
					cell := themeViewCells(m).CellAt(target.X, target.Y)
					if cell.Content != widget.IconFocus {
						t.Fatalf("%s: missing focus marker; got %q", id, cell.Content)
					}
					if m.noColor {
						if cell.Style.Fg != nil {
							t.Fatalf("%s: visible color in monochrome: %v", id, cell.Style.Fg)
						}
					} else {
						expectThemeColor(t, id+" focus color", cell.Style.Fg, palette.focus)
					}
				}
				for _, noColor := range []bool{false, true} {
					m.noColor = noColor
					row := findTarget(t, m, overrides.RowID(0))
					count := findTarget(t, m, overrides.ListID)
					check("selected row", row)
					check("list count", count)
				}
				if category != "groups" {
					return
				}
				m, _ = clickTarget(t, m, overrides.MembersID)
				m, _ = update(m, paste("second"), special(tea.KeyTab))
				if got := m.profileDialogs.customization.Page.Focus; got != overrides.MemberRowsID {
					t.Fatalf("Tab should select a member after filtering, got %q", got)
				}
				for _, noColor := range []bool{false, true} {
					m.noColor = noColor
					check("member picker", findTarget(t, m, overrides.MemberPrefix+"second"))
				}
			})
		}
	}
}
