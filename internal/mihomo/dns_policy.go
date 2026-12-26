package mihomo

import (
	"slices"

	"gopkg.in/yaml.v3"
)

var dnsPolicyFields = [...]string{"nameserver-policy", "proxy-server-nameserver-policy"}

// Mihomo tries matching DNS policies in declaration order. All other native
// fields still use the ordinary maps understood by the configuration editors.
type dnsPolicy []dnsPolicyEntry

type dnsPolicyEntry struct{ key, value any }

// Decode through yaml.v3 first so duplicate keys, alias limits and merge
// precedence are checked exactly as for the rest of the document. Only the
// order comes from the syntax tree, never unresolved aliases or comments.
func configFields(doc *yaml.Node) (map[string]any, error) {
	var fields map[string]any
	if err := doc.Decode(&fields); err != nil {
		return nil, err
	}
	dns := stringMapping(fields["dns"])
	if dns != nil {
		fields["dns"] = dns
	}
	if !slices.ContainsFunc(dnsPolicyFields[:], func(key string) bool { return dns[key] != nil }) {
		return fields, nil
	}
	// Let yaml.v3 resolve aliases and << on the enclosing mappings too.
	var source struct{ DNS map[string]yaml.Node }
	if err := doc.Decode(&source); err != nil {
		return nil, err
	}
	for _, field := range dnsPolicyFields {
		node := source.DNS[field]
		var err error
		switch values := dns[field].(type) {
		case map[string]any:
			dns[field], err = orderedPolicy(&node, values)
		case map[any]any:
			dns[field], err = orderedPolicy(&node, values)
		}
		if err != nil {
			return nil, err
		}
	}
	return fields, nil
}

// MatchDNSPolicyFields pairs resolvers by name only for identical priority
// lists. Otherwise the entire ordered mapping must be compared as YAML.
func MatchDNSPolicyFields(before, after any) (names []string, left, right map[string]any) {
	old, hadOld := before.(dnsPolicy)
	next, hasNext := after.(dnsPolicy)
	if !hadOld || !hasNext || len(old) != len(next) {
		return nil, nil, nil
	}
	names = make([]string, len(old))
	for i, entry := range old {
		name, ok := entry.key.(string)
		if !ok || name != next[i].key {
			return nil, nil, nil
		}
		names[i] = name
	}
	left, right = make(map[string]any, len(old)), make(map[string]any, len(next))
	for i, name := range names {
		left[name], right[name] = old[i].value, next[i].value
	}
	return names, left, right
}

// Resolve << at its position in the policy. Repeated keys take their first
// position and their effective value from the decoder. Consume the private
// map as we go, including keys from inline or aliased merge sequences.
func orderedPolicy[K comparable](node *yaml.Node, values map[K]any) (dnsPolicy, error) {
	policy := make(dnsPolicy, 0, len(values))
	seen := make(map[*yaml.Node]bool)
	var visit func(*yaml.Node) error
	visit = func(n *yaml.Node) error {
		if seen[n] {
			return nil
		}
		seen[n] = true
		switch n.Kind {
		case yaml.AliasNode:
			return visit(n.Alias)
		case yaml.SequenceNode:
			for _, part := range n.Content {
				if err := visit(part); err != nil {
					return err
				}
			}
		case yaml.MappingNode:
			for i := 0; i < len(n.Content); i += 2 {
				k := n.Content[i]
				if k.Kind == yaml.ScalarNode && k.Value == "<<" && k.ShortTag() == "!!merge" {
					if err := visit(n.Content[i+1]); err != nil {
						return err
					}
					continue
				}
				var key K
				if err := k.Decode(&key); err != nil {
					return err
				}
				if value, ok := values[key]; ok {
					policy = append(policy, dnsPolicyEntry{key, value})
					delete(values, key)
				}
			}
		}
		return nil
	}
	if err := visit(node); err != nil {
		return nil, err
	}
	if len(values) != 0 {
		return nil, invalidConfigMapping()
	}
	return policy, nil
}

func (p dnsPolicy) merge(layer dnsPolicy) dnsPolicy {
	positions := make(map[any]int, len(p))
	for i, entry := range p {
		positions[entry.key] = i
	}
	for _, entry := range layer {
		if i, exists := positions[entry.key]; exists {
			p[i].value = mergeValue(p[i].value, entry.value)
		} else {
			entry.value = mergeValue(nil, entry.value)
			p = append(p, entry)
		}
	}
	return p
}

func (p dnsPolicy) MarshalYAML() (any, error) {
	mapping := &yaml.Node{Kind: yaml.MappingNode, Content: make([]*yaml.Node, 0, 2*len(p))}
	keys := make(map[string]bool, len(p))
	for _, entry := range p {
		key, err := policyNode(entry.key)
		if err != nil {
			return nil, err
		}
		// Distinct YAML types can normalize to the same scalar text.
		if keys[key.Value] {
			return nil, invalidConfigMapping()
		}
		keys[key.Value] = true
		value, err := policyNode(entry.value)
		if err != nil {
			return nil, err
		}
		mapping.Content = append(mapping.Content, key, value)
	}
	return mapping, nil
}

// Native policies contain strings or lists of resolvers. Build their nodes
// directly, leaving other YAML types to the standard encoder.
func policyNode(value any) (*yaml.Node, error) {
	var n yaml.Node
	switch v := value.(type) {
	case string:
		n.SetString(v)
		if v == "<<" {
			n.Style = yaml.DoubleQuotedStyle // A literal name, not a merge key.
		}
	case []any:
		n.Kind = yaml.SequenceNode
		for _, item := range v {
			child, err := policyNode(item)
			if err != nil {
				return nil, err
			}
			n.Content = append(n.Content, child)
		}
	default:
		if err := n.Encode(v); err != nil {
			return nil, err
		}
	}
	return &n, nil
}
