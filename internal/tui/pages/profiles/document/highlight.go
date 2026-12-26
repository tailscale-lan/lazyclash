package document

import (
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/goccy/go-yaml/lexer"
	"github.com/goccy/go-yaml/token"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

var (
	KeyStyle        = ansi.NewStyle().ForegroundColor(lipgloss.Color(theme.Accent)).String()
	yamlString      = ansi.NewStyle().ForegroundColor(lipgloss.Color(theme.Success)).String()
	yamlLiteral     = ansi.NewStyle().ForegroundColor(lipgloss.Color(theme.Warning)).String()
	yamlComment     = ansi.NewStyle().ForegroundColor(lipgloss.Color(theme.Muted)).String()
	yamlDoubleQuote = regexp.MustCompile(`(?s)^[ \t\r\n]*"(?:[^"\\]|\\.)*"`)
)

func yamlTokenStyle(t *token.Token) string {
	if t.NextType() == token.MappingValueType {
		return KeyStyle
	}
	switch t.Type {
	case token.StringType, token.SingleQuoteType, token.DoubleQuoteType, token.FoldedType, token.LiteralType:
		return yamlString
	case token.BoolType, token.NullType, token.IntegerType, token.BinaryIntegerType, token.OctetIntegerType,
		token.HexIntegerType, token.FloatType, token.InfinityType, token.NanType:
		return yamlLiteral
	case token.CommentType:
		return yamlComment
	}
	return ""
}

// Color the original, terminal-safe source without reserializing YAML.
func Highlight(source string) string {
	var out strings.Builder
	out.Grow(len(source))
	rest := source
	for _, t := range lexer.Tokenize(source) {
		length, ok := yamlOriginLength(rest, t)
		if !ok {
			break
		}
		text := rest[:length]
		rest = rest[length:]
		style := yamlTokenStyle(t)
		// Keep incomplete tokens readable while the surrounding YAML stays colored.
		if style == "" || t.Type == token.InvalidType {
			out.WriteString(text)
			continue
		}
		// The viewport can start partway through a multiline scalar. Each
		// line must carry its own style and leave the following line clean.
		for part := range strings.Lines(text) {
			line, newline := strings.CutSuffix(part, "\n")
			if line != "" {
				out.WriteString(style)
				out.WriteString(line)
				out.WriteString(ansi.ResetStyle)
			}
			if newline {
				out.WriteByte('\n')
			}
		}
	}
	out.WriteString(rest) // The last token can leave trailing whitespace.
	return out.String()
}

// The YAML scanner can omit horizontal whitespace, including on blank lines.
// Match its tokens to the original text without changing the editor's content.
func yamlOriginLength(source string, t *token.Token) (int, bool) {
	origin := t.Origin
	if strings.HasPrefix(source, origin) {
		return len(origin), true
	}
	// The scanner recognizes hex escapes but omits their digits from Origin.
	if t.Type == token.DoubleQuoteType {
		if span := yamlDoubleQuote.FindStringIndex(source); span != nil {
			return span[1], true
		}
	}
	sourcePos, originPos := 0, 0
	for sourcePos < len(source) && originPos < len(origin) {
		switch have, want := source[sourcePos], origin[originPos]; {
		case have == want:
			sourcePos++
			originPos++
		case have == ' ' || have == '\t' || have == '\r':
			sourcePos++
		case want == ' ' || want == '\t' || want == '\r':
			originPos++
		default:
			return 0, false
		}
	}
	return sourcePos, strings.Trim(origin[originPos:], " \t\r") == ""
}
