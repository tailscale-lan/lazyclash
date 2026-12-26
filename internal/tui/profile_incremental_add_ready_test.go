package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestVisualAddActionsRequireFilledFieldsAndUseSecondaryEmphasis(t *testing.T) {
	for _, themeTest := range []struct{ name, ink, face, hover, neutral, cancel, primary string }{
		{prefs.ThemeDark, theme.ModalButtonAccentForeground, theme.ModalButtonAccentBackground, theme.ModalButtonAccentHoverBackground, theme.Foreground, theme.ModalButtonSecondaryBackground, theme.PrimaryButtonBackground},
		{prefs.ThemeLight, "#214973", "#d6e5f5", "#cbdff2", theme.MistBody, "#bac6cf", theme.MistBlue},
	} {
		for _, tc := range []struct{ page, field, lastField, invalid, valid, errorText string }{
			{"rules", overrides.RuleContentID, overrides.PolicyID, "bad,extra", "ready.example.invalid", "Enter a valid"},
			{"proxies", overrides.LinksID, overrides.LinksID, "unsupported://secret-marker@example.invalid:80", "socks5://192.0.2.1:1080#ready", "Unsupported node link"},
			{"groups", overrides.GroupNameID, overrides.MembersID, "choice", "ready", "unique name"},
		} {
			t.Run(themeTest.name+"/"+tc.page, func(t *testing.T) {
				m, backend := customizationFixtureModel(t)
				m.theme, m.colorProfile, m.noColor = themeTest.name, colorprofile.TrueColor, false
				m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
				m = openWorkspaceEditorFromCard(t, m, tc.page)

				disabled := func() {
					t.Helper()
					for _, id := range []string{overrides.PrependID, overrides.AppendID} {
						if hasAction(m.targets, id) || slices.Contains(m.incrementalFocusOrder(), id) {
							t.Fatalf("missing required values should make %s unavailable", id)
						}
						if cmd := m.customizationClick(id); cmd != nil {
							t.Fatalf("stale direct activation submitted %s", id)
						}
						m.profileDialogs.customization.Page.Focus = id
						var cmd tea.Cmd
						m, cmd = update(m, special(tea.KeyEnter))
						if cmd != nil || m.busy || m.profileDialogs.customization.Dirty {
							t.Fatalf("stale keyboard focus submitted %s", id)
						}
					}
				}
				disabled()
				m.focusIncremental(tc.lastField)
				m, _ = update(m, special(tea.KeyTab))
				if got := m.profileDialogs.customization.Page.Focus; got != overrides.FilterID {
					t.Fatalf("Tab should skip incomplete actions, got %q", got)
				}

				m, _ = clickTarget(t, m, tc.field)
				m, _ = update(m, paste("  "))
				disabled() // Whitespace cannot satisfy a required input.
				m, _ = clickTarget(t, m, tc.field)
				m, _ = update(m, tea.PasteMsg{Content: tc.invalid})
				if tc.page == "groups" {
					disabled() // A group name alone isn't enough.
					m, _ = clickTarget(t, m, overrides.MembersID)
					m, _ = update(m, paste("first"))
					m, _ = clickTarget(t, m, overrides.MemberPrefix+"first")
					m, _ = clickTarget(t, m, overrides.MemberDoneID)
				}
				if m.failure != "" || m.busy {
					t.Fatal("typing must not validate or stage a populated input")
				}
				for _, id := range []string{overrides.PrependID, overrides.AppendID} {
					hit := findTarget(t, m, id)
					cell := themeViewCells(m).CellAt(hit.X+2, hit.Y)
					expectThemeColor(t, "ready add accent", cell.Style.Fg, themeTest.ink)
					expectThemeColor(t, "ready add shallow fill", cell.Style.Bg, themeTest.face)
					m.hover = id
					m.layout()
					hover := themeViewCells(m).CellAt(hit.X+2, hit.Y)
					expectThemeColor(t, "hovered add shallow fill", hover.Style.Bg, themeTest.hover)
					m.hover = ""
					m.layout()
				}
				request := m.id
				m, _ = clickTarget(t, m, overrides.PrependID)
				if m.id != request || m.busy || !strings.Contains(m.failure, tc.errorText) || strings.Contains(m.failure, "secret-marker") {
					t.Fatalf("invalid populated input should still get a redacted submit error: %q", m.failure)
				}

				e := &m.profileDialogs.customization.Editor
				if input := e.Input(tc.field); input != nil {
					input.SetValue(tc.valid)
				} else {
					e.Area(overrides.LinksID).SetValue(tc.valid)
				}
				m.layout()
				m.clickCustomization(t, overrides.PrependID)
				c := &m.profileDialogs.customization
				if c.Page.Focus != overrides.ListID || c.Page.Selected != 0 || !c.Dirty || backend.saveCount != 0 {
					t.Fatal("a completed add should preview, select the new row, and not persist")
				}
				if tc.page == "proxies" && (c.Editor.Area(overrides.LinksID).Value() != "" || m.overrideView().AddReady()) {
					t.Fatal("a staged node batch should reset the link input and disable the actions")
				}
				footer := m.overrideView().Buttons()
				if footer[len(footer)-2].Options.Kind != widget.ButtonModalSecondary ||
					footer[len(footer)-1].Options.Kind != widget.ButtonPrimary ||
					!strings.Contains(ansi.Strip(m.View().Content), "Save") {
					t.Fatal("Cancel must remain neutral and Save must remain the only primary action")
				}
				canvas := themeViewCells(m)
				cancel, save := findTarget(t, m, overrides.BackID), findTarget(t, m, overrides.SaveID)
				cancelFace, saveFace := canvas.CellAt(cancel.X+3, cancel.Y), canvas.CellAt(save.X+3, save.Y)
				expectThemeColor(t, "Cancel ink stays neutral", cancelFace.Style.Fg, themeTest.neutral)
				expectThemeColor(t, "Cancel uses standard secondary fill", cancelFace.Style.Bg, themeTest.cancel)
				expectThemeColor(t, "Save uses primary fill", saveFace.Style.Bg, themeTest.primary)
			})
		}
	}
}

