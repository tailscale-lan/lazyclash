package mihomo

import (
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
)

// applyConfigEdits starts from the configuration after its YAML overrides.
// Validate the resulting containers and references only after all edits have run,
// so an edit that removes an outbound cannot leave invalid references.
func applyConfigEdits(cfg map[string]any, edits ConfigEdits, view *ConfigEditView) error {
	if view == nil && edits.Empty() {
		return nil
	}
	if view != nil || len(edits.Proxies)+len(edits.Groups) > 0 {
		proxies, err := prepareOutboundRows(cfg, "proxies", "edits.proxies", edits.Proxies, view)
		if err != nil {
			return err
		}
		groups, err := prepareOutboundRows(cfg, "proxy-groups", "edits.groups", edits.Groups, view)
		if err != nil {
			return err
		}
		if len(edits.Proxies) != 0 {
			replaceOutboundEntries(cfg, "proxies", proxies.rows)
		}
		if len(edits.Groups) != 0 {
			replaceOutboundEntries(cfg, "proxy-groups", groups.rows)
		}
		if view != nil {
			view.Proxies, view.ProxyEditorRows = proxies.rows, proxies.editor
			view.Groups, view.GroupEditorRows = groups.rows, groups.editor
			view.GroupMemberNames = outboundMemberNames(proxies.rows, groups.rows)
		}
	}
	if view != nil || edits.Rules.Count() > 0 {
		return applyRuleEdits(cfg, edits.Rules, view)
	}
	return nil
}

type outboundRows struct {
	rows   []OutboundRow
	editor []OutboundRow
}

func prepareOutboundRows(cfg map[string]any, key, editKey string, edits []OutboundEdit, view *ConfigEditView) (outboundRows, error) {
	list, err := configEntries(cfg, key)
	if err != nil {
		return outboundRows{}, err
	}
	indexes, err := indexOutboundEdits(editKey, edits)
	if err != nil {
		return outboundRows{}, err
	}
	result := outboundRows{rows: make([]OutboundRow, 0, len(list))}
	seen := make(map[string]bool, len(edits))
	hasRemoved := false
	for i, item := range list {
		fields, ok := item.(map[string]any)
		name, named := fields["name"].(string)
		if !ok || !named {
			return outboundRows{}, invalidEntryError(key, i)
		}
		row := OutboundRow{Name: name, Fields: fields, Source: view.source(key)}
		index, edited := indexes[name]
		if !edited {
			result.rows = append(result.rows, row)
			continue
		}
		seen[name] = true
		if edits[index].Action == OutboundAdd {
			return outboundRows{}, diag.New("diagnostic.edits.outboundCollision", "%s.name conflicts with an outbound in the current configuration", editPath(editKey, index))
		}
		if view != nil {
			row.Removed, hasRemoved = true, true
			result.rows = append(result.rows, row)
		}
	}
	var leading []OutboundRow
	for i, edit := range edits {
		if edit.Action == OutboundAdd {
			fields := make(map[string]any, len(edit.Fields)+1)
			mergeMapping(fields, edit.Fields)
			fields["name"] = edit.Name
			row := OutboundRow{Name: edit.Name, Fields: fields, Source: EditSourceCustom, Prepend: edit.Prepend}
			if edit.Prepend {
				leading = append(leading, row)
			} else {
				result.rows = append(result.rows, row)
			}
		} else if !seen[edit.Name] {
			view.notice(editPath(editKey, i)+".name", "diagnostic.edits.targetMissing", "Edit skipped because its target is absent from the current configuration.")
		}
	}
	result.rows = append(leading, result.rows...)
	if view != nil {
		result.editor = result.rows
		if hasRemoved {
			// Only active outbounds can be materialized, validated as references,
			// or offered as candidates. Keep source positions for the editor.
			result.rows = slices.DeleteFunc(slices.Clone(result.rows), func(row OutboundRow) bool { return row.Removed })
		}
	}
	return result, nil
}

func indexOutboundEdits(path string, edits []OutboundEdit) (map[string]int, error) {
	indexes := make(map[string]int, len(edits))
	for i, edit := range edits {
		entry := editPath(path, i)
		if err := validateOutboundEdit(entry, edit); err != nil {
			return nil, err
		}
		if _, duplicate := indexes[edit.Name]; duplicate {
			return nil, diag.New("diagnostic.edits.outboundDuplicate", "%s.name duplicates another outbound edit target", entry)
		}
		indexes[edit.Name] = i
	}
	return indexes, nil
}

func validateOutboundEdit(path string, edit OutboundEdit) error {
	if err := validateOutboundOperation(path, edit); err != nil {
		return err
	}
	if !ValidEditLine(edit.Name) {
		return diag.New("diagnostic.edits.outboundName", "%s.name requires a nonempty outbound name without control characters", path)
	}
	if edit.Action == OutboundAdd {
		if name, set := edit.Fields["name"]; set {
			if value, ok := name.(string); !ok || value != edit.Name {
				return diag.New("diagnostic.edits.outboundNewName", "%s.fields.name conflicts with the added name", path)
			}
		}
		kind, _ := edit.Fields["type"].(string)
		if strings.TrimSpace(kind) == "" {
			return diag.New("diagnostic.edits.outboundType", "%s.fields.type requires a nonempty outbound type", path)
		}
	}
	return nil
}

func validateOutboundOperation(path string, edit OutboundEdit) error {
	switch edit.Action {
	case OutboundAdd:
		return nil
	case OutboundRemove:
		if edit.Prepend || len(edit.Fields) != 0 {
			return invalidConfigEditsEncoding()
		}
		return nil
	default:
		return diag.New("diagnostic.edits.outboundAction", "%s.action must be add or remove", path)
	}
}

func outboundMemberNames(proxies, groups []OutboundRow) []string {
	names := make(map[string]bool, len(proxies)+len(groups)+len(builtinOutbounds))
	for name := range builtinOutbounds {
		names[name] = true
	}
	for _, rows := range [][]OutboundRow{proxies, groups} {
		for _, row := range rows {
			names[row.Name] = true
		}
	}
	return slices.Sorted(maps.Keys(names))
}

func replaceOutboundEntries(cfg map[string]any, key string, rows []OutboundRow) {
	if len(rows) == 0 && cfg[key] == nil {
		return
	}
	entries := make([]any, len(rows))
	for i, row := range rows {
		entries[i] = row.Fields
	}
	if !reflect.DeepEqual(cfg[key], entries) {
		cfg[key] = entries
	}
}
