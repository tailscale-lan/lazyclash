package mihomo

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestNonterminalMatchAllowsAppendedRules(t *testing.T) {
	opts := buildOptions(`rules: ['MATCH,PASS']`)
	opts.Edits.Rules = RuleEdits{Append: []string{"DOMAIN,example.invalid,DIRECT"}}
	_, view, err := BuildWithReport(opts)
	if err != nil || len(view.Rules) != 2 || hasEditNotice(view, "diagnostic.edits.afterMatch") {
		t.Fatalf("MATCH,PASS should allow appended rules: %+v, %v", view.Rules, err)
	}
}

func TestOutboundEditsRejectCollisionsDanglingReferencesAndCycles(t *testing.T) {
	const base = `
proxies: [{name: private-node, type: direct}]
proxy-groups: [{name: route, type: select, proxies: [private-node]}]
rules: ['AND,((DOMAIN,example.com),(NETWORK,tcp)),route', 'MATCH,DIRECT']
`
	for _, tc := range []struct {
		name, reason string
		edits        ConfigEdits
	}{
		{"subscription name collision", "edits.proxies[1].name conflicts", ConfigEdits{Proxies: []OutboundEdit{{Name: "private-node", Action: OutboundAdd, Fields: map[string]any{"type": "direct"}}}}},
		{"cross-kind name collision", "duplicate or reserved", ConfigEdits{Proxies: []OutboundEdit{{Name: "route", Action: OutboundAdd, Fields: map[string]any{"type": "direct"}}}}},
		{"removed node referenced by group", "proxy-groups[1].proxies", ConfigEdits{Proxies: []OutboundEdit{{Name: "private-node", Action: OutboundRemove}}}},
		{"removed group referenced by logical rule", "rule 1 references", ConfigEdits{Groups: []OutboundEdit{{Name: "route", Action: OutboundRemove}}}},
		{"self-referential group", "reference cycle", ConfigEdits{Groups: []OutboundEdit{{Name: "loop", Action: OutboundAdd, Fields: map[string]any{"type": "select", "proxies": []string{"loop"}}}}}},
		{"node dials through its own group", "dialer references contain a cycle", ConfigEdits{Proxies: []OutboundEdit{{Name: "loop-node", Action: OutboundAdd, Fields: map[string]any{"type": "direct", "dialer-proxy": "loop-group"}}}, Groups: []OutboundEdit{{Name: "loop-group", Action: OutboundAdd, Fields: map[string]any{"type": "select", "proxies": []string{"loop-node"}}}}}},
		{"unknown empty fallback", "proxy-groups[2].empty-fallback", ConfigEdits{Groups: []OutboundEdit{{Name: "bad-fallback", Action: OutboundAdd, Fields: map[string]any{"type": "select", "empty-fallback": "removed-node"}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := buildOptions(base)
			opts.Edits = tc.edits
			_, view, err := BuildWithReport(opts)
			if err == nil || !strings.Contains(err.Error(), tc.reason) || strings.Contains(err.Error(), "private-node") {
				t.Fatalf("unexpected error %v", err)
			}
			if tc.name == "removed node referenced by group" &&
				(len(view.ProxyEditorRows) != 1 || !view.ProxyEditorRows[0].Removed ||
					len(view.Proxies) != 0 || len(view.Groups) != 1) {
				t.Fatal("preview discarded rows needed to repair a dangling reference")
			}
		})
	}
}

func TestStaleEditsDoNotChangeAbsentOrNullFields(t *testing.T) {
	for _, base := range []string{
		"mode: rule",
		"proxies: null\nproxy-groups: null\nrules: null",
		"proxy-groups: [{name: route, type: select, proxies: [DIRECT]}]",
		"proxy-groups: [{name: route, type: select, proxies: [DIRECT], use: null}]",
	} {
		opts := buildOptions(base)
		unchanged, err := Build(opts)
		testutil.NoError(t, err)
		opts.Edits = ConfigEdits{
			Rules: RuleEdits{
				Remove: []string{"MATCH,DIRECT"},
			},
			Proxies: []OutboundEdit{{Name: "missing", Action: OutboundRemove}},
			Groups:  []OutboundEdit{{Name: "missing-group", Action: OutboundRemove}},
		}
		result, view, err := BuildWithReport(opts)
		if err != nil || !bytes.Equal(result, unchanged) || len(view.Notices) != 2 {
			t.Fatalf("stale edits changed an absent or null field for %q: %v, %+v", base, err, view.Notices)
		}
	}
}

func TestSubRuleReferencesIncludeNestedOutbounds(t *testing.T) {
	for _, tc := range []struct{ document, reason string }{
		{`rules: ['SUB-RULE,(DOMAIN,example.com),private-list']`, "rules[1] references an unknown sub-rule"},
		{"sub-rules:\n  private-list: ['MATCH,private-node']", "sub-rules entry 1 rule 1 references an unknown outbound"},
		{"sub-rules:\n  private-list: ['SUB-RULE,(DOMAIN,example.com),private-list']", "sub-rules contains a reference cycle"},
	} {
		_, err := Build(buildOptions(tc.document))
		if err == nil || !strings.Contains(err.Error(), tc.reason) || strings.Contains(err.Error(), "private-") {
			t.Fatalf("unexpected nested rule diagnostic %v", err)
		}
	}
}

func TestConfigEditsEncodingRejectsUnknownFieldsAndExtraDocuments(t *testing.T) {
	for _, raw := range []string{
		"null", "[]", "{}\n---\n{}", "rules: {}\nrules: {}", "rules: {invalid-field: private-value}",
		"proxies: [{name: test, action: add, fields: {type: direct, type: http}}]",
	} {
		if _, err := DecodeConfigEdits([]byte(raw)); err == nil || strings.Contains(err.Error(), "private-value") {
			t.Fatalf("saved configuration errors must reject malformed data without leaking values, got %v", err)
		}
	}
	raw, err := EncodeConfigEdits(ConfigEdits{})
	if err != nil || raw != nil {
		t.Fatalf("expected empty edits to have no saved data, got %v, %v", raw, err)
	}
	edits := ConfigEdits{Proxies: []OutboundEdit{{Name: "test", Action: OutboundAdd, Fields: map[string]any{"type": "direct", "integer": ^uint64(0)}}}}
	raw, err = EncodeConfigEdits(edits)
	testutil.NoError(t, err)
	decoded, err := DecodeConfigEdits(raw)
	if err != nil || !reflect.DeepEqual(edits, decoded) {
		t.Fatalf("saved fields did not round-trip exactly %+v, %v", decoded, err)
	}
}

func TestMihomoConfigEditsIntegration(t *testing.T) {
	bin := os.Getenv("LAZYCLASH_TEST_MIHOMO")
	if bin == "" {
		t.Skip("set LAZYCLASH_TEST_MIHOMO to a real Mihomo binary")
	}
	opts := buildOptions(`
proxies: [{name: one, type: direct}]
proxy-groups: [{name: route, type: select, proxies: [one, DIRECT]}]
rules: ['MATCH,route']
`)
	opts.GlobalOverride = []byte("dns: {enable: false, ipv6: false}")
	opts.Overrides = []byte("dns: {nameserver: [1.1.1.1]}")
	opts.Edits.Proxies = []OutboundEdit{
		{Name: "fixture-node", Action: OutboundAdd, Fields: map[string]any{"type": "socks5", "server": "127.0.0.1", "port": 1080, "udp": true}},
		{Name: "two", Action: OutboundAdd, Fields: map[string]any{"type": "direct"}},
	}
	opts.Edits.Groups = []OutboundEdit{{Name: "added-route", Action: OutboundAdd, Prepend: true, Fields: map[string]any{"type": "select", "proxies": []any{"two", "fixture-node", "DIRECT"}}}}
	opts.Edits.Rules = RuleEdits{Prepend: []string{"DOMAIN,localhost,DIRECT", "AND,((DOMAIN,example.org),(NETWORK,tcp)),added-route"}}
	raw, err := Build(opts)
	testutil.NoError(t, err)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	testutil.NoError(t, os.WriteFile(path, raw, 0600))
	testutil.NoError(t, Validate(t.Context(), bin, path, dir))
}

func hasEditNotice(view ConfigEditView, code string) bool {
	return slices.ContainsFunc(view.Notices, func(notice EditNotice) bool { return notice.Code == code })
}
