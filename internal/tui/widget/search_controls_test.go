package widget

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestSearchMatchingOptionsUseTextEmphasisAndWholeWordIcon(t *testing.T) {
	for _, selected := range []bool{false, true} {
		for _, hovered := range []bool{false, true} {
			for _, label := range []string{"Aa", "ab", ".*"} {
				o := ButtonOptions{Selected: selected, Hovered: hovered}
				value := renderSearchToggle(label, o)
				color := theme.Muted
				if selected || hovered {
					color = theme.Accent
				}
				if selected && hovered {
					color = theme.ButtonAccentHoverForeground
				}
				face := lipgloss.NewStyle().Bold(selected).Underline(label == "ab").Render(label)
				surface := theme.Background
				want := theme.Render(" ", theme.Focus, surface, false) + theme.Render(face, color, surface, false)
				if value != want {
					t.Fatalf("selected=%t hovered=%t label=%s: got %q want %q", selected, hovered, label, value, want)
				}
			}
		}
	}
}

func TestMatchOptionsOnlyToggleTheRenderedAction(t *testing.T) {
	const prefix = "editor.search"
	var options MatchOptions
	buttons := options.Buttons(ControlState{}, prefix)
	want := []MatchOptions{{CaseSensitive: true}, {WholeWord: true}, {Regex: true}}
	if len(buttons.Targets) != len(want) {
		t.Fatalf("expected three matching controls, got %d", len(buttons.Targets))
	}
	for i, target := range buttons.Targets {
		if !options.Toggle(prefix, target.ID) || options != want[i] {
			t.Fatalf("%q toggled the wrong mode: %+v", target.ID, options)
		}
		for _, other := range []string{"logs.case", prefix + ".clear", target.ID + ".suffix"} {
			if options.Toggle(prefix, other) || options != want[i] {
				t.Fatalf("unrelated target %q changed search modes", other)
			}
		}
		if !options.Toggle(prefix, target.ID) || options != (MatchOptions{}) {
			t.Fatalf("second toggle of %q did not restore defaults", target.ID)
		}
	}
}

func TestInputExitPreservesEditingKeysAndTabDirection(t *testing.T) {
	for _, test := range []struct {
		key  tea.KeyPressMsg
		step int
		done bool
	}{
		{tea.KeyPressMsg{Code: tea.KeyTab}, 1, true},
		{tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}, -1, true},
		{tea.KeyPressMsg{Code: tea.KeyEnter}, 0, true},
		{tea.KeyPressMsg{Code: tea.KeyEscape}, 0, true},
		{tea.KeyPressMsg{Code: 'j', Text: "j"}, 0, false},
		{tea.KeyPressMsg{Code: tea.KeyLeft}, 0, false},
	} {
		if step, done := InputExit(test.key); step != test.step || done != test.done {
			t.Fatalf("%q gave step %d, done %v", test.key.String(), step, done)
		}
	}
}
