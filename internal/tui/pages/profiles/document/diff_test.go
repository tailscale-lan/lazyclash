package document

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestCustomizationDiffShowsDNSPolicyOrder(t *testing.T) {
	for _, field := range []string{"nameserver-policy", "proxy-server-nameserver-policy"} {
		t.Run(field, func(t *testing.T) {
			before := []byte("dns: {" + field + ": {z.example: 192.0.2.1, a.example: 192.0.2.2}}")
			after := []byte("dns: {" + field + ": {a.example: 192.0.2.2, z.example: 192.0.2.1}}")
			comparison := Compare(before, after)
			compact, changes := comparison.Compact("unchanged", "")
			raw := comparison.Raw("unchanged", "")
			if len(changes) != 0 || !strings.HasPrefix(compact, "@@ dns."+field+" @@\n") || !strings.HasPrefix(raw, "@@ dns @@\n") {
				t.Fatalf("missing policy reorder: compact=%q, raw=%q", compact, raw)
			}
			for _, diff := range []string{compact, raw} {
				lines := strings.Split(strings.TrimSpace(diff), "\n")
				if len(lines) != 5 || !strings.HasPrefix(lines[1], "- ") || !strings.HasPrefix(lines[3], "+ ") ||
					!strings.Contains(lines[1], "z.example: 192.0.2.1") || !strings.Contains(lines[2], "a.example: 192.0.2.2") ||
					!strings.Contains(lines[3], "a.example: 192.0.2.2") || !strings.Contains(lines[4], "z.example: 192.0.2.1") {
					t.Fatalf("policy order missing from diff: %q", diff)
				}
			}
			formatted := []byte("dns:\n  " + field + ":\n    'z.example': 192.0.2.1 # first\n    a.example: 192.0.2.2\n")
			comparison = Compare(before, formatted)
			compact, _ = comparison.Compact("unchanged", "")
			if compact != "unchanged" || comparison.Raw("unchanged", "") != "unchanged" {
				t.Fatal("formatting a policy should not produce a diff")
			}
			updated := []byte(strings.Replace(string(before), "192.0.2.1", "192.0.2.3", 1))
			compact, changes = Compare(before, updated).Compact("unchanged", "")
			if compact != "~ dns."+field+".\"z.example\": 192.0.2.1 → 192.0.2.3\n" || len(changes) != 1 {
				t.Fatalf("value-only policy change lost compact styling: %q", compact)
			}
		})
	}
}

func TestRawCustomizationDiffKeepsPriorityWhenSeveralResolversChange(t *testing.T) {
	before := []byte("dns: {nameserver-policy: {z: first, a: second}}")
	after := []byte("dns: {nameserver-policy: {z: new-first, a: new-second}}")
	diff := Compare(before, after)
	compact, replacements := diff.Compact("unchanged", "")
	if len(replacements) != 2 || compact != "~ dns.nameserver-policy.z: first → new-first\n~ dns.nameserver-policy.a: second → new-second\n" {
		t.Fatalf("expected named replacements: %q", compact)
	}
	want := "@@ dns @@\n-     z: first\n-     a: second\n+     z: new-first\n+     a: new-second\n"
	if raw := diff.Raw("unchanged", ""); raw != want {
		t.Fatalf("raw resolver changes changed priority order: %q", raw)
	}
}

func TestCompactCustomizationDiffDistinguishesScalarsPathsAndCollections(t *testing.T) {
	before := []byte(`allow-lan: true
dns:
  listen: 127.0.0.1:53
  nameserver: [A, B, C]
dns.listen: literal
empty-list: []
empty-map: {}
escape: "first\nsecond"
numbers: true
quoted-arrow: "east → west"
removed: null
unchanged: "true"
`)
	after := []byte(`allow-lan: false
authentication: []
dns:
  listen: ""
  nameserver: [A, D, C]
dns.listen: nested-lookalike
escape: "new\e"
numbers: "true"
quoted-arrow: "north → south"
same-default: null
unchanged: !!str true
`)
	want := `~ allow-lan: true → false
+ authentication: []
~ dns.listen: 127.0.0.1:53 → ""
@@ dns.nameserver @@
-   - B
+   - D
~ "dns.listen": literal → nested-lookalike
- empty-list: []
- empty-map: {}
~ escape: "first\nsecond" → "new\x1b"
~ numbers: true → "true"
~ quoted-arrow: "east → west" → "north → south"
- removed: null
+ same-default: null
`
	text, changes := Compare(before, after).Compact("unchanged", "rule diff limit")
	if text != want {
		t.Fatalf("compact diff:\n%s\nwant:\n%s", text, want)
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	styled := StyleCompactDiff(lines, changes)
	for i, line := range lines {
		if got := ansi.Strip(styled[i]); got != line {
			t.Fatalf("styling modified line %d: %q instead of %q", i, got, line)
		}
	}
	const surface = theme.GridCardBackground
	if !strings.Contains(styled[11], theme.Render(`"east → west"`, theme.Error, surface, false)) ||
		!strings.Contains(styled[11], theme.Render(`"north → south"`, theme.Success, surface, false)) {
		t.Fatal("a quoted arrow changed the replacement color boundaries")
	}
	for _, row := range []int{1, 4, 5, 7, 8, 12, 13} {
		ink := theme.Success
		if lines[row][0] == '-' {
			ink = theme.Error
		}
		if got, want := styled[row], theme.Render(lines[row], ink, surface, false); got != want {
			t.Errorf("row %q must use one foreground from sign to value: %q, want %q", lines[row], got, want)
		}
	}
}

func TestCompactCustomizationDiffPaintsNestedWideKeysAndValues(t *testing.T) {
	before := []byte("dns:\n  旧项: old\n  字段: 旧 → 值\n")
	after := []byte("dns:\n  新项: []\n  字段: 新 → 值\n")
	text, replacements := Compare(before, after).Compact("unchanged", "rule diff limit")
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	styled := StyleCompactDiff(lines, replacements)
	const surface = theme.GridCardBackground
	wants := map[string]string{
		"+ dns.新项: []":  theme.Render("+ dns.新项: []", theme.Success, surface, false),
		"- dns.旧项: old": theme.Render("- dns.旧项: old", theme.Error, surface, false),
		`~ dns.字段: "旧 → 值" → "新 → 值"`: theme.Render("~ dns.字段: ", theme.Foreground, surface, false) +
			theme.Render(`"旧 → 值"`, theme.Error, surface, false) +
			theme.Render(" → ", theme.Foreground, surface, false) +
			theme.Render(`"新 → 值"`, theme.Success, surface, false),
	}
	for i, line := range lines {
		if got := styled[i]; got != wants[line] {
			t.Errorf("wrong semantic colors for %q: %q", line, got)
		}
		delete(wants, line)
	}
	if len(wants) > 0 {
		t.Fatalf("missing compact rows: %v", wants)
	}
}
