package mihomo

import (
	"maps"
	"slices"
)

type OutboundReferenceKind string

const (
	OutboundReferenceRule     OutboundReferenceKind = "rule"
	OutboundReferenceSubRule  OutboundReferenceKind = "sub-rule"
	OutboundReferenceMember   OutboundReferenceKind = "member"
	OutboundReferenceFallback OutboundReferenceKind = "fallback"
	OutboundReferenceDialer   OutboundReferenceKind = "dialer"
)

// OutboundReference describes one location in the effective configuration.
// Its rule text or definition name is private; show it only on demand.
type OutboundReference struct {
	Kind  OutboundReferenceKind
	Name  string // Referencing group, node, or named sub-rule list.
	Index int    // One-based position of the rule or group member.
	Rule  string // Exact effective rule text, if this is a rule reference.
}

func (v ConfigEditView) ReferencesToOutbound(name string) []OutboundReference {
	return v.outboundReferences[name]
}

func collectOutboundReferences(cfg map[string]any, view *ConfigEditView) {
	existing := make(map[string]struct{}, len(view.Proxies)+len(view.Groups))
	for _, rows := range [][]OutboundRow{view.Proxies, view.Groups} {
		for _, row := range rows {
			existing[row.Name] = struct{}{}
		}
	}
	if len(existing) == 0 {
		return
	}
	refs := make(map[string][]OutboundReference)
	add := func(target string, ref OutboundReference) {
		if _, ok := existing[target]; ok {
			refs[target] = append(refs[target], ref)
		}
	}
	addRule := func(rule string, ref OutboundReference) {
		kind, _, target := RuleFields(rule)
		if target == "" || kind == "SUB-RULE" {
			return // SUB-RULE links to a named rule list, not an outbound.
		}
		ref.Rule = rule
		add(target, ref)
	}
	for i, row := range view.Rules {
		addRule(row.Text, OutboundReference{Kind: OutboundReferenceRule, Index: i + 1})
	}
	subRules, _ := cfg["sub-rules"].(map[string]any)
	for _, name := range slices.Sorted(maps.Keys(subRules)) {
		rows, _ := stringReferences(subRules, name)
		for i, rule := range rows {
			addRule(rule, OutboundReference{Kind: OutboundReferenceSubRule, Name: name, Index: i + 1})
		}
	}
	for _, group := range view.Groups {
		members, _ := stringReferences(group.Fields, "proxies")
		for i, member := range members {
			if member != group.Name {
				add(member, OutboundReference{Kind: OutboundReferenceMember, Name: group.Name, Index: i + 1})
			}
		}
		if fallback, _ := group.Fields["empty-fallback"].(string); fallback != "" && fallback != group.Name {
			add(fallback, OutboundReference{Kind: OutboundReferenceFallback, Name: group.Name})
		}
	}
	for _, node := range view.Proxies {
		if dialer, _ := node.Fields["dialer-proxy"].(string); dialer != "" && dialer != node.Name {
			add(dialer, OutboundReference{Kind: OutboundReferenceDialer, Name: node.Name})
		}
	}
	view.outboundReferences = refs
}
