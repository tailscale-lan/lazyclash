package mihomo

import (
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Only aggregate storage combines rules and outbounds. Each Advanced editor
// uses a document scoped to its own category.
type configEditsWire struct {
	Rules   ruleEditsWire  `yaml:",inline"`
	Proxies []OutboundEdit `yaml:"proxies,omitempty"`
	Groups  []OutboundEdit `yaml:"groups,omitempty"`
}

type ruleEditsWire struct {
	Prepend []string  `yaml:"prepend,omitempty"`
	Append  []string  `yaml:"append,omitempty"`
	Remove  yaml.Node `yaml:"remove,omitempty"`
}

func newConfigEditsWire(edits ConfigEdits) (configEditsWire, error) {
	if err := validateAggregateOutboundOperations(edits.Proxies, edits.Groups); err != nil {
		return configEditsWire{}, err
	}
	rules, err := newRuleEditsWire(edits.Rules)
	return configEditsWire{Rules: rules, Proxies: edits.Proxies, Groups: edits.Groups}, err
}

func (wire configEditsWire) configEdits() (ConfigEdits, error) {
	if err := validateAggregateOutboundOperations(wire.Proxies, wire.Groups); err != nil {
		return ConfigEdits{}, err
	}
	rules, err := wire.Rules.ruleEdits()
	if err != nil {
		return ConfigEdits{}, err
	}
	return ConfigEdits{Rules: rules, Proxies: wire.Proxies, Groups: wire.Groups}, nil
}

func validateAggregateOutboundOperations(proxies, groups []OutboundEdit) error {
	for _, category := range []struct {
		path  string
		edits []OutboundEdit
	}{{"edits.proxies", proxies}, {"edits.groups", groups}} {
		for i, edit := range category.edits {
			if err := validateOutboundOperation(editPath(category.path, i), edit); err != nil {
				return err
			}
		}
	}
	return nil
}

// EncodeRuleEditorYAML shows every operation in the editor, even when the
// persisted document has no entries for it.
func EncodeRuleEditorYAML(edits RuleEdits) ([]byte, error) {
	if _, err := ruleTextRemovals(edits.Remove); err != nil {
		return nil, err
	}
	return encodeEditsYAML(struct {
		Prepend []string `yaml:"prepend"`
		Append  []string `yaml:"append"`
		Remove  []string `yaml:"remove"`
	}{edits.Prepend, edits.Append, slices.Sorted(slices.Values(edits.Remove))})
}

func DecodeRuleEditorYAML(raw []byte) (RuleEdits, error) {
	if isEmptyEditorYAML(raw) {
		return RuleEdits{}, nil
	}
	var wire *ruleEditsWire
	if err := decodeEditsYAML(raw, &wire); err != nil {
		return RuleEdits{}, err
	}
	if wire == nil {
		return RuleEdits{}, invalidConfigEditsEncoding()
	}
	return wire.ruleEdits()
}

// Blank and comment-only source files have no incremental operations.
func isEmptyEditorYAML(raw []byte) bool {
	for line := range strings.SplitSeq(string(raw), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			return false
		}
	}
	return true
}

func newRuleEditsWire(edits RuleEdits) (ruleEditsWire, error) {
	wire := ruleEditsWire{Prepend: edits.Prepend, Append: edits.Append}
	if _, err := ruleTextRemovals(edits.Remove); err != nil {
		return ruleEditsWire{}, err
	}
	if len(edits.Remove) > 0 {
		if err := wire.Remove.Encode(slices.Sorted(slices.Values(edits.Remove))); err != nil {
			return ruleEditsWire{}, invalidConfigEditsEncoding()
		}
	}
	return wire, nil
}

func (wire ruleEditsWire) ruleEdits() (RuleEdits, error) {
	remove, err := decodeRuleTextRemovals(&wire.Remove)
	if err != nil {
		return RuleEdits{}, err
	}
	return RuleEdits{Prepend: wire.Prepend, Append: wire.Append, Remove: remove}, nil
}
func decodeRuleTextRemovals(node *yaml.Node) ([]string, error) {
	if node.Kind == 0 {
		return nil, nil
	}
	if node.Kind == yaml.AliasNode {
		node = node.Alias
	}
	if node == nil || node.Kind != yaml.SequenceNode {
		return nil, invalidConfigEditsEncoding()
	}
	// Decode the nodes directly: YAML's []string decoder otherwise skips null
	// items and can coerce unquoted numbers or booleans into rule text.
	var texts []string
	for _, item := range node.Content {
		if item.Kind == yaml.AliasNode {
			item = item.Alias
		}
		if item == nil || item.Kind != yaml.ScalarNode || item.ShortTag() != "!!str" {
			return nil, invalidConfigEditsEncoding()
		}
		texts = append(texts, item.Value)
	}
	if _, err := ruleTextRemovals(texts); err != nil {
		return nil, err
	}
	return texts, nil
}
