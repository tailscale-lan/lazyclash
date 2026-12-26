package tui

import (
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func TestIncrementalOffscreenActionsRequireVisibleFreshPress(t *testing.T) {
	for _, tc := range []struct {
		name, category, focus string
		key                   rune
	}{
		{"remove", "rules", overrides.RuleActions.ID("remove", 0), tea.KeyEnter},
		{"append", "rules", overrides.AppendID, tea.KeySpace},
		{"member", "groups", overrides.MemberRowsID, tea.KeySpace},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b := customizationFixtureModel(t)
			height := 11
			if tc.name == "remove" {
				height = 13
			}
			m, _ = update(m, tea.WindowSizeMsg{Width: 32, Height: height})
			m.loadIncremental(t, b.snapshot.Applied, tc.category)
			switch tc.focus {
			case overrides.AppendID:
				m.focusIncremental(overrides.RuleContentID)
				m, _ = update(m, paste("example.invalid"))
			case overrides.MemberRowsID:
				m.focusIncremental(overrides.MembersID)
				m.layout()
				m, _ = update(m, special(tea.KeyEnter))
			}
			c := &m.profileDialogs.customization
			for range 24 {
				if c.Page.Focus == tc.focus {
					break
				}
				m, _ = update(m, special(tea.KeyTab))
			}
			target := c.FocusTarget()
			if c.Page.Focus != tc.focus || !m.targetVisible(target) {
				t.Fatalf("could not navigate to %q", tc.focus)
			}
			if tc.focus == overrides.MemberRowsID {
				// Page keys change the selected member. Scroll the enclosing
				// editor to the bottom instead.
				c.Editor.ScrollBy(m.height * 10)
				m.layout()
			} else if tc.focus == overrides.AppendID {
				m, _ = update(m, special(tea.KeyPgDown), special(tea.KeyPgDown))
			} else {
				m, _ = update(m, special(tea.KeyPgUp))
			}
			if m.targetVisible(target) {
				t.Fatal("the control did not scroll out of view")
			}
			m, _ = update(m, special(tc.key))
			m, _ = update(m, tea.KeyPressMsg{Code: tc.key, IsRepeat: true})
			if !m.targetVisible(target) || m.busy || c.Dirty || len(c.Editor.Members) != 0 {
				t.Fatal("revealing a control or holding the key activated it")
			}
			m, cmd := update(m, special(tc.key))
			if tc.focus == overrides.MemberRowsID {
				if !slices.Equal(c.Editor.Members, []string{c.Candidates()[0]}) {
					t.Fatal("the next press did not toggle the visible member")
				}
				return
			}
			m.finishCustomization(t, cmd)
			if !c.Dirty || b.saveCount != 0 {
				t.Fatal("a fresh press should update only the preview")
			}
		})
	}
}
