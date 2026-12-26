package document

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"fmt"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/mihomo"
)

func TestRuleDiffReportsOnlySeparatedAdditionsFromBuiltConfig(t *testing.T) {
	var source strings.Builder
	source.WriteString("rules:\n")
	rules := make([]string, 20)
	for i := range rules {
		rules[i] = fmt.Sprintf("DOMAIN,rule-%02d.invalid,DIRECT", i)
		fmt.Fprintf(&source, "  - %s\n", rules[i])
	}
	head, tail := "DOMAIN,before.invalid,DIRECT", "DOMAIN,after.invalid,DIRECT"
	before := []byte(source.String())
	after, err := mihomo.Build(mihomo.BuildOptions{
		Base: before, Controller: "127.0.0.1:19797", Secret: "fixture-only", MixedPort: 17890,
		Edits: mihomo.ConfigEdits{Rules: mihomo.RuleEdits{Prepend: []string{head}, Append: []string{tail}}},
	})
	testutil.NoError(t, err)
	var built struct{ Rules []string }
	wantRules := append(append([]string{head}, rules...), tail)
	if err := yaml.Unmarshal(after, &built); err != nil || !slices.Equal(built.Rules, wantRules) {
		t.Fatalf("build changed original rules: %v (%v)", built.Rules, err)
	}
	comparison := Compare(before, after)
	compact, _ := comparison.Compact("unchanged", "rule diff limit")
	raw := comparison.Raw("unchanged", "rule diff limit")
	want := "@@ rules @@\n+   - " + head + "\n+   - " + tail + "\n"
	for name, text := range map[string]string{"compact": compact, "raw": raw} {
		if !strings.Contains(text, want) || strings.Contains(text, "DOMAIN,rule-") {
			t.Fatalf("%s misreported edits to unchanged rules:\n%s", name, text)
		}
	}
}

func TestRuleSequenceAlignment(t *testing.T) {
	for _, tc := range []struct {
		label, before, after, removed, added string
	}{
		{"separated removals", "ABCDE", "BCD", "AE", ""},
		{"same duplicated value added twice", "ABA", "AAABBA", "", "AAB"},
		{"two occurrences removed", "XXAXXB", "XAXB", "XX", ""},
		{"mixed with repeats", "ADDOBC", "NADBCY", "DO", "NY"},
		{"true reorder", "ABC", "CAB", "C", "C"},
		{"replace all", "AB", "XY", "AB", "XY"},
		{"replace differently sized span", "ABC", "XABCY", "", "XY"},
		{"unchanged", "AA", "AA", "", ""},
	} {
		t.Run(tc.label, func(t *testing.T) {
			removed, added, ok := alignRules(strings.Split(tc.before, ""), strings.Split(tc.after, ""))
			if !ok || strings.Join(removed, "") != tc.removed || strings.Join(added, "") != tc.added {
				t.Fatalf("aligned=%v removed=%v added=%v; want %q and %q", ok, removed, added, tc.removed, tc.added)
			}
		})
	}
}

func TestRuleAlignmentIsMinimalWithRepeatedValues(t *testing.T) {
	// Exhaustively compare the bounded search against a small, independent
	// textbook LCS. Repeats expose ambiguity and diagonal boundary mistakes.
	lists := [][]string{nil}
	for length := 1; length <= 5; length++ {
		for pattern := 0; pattern < 1<<length; pattern++ {
			items := make([]string, length)
			for i := range items {
				items[i] = []string{"a", "b"}[pattern>>i&1]
			}
			lists = append(lists, items)
		}
	}
	for _, before := range lists {
		for _, after := range lists {
			var lcs [6][6]int
			for i, old := range before {
				for j, next := range after {
					if old == next {
						lcs[i+1][j+1] = lcs[i][j] + 1
					} else {
						lcs[i+1][j+1] = max(lcs[i+1][j], lcs[i][j+1])
					}
				}
			}
			kept := lcs[len(before)][len(after)]
			removed, added, ok := alignRules(before, after)
			if !ok || len(removed) != len(before)-kept || len(added) != len(after)-kept {
				t.Fatalf("%v → %v: removed=%v added=%v aligned=%v; keep %d rules", before, after, removed, added, ok, kept)
			}
		}
	}
}

func TestLongRuleDiffUsesLinearPathsAndLimitsDivergence(t *testing.T) {
	before := make([]string, 30_000)
	for i := range before {
		before[i] = fmt.Sprintf("rule-%d", i)
	}
	inserted := slices.Insert(slices.Clone(before), 1, "first", "second")
	inserted = append(inserted, "last")
	deleted, added, ok := alignRules(before, inserted)
	if !ok || len(deleted) != 0 || !slices.Equal(added, []string{"first", "second", "last"}) {
		t.Fatal("large pure insertion did not preserve unchanged rules")
	}
	deleted, added, ok = alignRules(inserted, before)
	if !ok || len(added) != 0 || !slices.Equal(deleted, []string{"first", "second", "last"}) {
		t.Fatal("large pure deletion did not preserve unchanged rules")
	}
	changed := slices.Clone(before)
	changed[0], changed[len(changed)-1] = "first", "last"
	deleted, added, ok = alignRules(before, changed)
	if !ok || !slices.Equal(deleted, []string{before[0], before[len(before)-1]}) ||
		!slices.Equal(added, []string{"first", "last"}) {
		t.Fatal("sparse mixed edits in a long list need to align within budget")
	}

	disjointA := slices.Repeat([]string{"X"}, ruleDiffMaxDistance)
	disjointB := slices.Repeat([]string{"Y"}, ruleDiffMaxDistance)
	a := []byte(yamlDocument(map[string]any{"rules": disjointA, "x": 1}))
	b := []byte(yamlDocument(map[string]any{"rules": disjointB, "x": 2}))
	const fallback = "rules not aligned"
	comparison := Compare(a, b)
	compact, replacements := comparison.Compact("unchanged", fallback)
	if want := "@@ rules @@\n  " + fallback + "\n~ x: 1 → 2\n"; compact != want {
		t.Fatalf("large unmatched lists must have an honest hint, not fake edits: %q", compact)
	}
	if got := replacements[2]; got != (Replacement{5, 6, 11}) {
		t.Fatalf("rule fallback shifted the next scalar's replacement styles: %+v", got)
	}
	raw := comparison.Raw("unchanged", fallback)
	if want := "@@ rules @@\n  " + fallback + "\n@@ x @@\n- x: 1\n+ x: 2\n"; raw != want {
		t.Fatalf("expanded raw diff fabricated rule edits or changed another field: %q", raw)
	}
}

func TestRuleDiffDoesNotRealignOtherCollections(t *testing.T) {
	before := []byte("items: [A, B]\nnested: {rules: [A, B]}\nrules: [A, B]\nx: 1\n")
	after := []byte("items: [X, A, B, Y]\nnested: {rules: [X, A, B, Y]}\nrules: [X, A, B, Y]\nx: 2\n")
	compact, replacements := Compare(before, after).Compact("unchanged", "rule limit")
	const legacy = "-   - A\n-   - B\n+   - X\n+   - A\n+   - B\n+   - \"Y\"\n"
	want := "@@ items @@\n" + legacy + "@@ nested.rules @@\n" + legacy + "@@ rules @@\n+   - X\n+   - \"Y\"\n~ x: 1 → 2\n"
	if compact != want || len(replacements) != 1 || replacements[17].oldStart != 5 {
		t.Fatalf("unexpected field diff or replacement style offsets: %q %+v", compact, replacements)
	}
}
