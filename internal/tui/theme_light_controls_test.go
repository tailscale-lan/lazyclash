package tui

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestLightThemeSeparatesRaisedControlsFromCards(t *testing.T) {
	// The installer fields use raised on panel. Menus and dialogs use the
	// same raised surface and may themselves contain secondary actions.
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI} {
		t.Run(profile.String(), func(t *testing.T) {
			m := Model{theme: prefs.ThemeLight, colorProfile: profile, width: 4, height: 1}
			for _, surface := range []string{theme.Panel, theme.Raised, theme.ButtonSecondaryBackground, theme.ButtonSecondaryHoverBackground} {
				m.screen += theme.Render(" ", theme.Foreground, surface, false)
			}
			cells := themeViewCells(m)
			card, field := cells.CellAt(0, 0).Style.Bg, cells.CellAt(1, 0).Style.Bg
			button, hover := cells.CellAt(2, 0).Style.Bg, cells.CellAt(3, 0).Style.Bg
			if field == card || button == field {
				t.Fatalf("indistinguishable surfaces: card %v, field/dialog %v, button %v", card, field, button)
			}
			if profile != colorprofile.ANSI && (button == card || button == hover) {
				t.Fatalf("secondary button %v blends into its card %v or hover state %v", button, card, hover)
			}
		})
	}
}

func TestLightThemeDangerHoverKeepsCancelFocused(t *testing.T) {
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI, colorprofile.ASCII} {
		t.Run(profile.String(), func(t *testing.T) {
			m := connectionsModel(t, &fakeBackend{closeAllConnections: func(context.Context) error {
				t.Fatal("hover or default Enter submitted the destructive action")
				return nil
			}})
			m.theme, m.colorProfile, m.noColor = prefs.ThemeLight, profile, profile == colorprofile.ASCII
			m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
			m, _ = clickTarget(t, m, "conn.close-all")
			button := findTarget(t, m, "conn.confirm")
			idle := themeViewCells(m)
			m, _ = update(m, tea.MouseMotionMsg{X: button.X + 2, Y: button.Y})
			hover := themeViewCells(m)
			if m.hover != button.ID || m.focus != "conn.cancel" || button != findTarget(t, m, button.ID) {
				t.Fatal("hover changed the focus or geometry of the confirmation")
			}
			label := hover.CellAt(button.X+2, button.Y)
			if profile >= colorprofile.ANSI256 {
				if label.Style.Bg == idle.CellAt(button.X+2, button.Y).Style.Bg || terminalContrast(label.Style.Fg, label.Style.Bg) < 4.5 {
					t.Fatalf("danger hover is indistinct or unreadable: %+v", label.Style)
				}
			} else if hover.CellAt(button.X+1, button.Y).Content != ">" || hover.CellAt(button.X+button.W-1, button.Y).Content != "<" {
				t.Fatal("limited-color hover lost its visible boundaries")
			}
			m, _ = update(m, special(tea.KeyEnter))
			if m.connections.Confirming || m.busy {
				t.Fatal("default Enter did not dismiss the confirmation")
			}
		})
	}
}
