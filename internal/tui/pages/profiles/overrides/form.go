package overrides

import (
	"slices"
	"strings"
	"unicode"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

// Form holds visual choices across focus changes and YAML previews.
// The caller supplies the active text only, so node links aren't duplicated.
type Form struct {
	RuleType, Target, GroupType string
	Members                     []string
}

var ruleTypes = []string{"DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD", "IP-CIDR", "IP-CIDR6", "GEOIP", "GEOSITE", "RULE-SET"}

var groupTypes = []string{"select", "url-test", "fallback", "load-balance", "relay"}

func NewForm() Form {
	return Form{RuleType: ruleTypes[0], Target: "DIRECT", GroupType: groupTypes[0]}
}

func (f *Form) toggleMember(name string) {
	if index := slices.Index(f.Members, name); index >= 0 {
		f.Members = slices.Delete(slices.Clone(f.Members), index, index+1)
	} else {
		f.Members = append(slices.Clone(f.Members), name)
	}
}

func (w *Workspace) memberCandidates(group, query string) []string {
	group, query = strings.TrimSpace(group), strings.ToLower(strings.TrimSpace(query))
	return slices.DeleteFunc(slices.Clone(w.Draft.View.GroupMemberNames), func(name string) bool {
		return name == group || !strings.Contains(strings.ToLower(name), query)
	})
}

// canAdd checks completeness only. Parse links and explain invalid content on
// submit, not during typing or on every repaint.
func (w *Workspace) canAdd(f Form, value string) bool {
	if w.Draft.Token == "" || strings.TrimSpace(value) == "" {
		return false
	}
	switch w.Page.Name {
	case "rules":
		return slices.Contains(ruleTypes, f.RuleType) && slices.Contains(w.Draft.View.GroupMemberNames, f.Target)
	case "proxies":
		return true
	case "groups":
		return slices.Contains(groupTypes, f.GroupType) && len(f.Members) > 0
	}
	return false
}

// Addition carries the selection to apply only after preview succeeds.
type Addition struct {
	Edits     mihomo.ConfigEdits
	Count     int
	FirstName string
}

func (w *Workspace) PrepareAddition(f Form, value string, prepend bool) (Addition, error) {
	if !w.canAdd(f, value) {
		return Addition{}, nil
	}
	var outbounds []map[string]any
	switch w.Page.Name {
	case "rules":
		content := strings.TrimSpace(value)
		if strings.ContainsRune(content, ',') || strings.ContainsFunc(content, unicode.IsControl) {
			return Addition{}, diag.New("customization.rule_input_error", "Enter a valid, nonempty rule on each line.")
		}
		operation := "append"
		if prepend {
			operation = "prepend"
		}
		edits, _ := w.editRules(operation, mihomo.RuleRow{}, []string{f.RuleType + "," + content + "," + f.Target})
		return Addition{Edits: edits, Count: 1}, nil
	case "proxies":
		nodes, err := parseIncrementalLinks(value)
		if err != nil {
			return Addition{}, err
		}
		outbounds = nodes
	case "groups":
		outbounds = []map[string]any{{"name": strings.TrimSpace(value), "type": f.GroupType, "proxies": slices.Clone(f.Members)}}
	}
	edits, name, err := w.addOutbounds(w.Page.Name, outbounds, prepend)
	if err != nil {
		return Addition{}, err
	}
	return Addition{Edits: edits, Count: len(outbounds), FirstName: name}, nil
}
