package mihomo

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestConfigEditsRoundTripsOnlyTheFlatSchema(t *testing.T) {
	const text = "DOMAIN,example.invalid,DIRECT"
	const spaced = "DOMAIN, example.invalid,DIRECT  "

	edits := ConfigEdits{
		Rules: RuleEdits{
			Prepend: []string{"DOMAIN,front.example.invalid,DIRECT"}, Append: []string{"MATCH,DIRECT"},
			Remove: []string{text, spaced},
		},
		Proxies: []OutboundEdit{{Name: "test-node", Action: OutboundAdd, Fields: map[string]any{"type": "direct"}}},
		Groups:  []OutboundEdit{{Name: "test-group", Action: OutboundAdd, Fields: map[string]any{"type": "select", "proxies": []any{"test-node"}}}},
	}
	raw, err := EncodeConfigEdits(edits)
	if err != nil || bytes.Contains(raw, []byte("rules:")) {
		t.Fatalf("must use only the flat schema: %v %q", err, raw)
	}
	var fields map[string]yaml.Node
	if err := yaml.Unmarshal(raw, &fields); err != nil || len(fields) != 5 {
		t.Fatalf("missing flat operations: %v %q", err, raw)
	}
	remove := fields["remove"]
	if remove.Kind != yaml.SequenceNode || len(remove.Content) != 2 {
		t.Fatalf("remove should be a single list of rule texts: %q", raw)
	}
	for _, item := range remove.Content {
		if item.Kind != yaml.ScalarNode || item.ShortTag() != "!!str" {
			t.Fatalf("remove entry is not plain text: %q", raw)
		}
	}
	decoded, err := DecodeConfigEdits(raw)
	want := edits
	want.Rules.Remove = []string{spaced, text}
	if err != nil || !reflect.DeepEqual(decoded, want) || edits.Rules.Remove[0] != text {
		t.Fatalf("did not round-trip all operations without mutating the caller: %+v %v", decoded, err)
	}
	again, err := EncodeConfigEdits(decoded)
	if err != nil || !bytes.Equal(again, raw) {
		t.Fatalf("round trip changed the canonical YAML: %v %q", err, again)
	}
}

func TestConfigEditsRejectsFormerSchemasAndInvalidRemovals(t *testing.T) {
	const private = "DOMAIN,private-value.invalid,DIRECT"
	target := fmt.Sprintf("{text: %q, occurrence: 1}", private)
	for _, tc := range []struct{ name, yaml string }{
		{"old wrapper", fmt.Sprintf("rules: {prepend: [%q]}", private)},
		{"mixed wrapper", fmt.Sprintf("prepend: [%q]\nrules: {append: [%q]}", private, private)},
		{"old occurrence removal", "remove: [" + target + "]"},
		{"old inline removal", "changes: [{target: " + target + ", remove: true}]"},
		{"removed changes", "changes: [{target: " + target + "}]"},
		{"removed outbound update", "proxies: [{name: private-value, action: update, fields: {type: direct}}]"},
		{"removed group list patch", "groups: [{name: private-value, action: add, fields: {type: select}, members: {add: [DIRECT]}}]"},
		{"removed dormant patch", "groups: [{name: private-value, action: remove, fields: {proxies: [DIRECT]}}]"},
		{"duplicate field", fmt.Sprintf("remove: [%q]\nremove: []", private)},
		{"duplicate text", fmt.Sprintf("remove: [%q, %q]", private, private)},
		{"empty text", "remove: ['   ']"},
		{"numeric item", "remove: [123]"},
		{"boolean item", "remove: [false]"},
		{"null item", "remove: [null]"},
		{"null field", "remove: null"},
		{"scalar field", fmt.Sprintf("remove: %q", private)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := DecodeConfigEdits([]byte(tc.yaml)); err == nil || strings.Contains(err.Error(), "private-value") {
				t.Fatalf("expected a redacted decoding error, got %v", err)
			}
		})
	}
}
