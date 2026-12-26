package overrides

import (
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

func (s *Session) outboundRows(kind string) []mihomo.OutboundRow {
	if kind == "groups" {
		return s.Draft.View.GroupEditorRows
	}
	return s.Draft.View.ProxyEditorRows
}

func outboundEdits(edits *mihomo.ConfigEdits, kind string) *[]mihomo.OutboundEdit {
	switch kind {
	case "groups":
		return &edits.Groups
	case "proxies":
		return &edits.Proxies
	}
	return nil
}

// editRules constructs a preview candidate. The accepted session and any
// parent checkpoint must survive rejected edits and stale async responses.
func (s *Session) editRules(operation string, row mihomo.RuleRow, values []string) (mihomo.ConfigEdits, bool) {
	edits := s.Draft.Edits
	draft := &edits.Rules
	switch operation {
	case "restore":
		i := slices.Index(draft.Remove, row.Text)
		if i < 0 {
			return edits, false
		}
		draft.Remove = slices.Delete(slices.Clone(draft.Remove), i, i+1)
	case "prepend", "append":
		if len(values) == 0 {
			return edits, false
		}
		if operation == "prepend" {
			draft.Prepend = slices.Concat(values, draft.Prepend)
		} else {
			draft.Append = slices.Concat(draft.Append, values)
		}
	case "remove", "relocate":
		if row.Source != mihomo.EditSourceCustom {
			if operation != "remove" || slices.Contains(draft.Remove, row.Text) {
				return edits, false
			}
			draft.Remove = append(slices.Clone(draft.Remove), row.Text)
			break
		}
		slot := customRuleSlot(draft, row)
		i := row.Index
		if slot == nil || i < 0 || i >= len(*slot) {
			return edits, false
		}
		value := (*slot)[i]
		*slot = slices.Delete(slices.Clone(*slot), i, i+1)
		if operation == "relocate" {
			if row.Position == mihomo.RulePrepend {
				draft.Append = append(slices.Clone(draft.Append), value)
			} else {
				draft.Prepend = append([]string{value}, draft.Prepend...)
			}
		}
	default:
		return edits, false
	}
	return edits, true
}

func customRuleSlot(draft *mihomo.RuleEdits, row mihomo.RuleRow) *[]string {
	switch row.Position {
	case mihomo.RulePrepend:
		return &draft.Prepend
	case mihomo.RuleAppend:
		return &draft.Append
	default:
		return nil
	}
}

// addOutbounds validates the whole batch before constructing a candidate.
// The first name is the selection to restore once its preview is accepted.
func (s *Session) addOutbounds(kind string, values []map[string]any, prepend bool) (mihomo.ConfigEdits, string, error) {
	edits := s.Draft.Edits
	slot := outboundEdits(&edits, kind)
	if slot == nil || len(values) == 0 {
		return edits, "", nil
	}
	rows := s.outboundRows(kind)
	names := make(map[string]bool, len(values)+len(*slot)+len(rows))
	for _, edit := range *slot {
		names[edit.Name] = true
	}
	for _, row := range rows {
		names[row.Name] = true
	}
	additions := make([]mihomo.OutboundEdit, 0, len(values))
	for _, fields := range values {
		name, _ := fields["name"].(string)
		if !mihomo.ValidEditLine(name) || names[name] {
			return edits, "", diag.New("customization.outbound_name_error", "Each imported entry needs a unique name.")
		}
		if typ, _ := fields["type"].(string); strings.TrimSpace(typ) == "" {
			return edits, "", diag.New("customization.outbound_type_error", "Each imported entry needs a Mihomo type.")
		}
		names[name] = true
		additions = append(additions, mihomo.OutboundEdit{Name: name, Action: mihomo.OutboundAdd, Prepend: prepend, Fields: fields})
	}
	if prepend {
		*slot = append(additions, (*slot)...)
	} else {
		*slot = slices.Concat(*slot, additions)
	}
	return edits, additions[0].Name, nil
}

func (s *Session) changeOutbound(kind, operation, target string) (mihomo.ConfigEdits, bool) {
	candidate := s.Draft.Edits
	slot := outboundEdits(&candidate, kind)
	if slot == nil {
		return candidate, false
	}
	edits := slices.Clone(*slot)
	i := slices.IndexFunc(edits, func(edit mihomo.OutboundEdit) bool { return edit.Name == target })
	switch operation {
	case "remove":
		if i < 0 {
			edits = append(edits, mihomo.OutboundEdit{Name: target, Action: mihomo.OutboundRemove})
		} else if edits[i].Action == mihomo.OutboundAdd {
			edits = slices.Delete(edits, i, i+1)
		} else {
			return candidate, false
		}
	case "restore":
		if i < 0 || edits[i].Action != mihomo.OutboundRemove {
			return candidate, false
		}
		edits = slices.Delete(edits, i, i+1)
	case "relocate":
		if i < 0 || edits[i].Action != mihomo.OutboundAdd {
			return candidate, false
		}
		edit := edits[i]
		edit.Prepend = !edit.Prepend
		edits = slices.Delete(edits, i, i+1)
		if edit.Prepend {
			edits = slices.Insert(edits, 0, edit)
		} else {
			edits = append(edits, edit)
		}
	default:
		return candidate, false
	}
	*slot = edits
	return candidate, true
}
