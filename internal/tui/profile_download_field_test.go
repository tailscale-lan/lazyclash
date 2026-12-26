package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestProfileProxyUpdatesSwitchSavesDraftOnly(t *testing.T) {
	for _, tc := range []struct{ width, height int }{{118, 32}, {80, 24}, {40, 16}} {
		t.Run(fmt.Sprintf("%dx%d", tc.width, tc.height), func(t *testing.T) {
			original := app.ProfileSettings{ID: "remote", Name: "Fixture", Address: "https://example.invalid/feed"}
			var saved []app.ProfileSettings
			b := &fakeBackend{
				snapshot:           app.Snapshot{Installed: true, Profiles: []string{original.ID}, ProfileDetails: []app.ProfileInfo{{ID: original.ID, Name: original.Name}}},
				getProfileSettings: func(context.Context, string) (app.ProfileSettings, error) { return original, nil },
				saveProfileSettings: func(_ context.Context, value app.ProfileSettings) error {
					saved = append(saved, value)
					original = value
					return nil
				},
			}
			m := profileInteractionsModel(b, tc.width, tc.height)
			m.locale = i18n.New(i18n.Chinese)
			openFocused := func(m Model) Model {
				m = openSettingsForTest(t, m, original.ID)
				m.profileCreateSetField(profileCreateUserAgent)
				m, _ = update(m, special(tea.KeyTab))
				if m.focus != profileProxyUpdatesID {
					t.Fatalf("Tab did not reach the switch: %s", m.focus)
				}
				hit := findTarget(t, m, profileProxyUpdatesID)
				if !strings.Contains(ansi.Strip(m.screen), "使用代理更新") || hit.Tooltip != (layout.Tooltip{}) || m.tooltip.open == profileProxyUpdatesID {
					t.Fatal("switch label is missing or keyboard focus displays a tooltip")
				}
				m, _ = update(m, tea.MouseMotionMsg{X: hit.X, Y: hit.Y})
				if m.tooltip.open == profileProxyUpdatesID || m.tooltip.pointer.Tooltip.Owner == profileProxyUpdatesID {
					t.Fatal("hovering the switch displays or schedules a tooltip")
				}
				return m
			}

			m = openFocused(m)
			m, _ = update(m, special(tea.KeyEnter))
			if !m.profileSettingsDirty() || !m.profileProxyUpdateSwitch().On || m.menu.IsOpen() || len(saved) != 0 {
				t.Fatal("Enter did not toggle only the draft")
			}
			m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
			if !m.profileProxyUpdateSwitch().On {
				t.Fatal("holding Enter toggled twice")
			}
			m, _ = update(m, special(tea.KeyEsc))
			if m.form != "" || len(saved) != 0 {
				t.Fatal("Esc did not cancel the draft")
			}

			m = openFocused(m)
			if m.profileProxyUpdateSwitch().On {
				t.Fatal("canceled draft persisted")
			}
			m, _ = update(m, tea.KeyPressMsg{Code: tea.KeySpace})
			if !m.profileProxyUpdateSwitch().On {
				t.Fatal("Space did not toggle")
			}
			m, _ = clickTarget(t, m, profileProxyUpdatesID)
			m, _ = update(m, tea.MouseMotionMsg{X: 0, Y: 0})
			hit := findTarget(t, m, profileProxyUpdatesID)
			if m.focus != hit.ID || themeViewCells(m).CellAt(hit.X+hit.W-6, hit.Y).Content == widget.IconFocus {
				t.Fatal("click should retain the switch position without a keyboard marker")
			}
			if m.profileProxyUpdateSwitch().On || m.profileSettingsDirty() {
				t.Fatal("clicking the row did not return the draft to OFF")
			}
			m, _ = clickTarget(t, m, profileProxyUpdatesID)
			m, cmd := clickTarget(t, m, "profile-create.save")
			m = finishProfileJob(t, m, cmd)
			if m.form != "" || len(saved) != 1 || !saved[0].ProxyUpdates {
				t.Fatal("Save did not submit the selected state")
			}
			m = openFocused(m)
			if !m.profileProxyUpdateSwitch().On || m.profileSettingsDirty() {
				t.Fatal("reopening did not restore the saved switch")
			}
			m.profileDialogs.fields.source.SetValue("/tmp/synthetic-subscription.yaml")
			m.layout()
			if m.profileProxyUpdateSwitch().On || hasAction(m.targets, profileProxyUpdatesID) || strings.Contains(ansi.Strip(m.screen), "使用代理更新") {
				t.Fatal("the switch is visible for a local subscription")
			}
		})
	}
}
