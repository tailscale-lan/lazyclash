package tui

import (
	"fmt"
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/testutil"
	"github.com/nelvko/lazyclash/internal/tui/pages/rules"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
)

// The same text in a host and a rule payload must obey the same search
// options. Rule indexes intentionally differ from source positions.
func TestListSearchModes(t *testing.T) {
	hosts := []string{"Alpha.example", "alpha.example", "alphabet.example", "中文.example", "前中文.example", "中文后.example", "中文_1.example", "🚀中文.example", "a.b", "axb", "ab"}
	indexes := []int{8, 2, 6, 3, 4, 5, 7, 9, 10, 11, 12}
	lang := i18n.New(i18n.English)
	c, r := connections.New(lang), rules.New(lang)
	r.Received, r.Snapshot.State = true, "ready"
	var entries []controller.Connection
	for i, host := range hosts {
		entries = append(entries, fixtureConnection(fmt.Sprint("row-", i), host, i))
		r.Snapshot.Rules = append(r.Snapshot.Rules, controller.Rule{Index: indexes[i], Type: "Domain", Payload: host, Proxy: "PROXY", Size: -1})
	}
	rows := r.Snapshot.Rules
	rows[0].Type, rows[1].Proxy, rows[2].Proxy = "DomainSuffix", "DIRECT", "REJECT"
	for _, test := range []struct {
		name, query              string
		matchCase, word, regular bool
		want                     []int
	}{
		{name: "default ignores case", query: "ALPHA", want: []int{0, 1, 2}},
		{name: "match case", query: "Alpha", matchCase: true, want: []int{0}},
		{name: "whole ASCII word", query: "alpha", word: true, want: []int{0, 1}},
		{name: "whole Unicode word", query: "中文", word: true, want: []int{3, 7}},
		{name: "literal punctuation", query: "a.b", want: []int{8}},
		{name: "regular expression", query: "a.b$", regular: true, want: []int{8, 9}},
		{name: "field anchors", query: `^alpha\.example$`, regular: true, want: []int{0, 1}},
		{name: "regular match case", query: `^Alpha\.`, matchCase: true, regular: true, want: []int{0}},
		{name: "whole word alternatives", query: "a|ab", word: true, regular: true, want: []int{8, 10}},
		{name: "regular Unicode word", query: "中[文]", word: true, regular: true, want: []int{3, 7}},
		{name: "blank query ignores matching modes", query: "  ", matchCase: true, word: true, regular: true, want: []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10}},

		{name: "anchored expression", query: "^a.b$", regular: true, want: []int{8, 9}},
		{name: "regular whole word", query: "alph[a]", word: true, regular: true, want: []int{0, 1}},
	} {
		t.Run(test.name, func(t *testing.T) {
			c.Search.SetValue(test.query)
			r.Search.SetValue(test.query)
			c.CaseSensitive, c.WholeWord, c.Regex = test.matchCase, test.word, test.regular
			r.MatchOptions = c.MatchOptions
			match, err := c.Filter().Matcher()
			testutil.NoError(t, err)
			var got []int
			for i, entry := range entries {
				if match(entry) {
					got = append(got, i)
				}
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("connections %q: got %v want %v", test.query, got, test.want)
			}
			list := r.List(false)
			testutil.NoError(t, list.MatchErr)
			var ruleIDs, wantIDs []int
			for _, row := range list.Rows {
				ruleIDs = append(ruleIDs, row.Index)
			}
			for _, pos := range test.want {
				wantIDs = append(wantIDs, indexes[pos])
			}
			if !slices.Equal(ruleIDs, wantIDs) {
				t.Errorf("rules %q: got %v want %v", test.query, ruleIDs, wantIDs)
			}
		})
	}
}
