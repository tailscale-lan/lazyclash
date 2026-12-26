package mihomo

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bytes"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestOutboundEditorYAMLUsesFlatOperationsAndPreservesNativeDefinitions(t *testing.T) {
	edits := []OutboundEdit{
		{Name: "existing", Action: OutboundRemove},
		{Name: "back", Action: OutboundAdd, Fields: map[string]any{"type": "fallback", "proxies": []any{"DIRECT"}}},
		{Name: "front", Action: OutboundAdd, Prepend: true, Fields: map[string]any{"type": "select", "proxies": []any{"DIRECT", "first"}, "use": []any{"provider"}}},
		{Name: "absent", Action: OutboundRemove},
	}
	raw, err := EncodeOutboundEditorYAML(edits)
	testutil.NoError(t, err)
	for _, key := range []string{"prepend:", "append:", "remove:"} {
		if !slices.ContainsFunc(strings.Split(string(raw), "\n"), func(line string) bool { return strings.HasPrefix(line, key) }) {
			t.Fatalf("missing flat operation %q from %s", key, raw)
		}
	}
	if strings.Contains(string(raw), "action:") || strings.Contains(string(raw), "changes:") || strings.Contains(string(raw), "prepend: true") ||
		!strings.Contains(string(raw), "- name: front") || !strings.Contains(string(raw), "type: fallback") {
		t.Fatalf("unexpected wrapped edit or missing native addition: %s", raw)
	}
	if _, mutated := edits[2].Fields["name"]; mutated {
		t.Fatal("serialization changed the original fields")
	}

	got, err := DecodeOutboundEditorYAML(raw)
	testutil.NoError(t, err)
	byName := make(map[string]OutboundEdit, len(got))
	for _, edit := range got {
		byName[edit.Name] = edit
	}
	if len(got) != len(edits) || got[0].Name != "front" || got[1].Name != "back" {
		t.Fatalf("added rows lost their order or placement: %+v", got)
	}
	for _, want := range edits {
		edit := byName[want.Name]
		if edit.Action == OutboundAdd {
			delete(edit.Fields, "name") // The native YAML definition always includes name.
		}
		if !reflect.DeepEqual(edit, want) {
			t.Fatalf("outbound %s did not round trip: got %+v, want %+v", want.Name, edit, want)
		}
	}
	reencoded, err := EncodeOutboundEditorYAML(got)
	if err != nil || !bytes.Equal(raw, reencoded) {
		t.Fatalf("the editor YAML is not canonical: %v\n%s", err, reencoded)
	}
}

func TestOutboundEditorYAMLRejectsUnscopedOrInconsistentOperations(t *testing.T) {
	for _, tc := range []struct{ name, raw string }{
		{"aggregate nodes", "proxies: [{name: private-value, action: add, fields: {type: direct}}]"},
		{"aggregate groups", "groups: [{name: private-value, action: remove}]"},
		{"old on add input", "append: [{name: private-value, action: add, fields: {type: direct}}]"},
		{"duplicate addition", "prepend: [{name: private-value, type: direct}]\nappend: [{name: private-value, type: direct}]"},
		{"add and remove", "append: [{name: private-value, type: direct}]\nremove: [private-value]"},
		{"removed changes on an addition", "append: [{name: private-value, type: direct}]\nchanges: [{name: private-value, fields: {type: socks5}}]"},
		{"duplicate removal", "remove: [private-value, private-value]"},
		{"removed changes", "changes: [{name: private-value}]"},
		{"null addition", "append: [{name: private-value, type: direct}, null]"},
		{"null removal", "remove: [private-value, null]"},
		{"numeric removal", "remove: [private-value, 12]"},
		{"null list", "append: null"},
		{"multiple documents", "remove: [private-value]\n---\nappend: []"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := DecodeOutboundEditorYAML([]byte(tc.raw)); err == nil || strings.Contains(err.Error(), "private-value") {
				t.Fatalf("expected a redacted error, got %v", err)
			}
		})
	}
}

