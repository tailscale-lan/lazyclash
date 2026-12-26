package overrides

import (
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

// ApplyRow validates a visible editor action against the accepted draft.
// A reference guard changes the focus without submitting a preview.
func (w *Workspace) ApplyRow(action string, index int) (edits mihomo.ConfigEdits, focus string, changed bool) {
	rows := w.matches()
	at := rows.index(index)
	if at < 0 {
		return
	}
	e := &w.Editor
	switch w.Actions() {
	case RuleActions:
		rule := w.Rules()[index]
		if rule.Removed != (action == "restore") || action == "relocate" && (rule.Source != mihomo.EditSourceCustom || rule.Position != mihomo.RulePrepend && rule.Position != mihomo.RuleAppend) {
			return
		}
		edits, changed = w.editRules(action, rule, nil)
		if changed && action == "relocate" {
			e.pending = pendingEdit{count: 1, prepend: rule.Position == mihomo.RuleAppend}
		}
		if changed && action == "remove" && rule.Source == mihomo.EditSourceCustom && index == len(w.Rules())-1 {
			index = max(0, index-1)
		}
	case OutboundActions:
		list := w.Outbounds()
		row := list[index]
		if row.Removed != (action == "restore") || action == "relocate" && row.Source != mihomo.EditSourceCustom {
			return
		}
		e.BlockedDelete = nil
		if action == "remove" {
			if refs := w.Draft.View.ReferencesToOutbound(row.Name); len(refs) > 0 {
				e.BlockedDelete = &DeleteBlock{Name: row.Name, Refs: refs}
				w.Page.Selected = index
				return edits, ReferencesID, false
			}
		}
		edits, changed = w.changeOutbound(w.Page.Name, action, row.Name)
		if changed {
			target := row.Name
			if action == "remove" && row.Source == mihomo.EditSourceCustom {
				switch {
				case at+1 < rows.count:
					target = list[rows.at(at+1)].Name
				case at > 0:
					target = list[rows.at(at-1)].Name
				default:
					target = ""
				}
			}
			e.pending = pendingEdit{outbound: target}
		}
	default:
		return
	}
	w.Page.Selected = index
	return edits, ListID, changed
}

// AdditionInput is shared by the add buttons, validation and save guard.
func (v View) AdditionInput() (id, value string) {
	if v.Disabled || v.Expanded != "" || !v.IncrementalPage() {
		return
	}
	w := v.Workspace
	e := &w.Editor
	if e.Mode != FormMode || e.Picking {
		return
	}
	switch w.Page.Name {
	case "rules":
		return RuleContentID, e.rule.Value()
	case "proxies":
		return LinksID, e.links.Value()
	case "groups":
		return GroupNameID, e.name.Value()
	}
	return
}

func (w *Workspace) Add(value string, prepend bool) (mihomo.ConfigEdits, bool, error) {
	e := &w.Editor
	addition, err := w.PrepareAddition(e.Form, value, prepend)
	if err != nil || addition.Count == 0 {
		return addition.Edits, false, err
	}
	e.pending = pendingEdit{count: addition.Count, prepend: prepend, outbound: addition.FirstName}
	if w.Page.Name != "proxies" {
		t := &template{Form: e.Form, rule: e.rule.Value(), name: e.name.Value()}
		t.Members = slices.Clone(t.Members)
		e.pending.template = t
	}
	return addition.Edits, true, nil
}

// StageText handles the multiline rule and outbound entry shortcut.
func (w *Workspace) StageText() (mihomo.ConfigEdits, bool, error) {
	text := w.Text.Value()
	var edits mihomo.ConfigEdits
	switch w.Operation {
	case "prepend", "append":
		var rules []string
		for line := range strings.SplitSeq(text, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				rules = append(rules, line)
			}
		}
		if len(rules) == 0 || slices.ContainsFunc(rules, func(line string) bool { return !mihomo.ValidEditLine(line) }) {
			return edits, false, diag.New("customization.rule_input_error", "Enter a valid, nonempty rule on each line.")
		}
		edits, changed := w.editRules(w.Operation, mihomo.RuleRow{}, rules)
		return edits, changed, nil
	case "add-outbound":
		category := w.category()
		field := "proxies"
		if category == "groups" {
			field = "proxy-groups"
		}
		values, err := mihomo.ParseOutboundInput(text, field)
		if err != nil {
			return edits, false, diag.New("customization.outbound_input_error", "Enter one Mihomo YAML mapping or import a list with unique keys in each mapping.")
		}
		edits, selection, err := w.addOutbounds(category, values, false)
		if err == nil {
			w.Editor.pending = pendingEdit{outbound: selection}
		}
		return edits, selection != "", err
	}
	return edits, false, nil
}

func (e *Editor) RejectPreview() { e.pending = pendingEdit{} }

// AcceptPreview applies only the continuation of a successful preview.
// A rejected preview must leave input, selection and the saved template intact.
func (w *Workspace) AcceptPreview() string {
	e := &w.Editor
	p := e.pending
	e.pending = pendingEdit{}
	if p.visual {
		return w.formMode()
	}
	if p.template != nil {
		e.template = p.template
	}
	if p.outbound != "" {
		if i := slices.IndexFunc(w.Outbounds(), func(row mihomo.OutboundRow) bool { return row.Name == p.outbound }); i >= 0 {
			w.Page.Selected = i
			if p.count > 0 {
				w.Page.Top = i
			}
		}
	}
	if p.count == 0 {
		return ""
	}
	switch w.Page.Name {
	case "rules":
		index := 0
		if !p.prepend {
			index = max(0, len(w.Rules())-p.count)
		}
		w.Page.Selected, w.Page.Top = index, index
	case "proxies":
		e.links.Reset()
	}
	return ListID
}
