package overrides

import (
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	ListID    = "customization.list"
	rowPrefix = "customization.row."
)

func RowID(index int) string { return rowPrefix + strconv.Itoa(index) }

func RowIndex(id string) (int, bool) {
	raw, ok := strings.CutPrefix(id, rowPrefix)
	if !ok {
		return 0, false
	}
	index, err := strconv.Atoi(raw)
	return index, err == nil && index >= 0
}

// RowActions distinguishes rule rows from proxy and group rows, even when
// their filtered lists have the same selected index.
type RowActions string

const (
	RuleActions     RowActions = "customization.rule."
	OutboundActions RowActions = "customization.outbound."
)

func (a RowActions) ID(action string, index int) string {
	return string(a) + action + "." + strconv.Itoa(index)
}

func (a RowActions) Parse(id string) (action string, index int, ok bool) {
	raw, found := strings.CutPrefix(id, string(a))
	if a == "" || !found {
		return "", 0, false
	}
	action, rawIndex, found := strings.Cut(raw, ".")
	if !found || (action != "remove" && action != "restore" && action != "relocate") {
		return "", 0, false
	}
	index, err := strconv.Atoi(rawIndex)
	return action, index, err == nil && index >= 0
}

// appendFocus adds visible buttons for the selected row only. Arrow keys
// still navigate between rows and Tab steps through the row's actions.
func (a RowActions) appendFocus(ids []string, targets []layout.Region, selected int) []string {
	if a == "" {
		return ids
	}
	for _, hit := range targets {
		if _, index, ok := a.Parse(hit.ID); ok && index == selected {
			ids = append(ids, hit.ID)
		}
	}
	return ids
}

// drawScrollbar paints the reserved cell after each line, including the gaps
// between entries. The scroll range counts filtered entries.
func drawScrollbar(lines []string, rowWidth, top, visible, total int) {
	if rowWidth < 1 {
		return
	}
	for i, cell := range widget.Scrollbar(len(lines), top, visible, total, theme.ModalBackground) {
		lines[i] = layout.Pad(lines[i], rowWidth) + cell
	}
}

func RuleColumns(raw, fallback string) (title, detail, policy string) {
	raw = layout.Clean(raw)
	parts := strings.SplitN(raw, ",", 4)
	kind := strings.TrimSpace(parts[0])
	if kind == "MATCH" && len(parts) == 2 && strings.TrimSpace(parts[1]) != "" {
		return fallback, kind, strings.TrimSpace(parts[1])
	}
	if len(parts) < 3 || !simpleRuleType(kind) || strings.TrimSpace(parts[1]) == "" || strings.TrimSpace(parts[2]) == "" {
		return raw, kind, ""
	}
	if len(parts) == 4 {
		if strings.HasSuffix(kind, "-REGEX") {
			return raw, kind, "" // The extra comma may belong to the expression.
		}
		kind += "  ·  " + strings.TrimSpace(parts[3])
	}
	return strings.TrimSpace(parts[1]), kind, strings.TrimSpace(parts[2])
}

func OutboundNames(value any) []string {
	switch values := value.(type) {
	case []string:
		return values
	case []any:
		var names []string
		for _, value := range values {
			if name, ok := value.(string); ok {
				names = append(names, name)
			}
		}
		return names
	default:
		return nil
	}
}

// The visual editor can create fewer rule types than Mihomo can read from YAML.
// Only decompose known single-payload types; nested or unknown syntax stays raw.
func simpleRuleType(kind string) bool {
	switch kind {
	case "DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD", "DOMAIN-REGEX", "DOMAIN-WILDCARD", "GEOSITE",
		"GEOIP", "SRC-GEOIP", "IP-ASN", "SRC-IP-ASN", "IP-CIDR", "IP-CIDR6", "SRC-IP-CIDR", "IP-SUFFIX", "SRC-IP-SUFFIX",
		"SRC-PORT", "DST-PORT", "IN-PORT", "DSCP", "NETWORK", "UID", "IN-TYPE", "IN-USER", "IN-NAME", "REMATCH-NAME",
		"PROCESS-NAME", "PROCESS-PATH", "PROCESS-NAME-REGEX", "PROCESS-PATH-REGEX", "PROCESS-NAME-WILDCARD", "PROCESS-PATH-WILDCARD", "RULE-SET":
		return true
	}
	return false
}
