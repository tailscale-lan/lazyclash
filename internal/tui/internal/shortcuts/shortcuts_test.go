package shortcuts

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

func TestSceneLetters(t *testing.T) {
	for label, cmd := range map[string]Command{
		"L": InstallLanguage, "S": ToggleSky,
		"Z": PetCat, "Q": CloseAbout,
	} {
		if cmd.Help().Key != label {
			t.Fatalf("expected keycap %s, got %q", label, cmd.Help().Key)
		}
		lower := rune(strings.ToLower(label)[0])
		for _, msg := range []tea.KeyPressMsg{{Code: lower}, {Code: rune(label[0])}, {Code: lower, Mod: tea.ModShift}} {
			if !cmd.Matches(msg) {
				t.Errorf("%s does not match %q", label, msg.String())
			}
		}
		for _, mod := range []tea.KeyMod{tea.ModCtrl, tea.ModAlt, tea.ModCtrl | tea.ModShift} {
			if cmd.Matches(tea.KeyPressMsg{Code: lower, Mod: mod}) {
				t.Errorf("%s captured modifier %v", label, mod)
			}
		}
	}
}

func TestHintsRetainCommandKeysAndOwnTheirDescription(t *testing.T) {
	var first, second Hints
	first.Add(PauseConnections, "Pause")
	second.Add(PauseConnections, "Resume")
	if first.String() != "p Pause" || second.String() != "p Resume" || PauseConnections.Help().Desc != "" {
		t.Fatal("state-dependent descriptions mutated the shared command")
	}
	first.Group("Enter Details · / Search · Tab Controls · Esc Navigation")
	for i, code := range []rune{'p', tea.KeySpace, '/', tea.KeyTab, tea.KeyEscape} {
		if !key.Matches(tea.KeyPressMsg{Code: code}, first[i]) {
			t.Fatalf("hint %q lost its key", first[i].Help().Key)
		}
	}
	const compact = "Enter/空格 应用 · / 搜索 · Esc/q 返回"
	hints := Legend(compact)
	if hints.String() != compact || !key.Matches(tea.KeyPressMsg{Code: tea.KeySpace}, hints[0]) ||
		!key.Matches(tea.KeyPressMsg{Code: tea.KeyEscape}, hints[2]) {
		t.Fatalf("compact hints lost their label or primary binding: %v", hints)
	}
	for _, msg := range []tea.KeyPressMsg{{Code: 'T'}, {Code: 't', Mod: tea.ModShift}} {
		if !TestGroup.Matches(msg) || TestNode.Matches(msg) {
			t.Fatalf("%q did not keep group and node actions separate", msg.String())
		}
	}
}
