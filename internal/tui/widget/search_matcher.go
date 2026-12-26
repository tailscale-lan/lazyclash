package widget

import (
	"regexp"
	"strings"
)

// MatchOptions is comparable so page caches can include every matching mode.
type MatchOptions struct {
	CaseSensitive, WholeWord, Regex bool
}

func (o *MatchOptions) Toggle(prefix, id string) bool {
	switch id {
	case prefix + ".case":
		o.CaseSensitive = !o.CaseSensitive
	case prefix + ".word":
		o.WholeWord = !o.WholeWord
	case prefix + ".regex":
		o.Regex = !o.Regex
	default:
		return false
	}
	return true
}

func (o MatchOptions) Matcher(query string) (func(string) bool, error) {
	pattern := strings.TrimSpace(query)
	if pattern == "" {
		return func(string) bool { return true }, nil
	}
	if !o.Regex {
		pattern = regexp.QuoteMeta(pattern)
	}
	if o.WholeWord {
		// Boundaries belong to the expression so alternatives can satisfy them:
		// a|ab must still match the complete word "ab". Go's \b is ASCII-only.
		pattern = `(?:^|[^\p{L}\p{N}_])(?:` + pattern + `)(?:$|[^\p{L}\p{N}_])`
	}
	if !o.CaseSensitive {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	return re.MatchString, nil
}
