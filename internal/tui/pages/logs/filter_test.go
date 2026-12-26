package logs

import (
	"reflect"
	"testing"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func TestLogsSearchModesCombineWithLevelAndUnicodeWords(t *testing.T) {
	entries := []controller.LogEntry{
		{Level: "info", Message: "Alpha.example"},
		{Level: "info", Message: "alpha.example"},
		{Level: "info", Message: "alphabet.example"},
		{Level: "warning", Message: "中文.example"},
		{Level: "warning", Message: "前中文.example"},
		{Level: "warning", Message: "中文后.example"},
		{Level: "warning", Message: "中文_1.example"},
		{Level: "warning", Message: "🚀中文.example"},
		{Level: "error", Message: "a.b"},
		{Level: "error", Message: "axb"},
		{Level: "fatal", Message: "ab"},
	}
	for _, test := range []struct {
		name, query              string
		matchCase, word, regular bool
		level                    int
		want                     []int
	}{
		{name: "default ignores case", query: "ALPHA", want: []int{0, 1, 2}},
		{name: "match case", query: "Alpha", matchCase: true, want: []int{0}},
		{name: "whole ASCII word", query: "alpha", word: true, want: []int{0, 1}},
		{name: "whole Unicode word", query: "中文", word: true, want: []int{3, 7}},
		{name: "literal punctuation", query: "a.b", want: []int{8}},
		{name: "regular expression", query: "a.b$", regular: true, want: []int{8, 9}},
		{name: "regular match case", query: "Alpha\\.", matchCase: true, regular: true, want: []int{0}},
		{name: "regular whole word alternatives", query: "a|ab", word: true, regular: true, want: []int{8, 10}},
		{name: "regular Unicode whole word", query: "中[文]", word: true, regular: true, want: []int{3, 7}},
		{name: "raw level remains searchable", query: "^warning ", regular: true, want: []int{3, 4, 5, 6, 7}},
		{name: "displayed warning is a word", query: "WARN", word: true, want: []int{3, 4, 5, 6, 7}},
		{name: "displayed case matches", query: "INFO Alpha", matchCase: true, want: []int{0}},
		{name: "raw literal remains searchable", query: "warning", word: true, want: []int{3, 4, 5, 6, 7}},
		{name: "expression sees only raw level", query: "^WARN\\s", regular: true},
		{name: "level and expression intersect", query: "^warning ", level: 1, regular: true},
		{name: "warning alias level", query: "中文", level: 2, word: true, want: []int{3, 7}},
		{name: "fatal belongs to error level", query: "ab", level: 3, word: true, want: []int{10}},
		{name: "blank query keeps level filter", query: " ", level: 3, regular: true, want: []int{8, 9, 10}},
	} {
		t.Run(test.name, func(t *testing.T) {
			m := New(i18n.Localizer{})
			m.entries = entries
			m.search.SetValue(test.query)
			m.caseSensitive, m.wholeWord, m.regex, m.level = test.matchCase, test.word, test.regular, test.level
			match, err := m.matcher()
			if err != nil {
				t.Fatalf("valid search failed: %v", err)
			}
			var got []int
			for index, entry := range entries {
				if match(entry) {
					got = append(got, index)
				}
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("query %q level=%d returned %v; want %v", test.query, test.level, got, test.want)
			}
			if len(m.entries) != len(entries) {
				t.Fatal("local search changed retained events")
			}
		})
	}
}

func TestDisplayedErrorLevelsRemainSearchable(t *testing.T) {
	for _, raw := range []string{"warn", "warning", "error", "fatal", "panic"} {
		m := New(i18n.Localizer{})
		display, _ := logLevel(raw)
		m.search.SetValue(display)
		m.wholeWord, m.caseSensitive = true, true
		match, err := m.matcher()
		if err != nil || !match(controller.LogEntry{Level: raw, Message: "event"}) {
			t.Errorf("cannot find %q as displayed level %q: %v", raw, display, err)
		}
	}
}
