package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func TestIncrementalMemberFieldKeepsChevronAndSharesTheTypeFieldEdge(t *testing.T) {
	m, _ := customizationFixtureModel(t)
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m = openWorkspaceEditorFromCard(t, m, "groups")
	// A value wider than the field must truncate before the chevron cell.
	selection := []string{strings.Repeat("很长的节点名", 20)}
	m.profileDialogs.customization.Editor.Members = slices.Clone(selection)
	m.layout()
	check := func(arrow string) {
		t.Helper()
		members, groupType := findTarget(t, m, overrides.MembersID), findTarget(t, m, overrides.GroupTypeID)
		right := members.X + members.W
		if right != groupType.X+groupType.W {
			t.Fatalf("member and type fields end in different columns: %+v vs %+v", members, groupType)
		}
		row := strings.Split(m.View().Content, "\n")[members.Y]
		if cell := ansi.Strip(ansi.Cut(row, right-2, right-1)); cell != arrow {
			t.Fatalf("expected %s in the member field chevron slot, got %q", arrow, cell)
		}
		if !slices.Equal(m.profileDialogs.customization.Editor.Members, selection) {
			t.Fatal("opening or closing the picker edited its selections")
		}
	}
	check("▾")
	m, _ = clickTarget(t, m, overrides.MembersID)
	check("▴")
	m, _ = clickTarget(t, m, overrides.MemberDoneID)
	check("▾")
}

func TestIncrementalMemberHoverPreservesKeyboardSelectionAndChecks(t *testing.T) {
	m, _ := customizationFixtureModel(t)
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m = openWorkspaceEditorFromCard(t, m, "groups")
	m.profileDialogs.customization.Draft.View.GroupMemberNames = []string{"first", "second", "third"}
	m, _ = clickTarget(t, m, overrides.MembersID)
	m, _ = update(m, special(tea.KeyTab), special(tea.KeyUp))
	second := findTarget(t, m, overrides.MemberPrefix+"second")
	before := strings.Split(m.screen, "\n")[second.Y]
	m, _ = update(m, tea.MouseMotionMsg{X: second.X, Y: second.Y})
	after := strings.Split(m.screen, "\n")[second.Y]
	if before == after || ansi.Strip(before) != ansi.Strip(after) || m.profileDialogs.customization.FocusTarget() != overrides.MemberPrefix+"first" {
		t.Fatal("hover should style the pointed member while the first remains focused")
	}
	assertOptionHover(t, m, second)
	m, _ = update(m, special(tea.KeySpace))
	if !slices.Equal(m.profileDialogs.customization.Editor.Members, []string{"first"}) || m.hover != "" {
		t.Fatal("Space did not select just the keyboard candidate")
	}
	m, _ = click(m, second)
	m, _ = update(m, tea.MouseMotionMsg{})
	if text := ansi.Strip(m.screen); !strings.Contains(text, "[x] second") || strings.Contains(text, "› [x] second") {
		t.Fatal("the clicked member should show its check without a keyboard marker")
	}
	m, _ = update(m, special(tea.KeyEnd))
	if !strings.Contains(ansi.Strip(m.screen), "› [ ] third") {
		t.Fatal("End did not restore keyboard focus to the last member")
	}
	m, _ = update(m, special(tea.KeyDown))
	if m.profileDialogs.customization.FocusTarget() != overrides.MemberPrefix+"third" ||
		!slices.Equal(m.profileDialogs.customization.Editor.Members, []string{"first", "second"}) {
		t.Fatal("click lost prior checks or navigation wrapped past the last member")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if c := m.profileDialogs.customization; c.Editor.Picking || c.Page.Focus != overrides.MembersID ||
		!slices.Equal(c.Editor.Members, []string{"first", "second"}) {
		t.Fatal("closing the inline picker should retain both checked members in the draft")
	}
}
