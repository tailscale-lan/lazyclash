package mihomo

import (
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
)

func applyRuleEdits(cfg map[string]any, edits RuleEdits, view *ConfigEditView) error {
	rules, err := configRules(cfg)
	if err != nil {
		return err
	}
	if err := checkEditRules("edits.prepend", edits.Prepend); err != nil {
		return err
	}
	if err := checkEditRules("edits.append", edits.Append); err != nil {
		return err
	}
	removeByText, err := ruleTextRemovals(edits.Remove)
	if err != nil {
		return err
	}
	rows := make([]RuleRow, 0, len(edits.Prepend)+len(rules)+len(edits.Append))
	rows = appendRuleRows(rows, edits.Prepend, RulePrepend)
	hasRemoved := false
	for _, rule := range rules {
		row := RuleRow{Text: rule, Source: view.source("rules")}
		// Only source rows are suppressible, even if an addition has the same text.
		if _, removed := removeByText[row.Text]; !removed {
			rows = append(rows, row)
		} else if view != nil {
			row.Removed, hasRemoved = true, true
			rows = append(rows, row)
		}
	}
	rows = appendRuleRows(rows, edits.Append, RuleAppend)
	if view != nil {
		view.RuleEditorRows = rows
		if hasRemoved {
			// The editable list keeps the suppressed anchor, but runtime rules,
			// previews, and diagnostics must all see the same effective sequence.
			rows = slices.DeleteFunc(slices.Clone(rows), func(row RuleRow) bool { return row.Removed })
		}
		view.Rules = rows
		warnRulesAfterMatch(view, rows)
	}
	if !slices.EqualFunc(rules, rows, func(rule string, row RuleRow) bool { return rule == row.Text }) {
		entries := make([]any, len(rows))
		for i, row := range rows {
			entries[i] = row.Text
		}
		cfg["rules"] = entries
	}
	return nil
}

func ruleTextRemovals(texts []string) (map[string]struct{}, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	removed := make(map[string]struct{}, len(texts))
	for i, text := range texts {
		path := editPath("edits.remove", i)
		if strings.TrimSpace(text) == "" {
			return nil, diag.New("diagnostic.edits.removeText", "%s requires nonempty rule text", path)
		}
		if _, duplicate := removed[text]; duplicate {
			return nil, diag.New("diagnostic.edits.removeTextDuplicate", "%s lists a rule more than once", path)
		}
		removed[text] = struct{}{}
	}
	return removed, nil
}

func checkEditRules(path string, rules []string) error {
	for i, rule := range rules {
		if !ValidEditLine(rule) {
			return diag.New("diagnostic.edits.rule", "%s requires a nonempty single-line rule", editPath(path, i))
		}
	}
	return nil
}

func appendRuleRows(rows []RuleRow, rules []string, position RulePosition) []RuleRow {
	for i, rule := range rules {
		rows = append(rows, RuleRow{Text: rule, Source: EditSourceCustom, Position: position, Index: i})
	}
	return rows
}

func warnRulesAfterMatch(view *ConfigEditView, rows []RuleRow) {
	matchSeen := false
	for i, row := range rows {
		if matchSeen && row.Source == EditSourceCustom {
			view.notice(editPath("rules", i), "diagnostic.edits.afterMatch", "An earlier MATCH rule may prevent this edited rule from being reached.")
			return
		}
		kind, _, target := RuleFields(row.Text)
		if kind != "MATCH" {
			continue
		}
		switch target {
		case "", "PASS", "PASS-RULE":
		default:
			matchSeen = true
		}
	}
}
