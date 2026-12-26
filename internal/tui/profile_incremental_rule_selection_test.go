package tui

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func TestIncrementalRuleBodyOnlySelects(t *testing.T) {
	const first = "DOMAIN,first.example.invalid,DIRECT"
	const second = "DOMAIN,second.example.invalid,REJECT"
	for _, tc := range []struct {
		name  string
		width int
	}{{"wide", 128}, {"stacked", 80}} {
		t.Run(tc.name, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			backend.saved.Edits.Rules.Prepend = []string{first, second}
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: 36})
			m.loadIncremental(t, backend.snapshot.Applied, "rules")
			m.focusIncremental(overrides.ListID)
			m.layout()
			c := &m.profileDialogs.customization
			original := c.Draft.Edits.Rules
			history := c.Depth()
			row := findTarget(t, m, overrides.RowID(1))
			m, _ = update(m, tea.MouseClickMsg{X: row.X + 2, Y: row.Y + 1, Button: tea.MouseLeft})
			assertSelectedOnly := func() {
				t.Helper()
				c := &m.profileDialogs.customization
				if c.Page.Name != "rules" || c.Page.Focus != overrides.ListID || c.Page.Selected != 1 ||
					m.form != customizationForm || m.menu.IsOpen() || m.busy || c.Depth() != history {
					t.Fatalf("plain rule interaction must only select the row; got %+v", c.Page)
				}
				if !reflect.DeepEqual(c.Draft.Edits.Rules, original) || c.Dirty || backend.saveCount != 0 {
					t.Fatal("plain rule interaction changed the draft")
				}
			}
			assertSelectedOnly()
			if help := m.customizationHelp(); strings.Contains(help, "Enter") || !strings.Contains(help, "Tab") {
				t.Fatalf("rule list advertises the wrong activation control: %q", help)
			}
			m, _ = update(m, special(tea.KeyEnter))
			assertSelectedOnly()
			m, _ = update(m, special(tea.KeySpace))
			assertSelectedOnly()

			m, _ = update(m, special(tea.KeyTab))
			if got := m.profileDialogs.customization.Page.Focus; got != overrides.RuleActions.ID("relocate", 1) {
				t.Fatalf("Tab should focus the currently selected rule's arrow, got %q", got)
			}
			m, _ = update(m, special(tea.KeyTab))
			if got := m.profileDialogs.customization.Page.Focus; got != overrides.RuleActions.ID("remove", 1) {
				t.Fatalf("second Tab should focus the same rule's delete icon, got %q", got)
			}
			m, cmd := update(m, special(tea.KeySpace))
			m.finishCustomization(t, cmd)
			c = &m.profileDialogs.customization
			if !slices.Equal(c.Draft.Edits.Rules.Prepend, []string{first}) || !slices.Equal(backend.saved.Edits.Rules.Prepend, []string{first, second}) ||
				c.Page.Name != "rules" || backend.saveCount != 0 {
				t.Fatal("keyboard activation of the delete icon must change only the draft and stay in the list")
			}
		})
	}
}
