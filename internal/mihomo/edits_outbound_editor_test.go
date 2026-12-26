package mihomo

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bytes"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func outboundRowNames(rows []OutboundRow) []string {
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		names = append(names, row.Name)
	}
	return names
}

func TestOutboundEditorRowsKeepSuppressedSourceAnchors(t *testing.T) {
	opts := buildOptions(`
proxy-providers:
  source: {type: inline, payload: [{name: provided, type: direct}]}
rules: ['MATCH,kept-group']
`)
	opts.GlobalOverride = []byte(`
proxies:
  - {name: first, type: direct}
  - {name: hidden-node, type: direct}
  - {name: last, type: direct}
`)
	opts.Overrides = []byte(`
proxy-groups:
  - {name: kept-group, type: select, proxies: [first], use: [source]}
  - {name: hidden-group, type: select, proxies: [hidden-node]}
  - {name: tail-group, type: select, proxies: [last]}
`)
	opts.Edits.Proxies = []OutboundEdit{
		{Name: "hidden-node", Action: OutboundRemove},
		{Name: "end-node", Action: OutboundAdd, Fields: map[string]any{"type": "direct"}},
		{Name: "start-node", Action: OutboundAdd, Prepend: true, Fields: map[string]any{"type": "direct"}},
	}
	opts.Edits.Groups = []OutboundEdit{
		{Name: "hidden-group", Action: OutboundRemove},
		{Name: "start-group", Action: OutboundAdd, Prepend: true, Fields: map[string]any{"type": "select", "proxies": []string{"start-node"}}},
	}
	raw, view, err := BuildWithReport(opts)
	testutil.NoError(t, err)
	for _, tc := range []struct {
		name string
		rows []OutboundRow
		want []string
	}{
		{"editor proxies", view.ProxyEditorRows, []string{"start-node", "first", "hidden-node", "last", "end-node"}},
		{"editor groups", view.GroupEditorRows, []string{"start-group", "kept-group", "hidden-group", "tail-group"}},
		{"effective proxies", view.Proxies, []string{"start-node", "first", "last", "end-node"}},
		{"effective groups", view.Groups, []string{"start-group", "kept-group", "tail-group"}},
	} {
		if got := outboundRowNames(tc.rows); !slices.Equal(got, tc.want) {
			t.Errorf("%s = %v, want %v", tc.name, got, tc.want)
		}
	}
	if row := view.ProxyEditorRows[2]; !row.Removed || row.Name != "hidden-node" || row.Source != EditSourceGlobalOverlay {
		t.Fatalf("node did not retain its name or global-override source: %+v", row)
	}
	if row := view.GroupEditorRows[2]; !row.Removed || row.Source != EditSourceOverlay {
		t.Fatalf("group did not retain its profile-override source: %+v", row)
	}
	if !view.ProxyEditorRows[0].Prepend || view.ProxyEditorRows[4].Prepend ||
		!view.GroupEditorRows[0].Prepend || view.ProxyEditorRows[1].Source != EditSourceGlobalOverlay {
		t.Fatal("editor lost the placement or source of an active row")
	}
	for _, name := range []string{"hidden-node", "hidden-group"} {
		if bytes.Contains(raw, []byte(name)) {
			t.Errorf("suppressed outbound %q leaked into the effective configuration", name)
		}
	}
	for _, name := range []string{"hidden-node", "hidden-group", "provided"} {
		if slices.Contains(view.GroupMemberNames, name) {
			t.Errorf("non-explicit or suppressed outbound %q became a group member candidate", name)
		}
	}
	if !slices.Contains(view.GroupMemberNames, "start-group") || !slices.Contains(view.GroupMemberNames, "end-node") {
		t.Fatal("effective member candidates were lost")
	}
	runtime, err := Build(opts)
	if err != nil || !bytes.Equal(raw, runtime) {
		t.Fatalf("report changed the effective configuration: %v", err)
	}
}

func TestSuppressedOutboundRemainsRestorableWithDanglingReference(t *testing.T) {
	opts := buildOptions(`
proxies: [{name: node, type: direct}]
proxy-groups: [{name: group, type: select, proxies: [node, DIRECT]}]
`)
	opts.Edits.Proxies = []OutboundEdit{{Name: "node", Action: OutboundRemove}}
	_, view, err := BuildWithReport(opts)
	if err == nil || !strings.Contains(err.Error(), "proxy-groups[1].proxies") {
		t.Fatalf("dangling group member did not prevent a build: %v", err)
	}
	if len(view.Proxies) != 0 || len(view.ProxyEditorRows) != 1 || !view.ProxyEditorRows[0].Removed ||
		view.ProxyEditorRows[0].Name != "node" || slices.Contains(view.GroupMemberNames, "node") {
		t.Fatalf("invalid draft lost the restore anchor or exposed it as effective: %+v", view)
	}
}

func TestOutboundRestoredGroupRetainsNativeDefinition(t *testing.T) {
	opts := buildOptions(`
proxies: [{name: node, type: direct}]
proxy-providers:
  source: {type: inline, payload: [{name: provided, type: direct}]}
proxy-groups:
  - {name: route, type: select, proxies: [node, DIRECT], use: [source], filter: preserve}
rules: ['MATCH,DIRECT']
`)
	opts.Edits.Groups = []OutboundEdit{{Name: "route", Action: OutboundRemove}}
	raw, err := EncodeConfigEdits(opts.Edits)
	testutil.NoError(t, err)
	opts.Edits, err = DecodeConfigEdits(raw)
	testutil.NoError(t, err)
	_, view, err := BuildWithReport(opts)
	if err != nil || len(view.Groups) != 0 || len(view.GroupEditorRows) != 1 || !view.GroupEditorRows[0].Removed {
		t.Fatalf("suppressed group was not editor-only: %+v, %v", view.GroupEditorRows, err)
	}
	opts.Edits.Groups = nil
	_, view, err = BuildWithReport(opts)
	if err != nil || len(view.Groups) != 1 || len(view.GroupEditorRows) != 1 {
		t.Fatalf("restoring failed: %v", err)
	}
	row := view.Groups[0]
	if row.Removed || view.GroupEditorRows[0].Removed || row.Name != "route" ||
		row.Fields["filter"] != "preserve" ||
		!reflect.DeepEqual(row.Fields["proxies"], []any{"node", "DIRECT"}) ||
		!reflect.DeepEqual(row.Fields["use"], []any{"source"}) {
		t.Fatalf("restoring altered the source definition: %+v", row)
	}
}