func TestIncrementalSecondaryFacesRemainReadableAcrossTerminalProfiles(t *testing.T) {
	for _, preference := range []string{prefs.ThemeDark, prefs.ThemeLight} {
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI, colorprofile.ASCII} {
			t.Run(preference+"/"+profile.String(), func(t *testing.T) {
				m, _ := customizationFixtureModel(t)
				m.theme, m.colorProfile, m.noColor = preference, profile, profile == colorprofile.ASCII
				m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
				m = openWorkspaceEditorFromCard(t, m, "rules")
				fillIncrementalAddLayoutFixture(&m, "rules")
				for _, id := range []string{overrides.PrependID, overrides.AppendID} {
					m.focusIncremental(id)
					m.hover = ""
					m.layout()
					initial := findTarget(t, m, id)
					for _, hovered := range []bool{false, true} {
						if hovered {
							m.hover = id
							m.layout()
						}
						if hit := findTarget(t, m, id); hit != initial {
							t.Fatalf("focus or hover moved %s: got %+v, want %+v", id, hit, initial)
						}
						row := strings.Split(m.View().Content, "\n")[initial.Y]
						button := ansi.Cut(row, initial.X, initial.X+initial.W)
						if !strings.Contains(ansi.Strip(button), widget.IconFocus) {
							t.Fatalf("%s lost its focus marker: %q", id, button)
						}
						if profile == colorprofile.ASCII {
							if !strings.Contains(button, "[") || !strings.HasSuffix(button, "]") || strings.Contains(button, "\x1b") {
								t.Fatalf("%s is not a recognizable monochrome button: %q", id, button)
							}
							continue
						}
						style := themeViewCells(m).CellAt(initial.X+3, initial.Y).Style
						if style.Fg == nil || style.Bg == nil {
							t.Fatalf("%s lost ink or fill", id)
						}
						if ratio := terminalContrast(style.Fg, style.Bg); ratio < 4.5 {
							t.Errorf("%s hover=%t: %.2f:1 contrast, want at least 4.5:1", id, hovered, ratio)
						}
					}
				}
			})
		}
	}
}
