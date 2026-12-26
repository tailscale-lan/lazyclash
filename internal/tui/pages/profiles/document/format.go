package document

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/textarea"
	"github.com/goccy/go-yaml/lexer"
	"github.com/goccy/go-yaml/token"
	"gopkg.in/yaml.v3"
)

const (
	formatLimit    = 512 << 10
	formatDepth    = 128
	FormatInvalid  = "yaml_editor.format_invalid"
	FormatUnsafe   = "yaml_editor.format_unsafe"
	formatTooLarge = "yaml_editor.format_limit"
)

type formatUndo struct {
	original string
	caret    textarea.Position
}

func (e *Editor) Format() (bool, string) {
	before := e.Value()
	after, failure := FormatYAML(before)
	if failure != "" || before == after {
		return false, failure
	}
	caret := textarea.Position{Row: e.Line(), Col: e.Column()}
	row := min(caret.Row, strings.Count(after, "\n"))
	beforeIndent, afterIndent := yamlLineIndent(before, caret.Row), yamlLineIndent(after, row)
	col := caret.Col
	if col >= beforeIndent {
		col += afterIndent - beforeIndent
	}
	e.SetValue(after)
	e.moveFormatCaret(after, row, col)
	e.formatUndo = &formatUndo{original: before, caret: caret}
	return true, ""
}

func yamlLineIndent(text string, row int) int {
	for range row {
		_, text, _ = strings.Cut(text, "\n")
	}
	return len(text) - len(strings.TrimLeft(text, " "))
}

// The textarea exposes logical position lookup but does not expose a row
// setter. Find the rendered start of the desired logical line, independent
// of wraps, without walking and repainting each intervening row.
func (e *Editor) moveFormatCaret(value string, row, col int) {
	top := e.ScrollYOffset()
	displayRow := sort.Search(len(value)+e.LineCount(), func(y int) bool {
		return e.PositionAt(0, y-top).Row >= row
	})
	e.BeginSelection(0, displayRow-top)
	e.EndSelection()
	e.SetCursorColumn(col)
	e.SetHeight(e.Height())
}

func FormatYAML(source string) (string, string) {
	if len(source) > formatLimit {
		return source, formatTooLarge
	}
	decoder := yaml.NewDecoder(strings.NewReader(source))
	var before, extra yaml.Node
	if err := decoder.Decode(&before); err != nil {
		if errors.Is(err, io.EOF) {
			return source, "" // Preserve empty, blank or comments-only drafts verbatim.
		}
		return source, FormatInvalid
	}
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return source, FormatInvalid
		}
		return source, FormatUnsafe
	}

	// yaml.Node omits stream markers and directives. Refuse these rather
	// than silently discarding an explicit part of the source document.
	for line := range strings.SplitSeq(source, "\n") {
		if strings.HasPrefix(line, "%") ||
			((strings.HasPrefix(line, "---") || strings.HasPrefix(line, "...")) &&
				(len(line) == 3 || line[3] == ' ' || line[3] == '\t')) {
			return source, FormatUnsafe
		}
	}
	if failure := checkYAMLFormatTree(&before, 0); failure != "" {
		return source, failure
	}

	var output bytes.Buffer
	encoder := yaml.NewEncoder(&output)
	encoder.SetIndent(2)
	if err := encoder.Encode(&before); err != nil {
		return source, FormatUnsafe
	}
	if err := encoder.Close(); err != nil {
		return source, FormatUnsafe
	}
	if output.Len() > formatLimit || bytes.Count(output.Bytes(), []byte{'\n'}) >= MaxLines {
		return source, formatTooLarge
	}

	formatted := output.String()
	// Match the textarea's supported character repertoire: its paste
	// sanitizer otherwise silently drops control characters and U+FFFD.
	for _, char := range formatted {
		if char == utf8.RuneError || (char != '\n' && unicode.IsControl(char)) {
			return source, FormatUnsafe
		}
	}
	var after yaml.Node
	if err := yaml.Unmarshal(output.Bytes(), &after); err != nil || !sameYAMLFormatTree(&before, &after) {
		return source, FormatUnsafe
	}
	// Nodes alone cannot detect comments the parser dropped on the first
	// decode (e.g. a comment after a map key with an empty collection). Use the same raw
	// lexer as syntax highlighting to compare comment text and order.
	if strings.Count(source, "#") != strings.Count(formatted, "#") ||
		(strings.Contains(source, "#") && !slices.Equal(yamlFormatComments(source), yamlFormatComments(formatted))) {
		return source, FormatUnsafe
	}
	return formatted, ""
}

func yamlFormatComments(source string) []string {
	var comments []string
	for _, t := range lexer.Tokenize(source) {
		if t.Type == token.CommentType {
			comments = append(comments, t.Value)
		}
	}
	return comments
}

func checkYAMLFormatTree(node *yaml.Node, depth int) string {
	if depth > formatDepth {
		return formatTooLarge
	}
	if node.Kind == yaml.MappingNode {
		type key struct{ tag, value string }
		seen := make(map[key]bool, len(node.Content)/2)
		for i := 0; i < len(node.Content); i += 2 {
			entry := node.Content[i]
			if entry.Kind != yaml.ScalarNode {
				continue
			}
			k := key{entry.Tag, entry.Value}
			if seen[k] {
				return FormatInvalid
			}
			seen[k] = true
		}
	}
	for _, child := range node.Content {
		if failure := checkYAMLFormatTree(child, depth+1); failure != "" {
			return failure
		}
	}
	return ""
}

// Compare the representations in order, not decoded maps. This preserves
// scalar spelling and tags (including explicit styles), ordered keys/lists,
// alias names and the exact comments associated with each node.
func sameYAMLFormatTree(a, b *yaml.Node) bool {
	if a.Kind != b.Kind || a.Tag != b.Tag || a.Value != b.Value || a.Style != b.Style ||
		a.Anchor != b.Anchor || a.HeadComment != b.HeadComment || a.LineComment != b.LineComment ||
		a.FootComment != b.FootComment || len(a.Content) != len(b.Content) {
		return false
	}
	if (a.Alias == nil) != (b.Alias == nil) || (a.Alias != nil && a.Alias.Anchor != b.Alias.Anchor) {
		return false
	}
	for i, item := range a.Content {
		if !sameYAMLFormatTree(item, b.Content[i]) {
			return false
		}
	}
	return true
}