func TestOutboundEditorYAMLOrdersDisplayFieldsWithoutChangingTypedData(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fields map[string]any
		keys   []string
		nested string
	}{
		{
			name: "node",
			fields: map[string]any{
				"type": "vless", "server": "node.example.invalid", "port": 443,
				"uuid": "00000000-0000-4000-8000-000000000001",
				"tls":  false, "skip-cert-verify": false, "servername": "peer.example.invalid", "network": "ws",
				"ws-opts": map[string]any{"type": "literal type", "server": 42, "port": nil},
				"x10":     uint64(1<<64 - 1), "x2": "false", "zz-extra": []any{false, 3.5, nil, "123"},
			},
			keys:   []string{"name", "type", "server", "port", "uuid", "tls", "servername", "skip-cert-verify", "network", "ws-opts", "x10", "x2", "zz-extra"},
			nested: "ws-opts",
		},
		{
			name: "group",
			fields: map[string]any{
				"type": "select", "proxies": []any{"third", "first", "second"}, "use": []any{"provider-b", "provider-a"},
				"filter": "true", "hidden": false, "zz-extra": []any{"gamma", "alpha"},
			},
			keys: []string{"name", "type", "proxies", "use", "filter", "hidden", "zz-extra"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edit := OutboundEdit{Name: "on: false", Action: OutboundAdd, Fields: tc.fields}
			edits := ConfigEdits{Proxies: []OutboundEdit{edit}}
			if tc.name == "group" {
				edits.Proxies, edits.Groups = nil, []OutboundEdit{edit}
			}
			before, err := EncodeConfigEdits(edits)
			testutil.NoError(t, err)
			display, err := EncodeOutboundEditorYAML([]OutboundEdit{edit})
			testutil.NoError(t, err)
			var doc yaml.Node
			testutil.NoError(t, yaml.Unmarshal(display, &doc))
			root := doc.Content[0]
			if !slices.Equal(outboundEditorTestKeys(root), []string{"prepend", "append", "remove"}) {
				t.Fatalf("editor lost an operation or changed its order: %s", display)
			}
			def := root.Content[3].Content[0]
			if keys := outboundEditorTestKeys(def); !slices.Equal(keys, tc.keys) {
				t.Fatalf("display order = %v, want %v", keys, tc.keys)
			}
			if tc.nested != "" {
				i := slices.Index(tc.keys, tc.nested)
				if got := outboundEditorTestKeys(def.Content[2*i+1]); !slices.Equal(got, []string{"port", "server", "type"}) {
					t.Fatalf("nested map did not keep native encoder order: %v", got)
				}
			}

			decoded, err := DecodeOutboundEditorYAML(display)
			if err != nil || len(decoded) != 1 || decoded[0].Name != edit.Name || decoded[0].Fields["name"] != edit.Name {
				t.Fatalf("name and edit did not survive ordered YAML: %v", err)
			}
			again, err := EncodeOutboundEditorYAML(decoded)
			if err != nil || !bytes.Equal(display, again) {
				t.Fatalf("re-encoding the display is not deterministic: %v", err)
			}
			delete(decoded[0].Fields, "name")
			if !reflect.DeepEqual(decoded[0], edit) {
				t.Fatal("display ordering changed a scalar type, list order, or native field")
			}
			after, err := EncodeConfigEdits(edits)
			if err != nil || !bytes.Equal(before, after) || edit.Fields["name"] != nil {
				t.Fatal("displaying the edit changed the aggregate storage bytes")
			}
		})
	}
}

func outboundEditorTestKeys(mapping *yaml.Node) []string {
	keys := make([]string, 0, len(mapping.Content)/2)
	for i := 0; i < len(mapping.Content); i += 2 {
		keys = append(keys, mapping.Content[i].Value)
	}
	return keys
}

func TestOutboundEditorYAMLShowsEmptyOperationsWithoutChangingStorage(t *testing.T) {
	display, err := EncodeOutboundEditorYAML(nil)
	if err != nil || string(display) != "prepend: []\nappend: []\nremove: []\n" {
		t.Fatalf("empty editor should show all three operations: %q, %v", display, err)
	}
	edits, err := DecodeOutboundEditorYAML(display)
	if err != nil || len(edits) != 0 {
		t.Fatalf("empty display created edits: %+v, %v", edits, err)
	}
	saved, err := EncodeConfigEdits(ConfigEdits{Proxies: edits})
	if err != nil || len(saved) != 0 {
		t.Fatalf("empty editor placeholders became stored data: %q, %v", saved, err)
	}
}
