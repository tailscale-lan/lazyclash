package mihomo

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"slices"
	"testing"
)

func TestConfigEditsReportExactSurvivingOutboundReferences(t *testing.T) {
	const target = "Target"
	const customRule = "DOMAIN,custom.example.invalid,Target"
	const sourceRule = "DOMAIN,source.example.invalid,Target"
	const removedRule = "DOMAIN,removed.example.invalid,Target"
	const nestedRule = "AND,((DOMAIN,nested.example.invalid),(NETWORK,tcp)),Target"
	opts := buildOptions(`
proxies:
  - {name: dialer-owner, type: direct, dialer-proxy: Target}
  - {name: deleted-dialer, type: direct, dialer-proxy: Target}
  - {name: Target-more, type: direct}
rules: ['DOMAIN,base-only.example.invalid,Target']
`)
	opts.GlobalOverride = []byte(`
sub-rules:
  Target: ['MATCH,DIRECT']
  dispatch: ['` + nestedRule + `']
rules: ['DOMAIN,global-only.example.invalid,Target']
`)
	opts.Overrides = []byte(`
proxy-groups:
  - {name: member-group, type: select, proxies: [DIRECT, Target]}
  - {name: fallback-group, type: select, proxies: [DIRECT], empty-fallback: Target}
  - {name: deleted-group, type: select, proxies: [Target]}
  - {name: nonmatching-group, type: select, proxies: [Target-more]}
rules:
  - 'SUB-RULE,(DOMAIN,dispatch.example.invalid),Target'
  - '` + sourceRule + `'
  - '` + removedRule + `'
  - 'DOMAIN,nonmatching.example.invalid,Target-more'
  - 'MATCH,DIRECT'
`)
	opts.Edits.Rules = RuleEdits{Prepend: []string{customRule}, Remove: []string{removedRule}}
	opts.Edits.Proxies = []OutboundEdit{
		{Name: target, Action: OutboundAdd, Fields: map[string]any{"type": "direct"}},
		{Name: "deleted-dialer", Action: OutboundRemove},
	}
	opts.Edits.Groups = []OutboundEdit{
		{Name: "deleted-group", Action: OutboundRemove},
		{Name: "added-group", Action: OutboundAdd, Fields: map[string]any{"type": "select", "proxies": []any{target}}},
	}

	_, view, err := BuildWithReport(opts)
	testutil.NoError(t, err)
	want := []OutboundReference{
		{Kind: OutboundReferenceRule, Index: 1, Rule: customRule},
		{Kind: OutboundReferenceRule, Index: 3, Rule: sourceRule},
		{Kind: OutboundReferenceSubRule, Name: "dispatch", Index: 1, Rule: nestedRule},
		{Kind: OutboundReferenceMember, Name: "member-group", Index: 2},
		{Kind: OutboundReferenceFallback, Name: "fallback-group"},
		{Kind: OutboundReferenceMember, Name: "added-group", Index: 1},
		{Kind: OutboundReferenceDialer, Name: "dialer-owner"},
	}
	if got := view.ReferencesToOutbound(target); !slices.Equal(got, want) {
		t.Fatalf("unexpected outbound references: %+v", got)
	}
	if len(view.ReferencesToOutbound("target")) != 0 || len(view.ReferencesToOutbound("Target-more")) != 2 {
		t.Fatal("reference lookup did not use exact names")
	}
}

func TestConfigEditsReportIgnoresReferencesOwnedByTheRemovedEntry(t *testing.T) {
	opts := buildOptions(`
proxies: [{name: self-node, type: direct, dialer-proxy: self-node}]
proxy-groups: [{name: self-group, type: select, proxies: [self-group]}]
rules: ['MATCH,DIRECT']
`)
	_, view, err := BuildWithReport(opts)
	if err == nil {
		t.Fatal("self references must still fail normal validation")
	}
	if len(view.ReferencesToOutbound("self-node")) != 0 || len(view.ReferencesToOutbound("self-group")) != 0 {
		t.Fatal("removing an invalid self-referencing definition should not be blocked")
	}
}
