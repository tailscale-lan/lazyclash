package document

import (
	"bytes"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type Comparison struct {
	before, after map[string]any
}

func Compare(source, effective []byte) Comparison {
	before, err := mihomo.ConfigDiffFields(source)
	if err != nil {
		return Comparison{}
	}
	after, err := mihomo.ConfigDiffFields(effective)
	if err != nil {
		return Comparison{}
	}
	return Comparison{before, after}
}

// Compare canonical YAML by top-level field. This omits pure formatting
// changes and keeps changed sections readable when large lists share edges.
func (diff Comparison) Raw(empty, ruleLimitNotice string) string {
	before, after := diff.before, diff.after
	if before == nil {
		return ""
	}
	var out strings.Builder
	for _, key := range diffKeys(before, after) {
		if key == "rules" {
			if _, handled := appendRuleDiff(&out, before[key], after[key], ruleLimitNotice); handled {
				continue
			}
		}
		appendHunk(&out, key, diffField(before, key), diffField(after, key))
	}
	if out.Len() == 0 {
		return empty
	}
	return out.String()
}

func diffKeys(before, after map[string]any) []string {
	keys := make(map[string]any, len(before)+len(after))
	maps.Copy(keys, before)
	maps.Copy(keys, after)
	return slices.Sorted(maps.Keys(keys))
}

func appendHunk(out *strings.Builder, path string, left, right []string) int {
	if slices.Equal(left, right) {
		return 0
	}
	for len(left) != 0 && len(right) != 0 && left[0] == right[0] {
		left, right = left[1:], right[1:]
	}
	for len(left) != 0 && len(right) != 0 && left[len(left)-1] == right[len(right)-1] {
		left, right = left[:len(left)-1], right[:len(right)-1]
	}
	out.WriteString("@@ " + path + " @@\n")
	for _, line := range left {
		out.WriteString("- " + line + "\n")
	}
	for _, line := range right {
		out.WriteString("+ " + line + "\n")
	}
	return 1 + len(left) + len(right)
}

func diffField(cfg map[string]any, key string) []string {
	if value, ok := cfg[key]; ok {
		return strings.Split(yamlDocument(map[string]any{key: value}), "\n")
	}
	return nil
}

// Only a replacement needs per-value styling. These offsets locate the two
// values even when a quoted YAML value contains the display arrow itself.
type Replacement struct {
	oldStart, arrowStart, newStart int
}

type diffPreview struct {
	out             strings.Builder
	count           int
	replacements    map[int]Replacement
	ruleLimitNotice string
}

func (diff Comparison) Compact(empty, ruleLimitNotice string) (string, map[int]Replacement) {
	if diff.before == nil {
		return "", nil
	}
	preview := diffPreview{replacements: make(map[int]Replacement), ruleLimitNotice: ruleLimitNotice}
	preview.mapping("", diff.before, diff.after)
	if preview.out.Len() == 0 {
		return empty, nil
	}
	return preview.out.String(), preview.replacements
}

func (p *diffPreview) mapping(prefix string, before, after map[string]any) {
	p.fields(prefix, before, after, diffKeys(before, after))
}

func (p *diffPreview) fields(prefix string, before, after map[string]any, keys []string) {
	for _, key := range keys {
		left, hadLeft := before[key]
		right, hadRight := after[key]
		if hadLeft && hadRight && reflect.DeepEqual(left, right) {
			continue
		}
		if prefix == "" && key == "rules" {
			if count, handled := appendRuleDiff(&p.out, left, right, p.ruleLimitNotice); handled {
				p.count += count
				continue
			}
		}
		path := prefix + diffKey(key)
		if names, old, next := mihomo.MatchDNSPolicyFields(left, right); names != nil {
			p.fields(path+".", old, next, names)
			continue
		}
		leftMap, leftIsMap := left.(map[string]any)
		rightMap, rightIsMap := right.(map[string]any)
		if (leftIsMap || !hadLeft) && (rightIsMap || !hadRight) && len(leftMap)+len(rightMap) > 0 {
			p.mapping(path+".", leftMap, rightMap)
			continue
		}
		oldValue, leftScalar := previewAtom(left)
		newValue, rightScalar := previewAtom(right)
		if leftScalar && rightScalar {
			p.scalar(path, oldValue, newValue, hadLeft, hadRight)
			continue
		}
		p.count += appendHunk(&p.out, path, diffField(before, key), diffField(after, key))
	}
}

func diffKey(key string) string {
	// Quote dotted keys individually, so "dns.listen" and dns.listen are
	// visibly different. Also quote keys unsuitable for a bare YAML token.
	if key == "" || yamlDocument(key) != key || strings.ContainsFunc(key, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_'
	}) {
		return strconv.Quote(key)
	}
	return key
}

func previewAtom(value any) (string, bool) {
	// In addition to YAML scalars, an empty collection fits on one line.
	switch value := value.(type) {
	case string:
		if !utf8.ValidString(value) || strings.ContainsRune(value, '→') || strings.ContainsFunc(value, func(r rune) bool {
			return !strconv.IsPrint(r)
		}) {
			return strconv.Quote(value), true
		}
	case nil, bool, int, int64, uint64, float64, time.Time:
	case []any:
		return "[]", len(value) == 0
	case map[string]any:
		return "{}", len(value) == 0
	case map[any]any:
		return "{}", len(value) == 0
	default:
		return "", false
	}
	return yamlDocument(value), true
}

func (p *diffPreview) scalar(path, before, after string, hadLeft, hadRight bool) {
	label := path + ": "
	switch {
	case !hadLeft:
		p.out.WriteString("+ " + label + after + "\n")
	case !hadRight:
		p.out.WriteString("- " + label + before + "\n")
	case before == after:
		return
	default:
		const arrow = " → "
		prefix := "~ " + label
		arrowStart := len(prefix) + len(before)
		p.replacements[p.count] = Replacement{len(prefix), arrowStart, arrowStart + len(arrow)}
		p.out.WriteString(prefix + before + arrow + after + "\n")
	}
	p.count++
}

func styleDiff(lines []string) []string {
	return styleCustomizationDiffOn(lines, theme.ModalBackground)
}

func styleCustomizationDiffOn(lines []string, surface string) []string {
	styled := make([]string, len(lines))
	for i, line := range lines {
		ink := theme.Foreground
		if strings.HasPrefix(line, "+ ") {
			ink = theme.Success
		} else if strings.HasPrefix(line, "- ") {
			ink = theme.Error
		}
		styled[i] = theme.Render(line, ink, surface, false)
	}
	return styled
}

func StyleCompactDiff(lines []string, replacements map[int]Replacement) []string {
	const surface = theme.GridCardBackground
	// All + and - rows, including single fields and list items, use the
	// same whole-line colors. Override just the values in a ~ row.
	styled := styleCustomizationDiffOn(lines, surface)
	for row, replacement := range replacements {
		if row >= len(lines) || replacement.oldStart >= len(lines[row]) {
			continue
		}
		line := lines[row]
		arrowStart, newStart := min(replacement.arrowStart, len(line)), min(replacement.newStart, len(line))
		styled[row] = theme.Render(line[:replacement.oldStart], theme.Foreground, surface, false) +
			theme.Render(line[replacement.oldStart:arrowStart], theme.Error, surface, false) +
			theme.Render(line[arrowStart:newStart], theme.Foreground, surface, false) +
			theme.Render(line[newStart:], theme.Success, surface, false)
	}
	return styled
}

func yamlDocument(value any) string {
	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(2)
	if err := encoder.Encode(value); err != nil {
		return ""
	}
	return strings.TrimSuffix(buf.String(), "\n")
}
