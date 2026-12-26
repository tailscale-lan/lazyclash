package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func TestOpenSelectTabFollowsClosedFieldOrder(t *testing.T) {
	pageFocus := func(m Model) string { return m.focus }
	for _, tab := range []tea.KeyPressMsg{special(tea.KeyTab), {Code: tea.KeyTab, Mod: tea.ModShift}} {
		check := func(t *testing.T, m Model, id string, focus func(Model) string) {
			t.Helper()
			m.layout()
			m, _ = clickTarget(t, m, id)
			if !m.menu.SelectOpen(id) || focus(m) != id {
				t.Fatalf("could not open %s, focus %q", id, focus(m))
			}
			initial := m.menu.SelectedItem().ID
			m, _ = update(m, special(tea.KeyEnd))
			if m.menu.SelectedItem().ID == initial {
				m, _ = update(m, special(tea.KeyHome))
			}
			if m.menu.SelectedItem().ID == initial {
				t.Fatalf("need an unconfirmed choice in %q", id)
			}
			// The same key on the collapsed control defines the owner's order.
			closed, _ := update(m, special(tea.KeyEscape))
			closed, _ = update(closed, tab)
			want := focus(closed)
			m, _ = update(m, tab)
			if want == "" || want == id || focus(m) != want || m.menu.IsOpen() || m.busy || m.quitting {
				t.Fatalf("%s at %s: focus=%q, want %q, menu=%t busy=%t", tab, id, focus(m), want, m.menu.IsOpen(), m.busy)
			}
			m, _ = clickTarget(t, m, id)
			if !m.menu.SelectOpen(id) || m.menu.SelectedItem().ID != initial {
				t.Fatalf("%s changed the value of %s", tab, id)
			}
		}
		t.Run(tab.String()+"/settings", func(t *testing.T) {
			m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
			directionCleanup(t, &m)
			m.page, m.focus, m.width, m.height = "settings", "settings.language", 120, 32
			check(t, m, "settings.language", pageFocus)
		})
		t.Run(tab.String()+"/route", func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 45)
			defer m.stopRuntime()
			m.navigate("overview")
			check(t, m, overview.RouteGroupID, pageFocus)
		})
		for _, id := range []string{"setup.version", "setup.method"} {
			t.Run(tab.String()+"/"+id, func(t *testing.T) {
				m := ready(&fakeBackend{})
				m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 28})
				check(t, m, id, pageFocus)
			})
		}
		t.Run(tab.String()+"/replacement", func(t *testing.T) {
			m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
			m.openManagementWizard(true)
			check(t, m, core.SourceID, func(m Model) string { return m.wizard.Focus })
		})
		t.Run(tab.String()+"/delete", func(t *testing.T) {
			m, _ := profileClickModel(t, true, true, true, false)
			m.snapshot.Profiles = append(m.snapshot.Profiles, "only-alternative")
			m.openProfileDelete("p-stable-profile-id")
			if m.profileDialogs.deleteFocus != deleteCancel {
				t.Fatal("deletion did not start on Cancel")
			}
			check(t, m, deleteChoice, func(m Model) string { return m.profileDialogs.deleteFocus })
		})
		for _, id := range []string{overrides.RuleTypeID, overrides.PolicyID, overrides.GroupTypeID} {
			t.Run(tab.String()+"/"+id, func(t *testing.T) {
				m, _ := customizationFixtureModel(t)
				m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
				page := "rules"
				if id == overrides.GroupTypeID {
					page = "groups"
				}
				m = openWorkspaceEditorFromCard(t, m, page)
				check(t, m, id, func(m Model) string { return m.profileDialogs.customization.Page.Focus })
			})
		}
	}
}
