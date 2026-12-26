package overrides

import (
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo"
)

func TestParseOutboundInput(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		want        int
	}{
		{"single", "{name: A, type: socks5}", 1},
		{"batch", "- {name: A, type: socks5}\n- {name: B, type: http}", 2},
		{"wrapped", "proxies: [{name: A, type: socks5}]", 1},
		{"duplicate key", "{name: A, name: B}", 0},
		{"multiple documents", "{name: A}\n---\n{name: B}", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := mihomo.ParseOutboundInput(tc.value, "proxies")
			if tc.want == 0 && err == nil || tc.want != len(rows) {
				t.Fatalf("invalid YAML parse result: count=%d err=%v", len(rows), err)
			}
		})
	}
}

func TestOverrideRuleCandidatesPreserveParent(t *testing.T) {
	var session Session
	session.Draft.Edits.Rules = mihomo.RuleEdits{Prepend: []string{"first", "next"}, Append: []string{"last"}, Remove: []string{"base"}}
	row := mihomo.RuleRow{Source: mihomo.EditSourceCustom, Position: mihomo.RulePrepend, Index: 0}
	moved, ok := session.editRules("relocate", row, nil)
	if !ok || !slices.Equal(moved.Rules.Prepend, []string{"next"}) || !slices.Equal(moved.Rules.Append, []string{"last", "first"}) {
		t.Fatal("relocating a custom rule did not preserve placement order")
	}
	base := mihomo.RuleRow{Text: "base"}
	if _, ok := session.editRules("remove", base, nil); ok {
		t.Fatal("a repeated removal produced another candidate")
	}
	restored, ok := session.editRules("restore", base, nil)
	if !ok || len(restored.Rules.Remove) != 0 || session.Draft.Edits.Rules.Remove[0] != "base" ||
		!slices.Equal(session.Draft.Edits.Rules.Prepend, []string{"first", "next"}) {
		t.Fatal("constructing an edit changed the accepted session")
	}
}

func TestOverrideOutboundsValidateWholeBatchAndKeepSelection(t *testing.T) {
	var session Session
	session.Draft.View.GroupEditorRows = []mihomo.OutboundRow{{Name: "existing"}}
	session.Draft.Edits.Groups = []mihomo.OutboundEdit{{Name: "added", Action: mihomo.OutboundAdd}}
	first := map[string]any{"name": "new", "type": "select"}
	for _, invalid := range []map[string]any{
		first, {"name": "existing", "type": "select"}, {"name": "added", "type": "select"}, {"name": "missing type"},
	} {
		draft, name, err := session.addOutbounds("groups", []map[string]any{first, invalid}, true)
		if err == nil || name != "" || len(draft.Groups) != 1 || draft.Groups[0].Name != "added" {
			t.Fatal("an invalid batch produced a partial import")
		}
	}
	draft, name, err := session.addOutbounds("groups", []map[string]any{first}, true)
	if err != nil || name != "new" || len(draft.Groups) != 2 || draft.Groups[0].Name != name || !draft.Groups[0].Prepend {
		t.Fatal("a valid prepend lost the new selection")
	}
	removed, ok := session.changeOutbound("groups", "remove", "added")
	if !ok || len(removed.Groups) != 0 || session.Draft.Edits.Groups[0].Name != "added" {
		t.Fatal("a pending removal changed the accepted list")
	}
}
