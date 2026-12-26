package overrides

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Only these layout cases need rule metadata. Keyboard activation, jobs
// and color profiles are exercised through the root model.
func editorView(t *testing.T, page, source string, edits mihomo.ConfigEdits) View {
	t.Helper()
	w := NewWorkspace(nil, page, ListID)
	w.Draft.Token = "loaded"
	w.Draft.Edits, w.Draft.Source = edits, []byte(source)
	w.Draft.Effective, w.Draft.View, w.Draft.BuildError = mihomo.BuildWithReport(mihomo.BuildOptions{
		Base: w.Draft.Source, Edits: edits, Controller: "127.0.0.1:9091", MixedPort: 7901, Secret: "fixture"})
	if w.Draft.BuildError != nil {
		t.Fatal(w.Draft.BuildError)
	}
	v := View{Workspace: &w, Locale: i18n.New(i18n.English)}
	w.BeginEditor(v.Locale)
	w.FocusEditor(ListID)
	v.Focus = w.Page.Focus
	v.Surface = theme.ModalBackground
	return v
}

func ruleView(t *testing.T, n int) View {
	t.Helper()
	var edits mihomo.ConfigEdits
	for i := 1; i <= n; i++ {
		edits.Rules.Prepend = append(edits.Rules.Prepend, fmt.Sprintf("DOMAIN,rule-%02d.example.invalid,DIRECT", i))
	}
	edits.Rules.Append = []string{"DOMAIN,tail.example.invalid,REJECT"}
	return editorView(t, "rules", "rules: ['MATCH,DIRECT']\n", edits)
}

func TestIncrementalListFitsLastItemWithoutTrailingGap(t *testing.T) {
	v := ruleView(t, 2)
	const width = 42
	header := v.List(width, 0, false)
	headerHeight := listRows(header)[0].Y
	for _, tc := range []struct {
		roomy     bool
		gap       int
		itemLimit int
	}{{true, 1, 2}, {true, 1, 3}, {false, 0, 2}, {false, 0, 3}} {
		t.Run(fmt.Sprintf("wide=%t/items=%d", tc.roomy, tc.itemLimit), func(t *testing.T) {
			firstRow := headerHeight
			if tc.roomy {
				firstRow++ // fixed rule-list separator
			}
			limit := firstRow + tc.itemLimit*2 + (tc.itemLimit-1)*tc.gap
			block := v.List(width, limit, tc.roomy)
			rows := listRows(block)
			if len(rows) != tc.itemLimit || len(block.Lines) != limit {
				t.Fatalf("exactly %d lines should hold %d items; got %d lines and %d items", limit, tc.itemLimit, len(block.Lines), len(rows))
			}
			for index, row := range rows {
				if row.Y != firstRow+index*(2+tc.gap) || row.H != 2 {
					t.Fatalf("unexpected item region: %+v", row)
				}
			}
		})
	}
}

func TestIncrementalListFilterKeepsOriginalNumberAndColumn(t *testing.T) {
	v := ruleView(t, 98)
	for _, tc := range []struct {
		query, title, leading, policy string
		originalIndex                 int
	}{
		{"", "rule-01.example.invalid", "›   1  ", "DIRECT", 0},
		{"rule-12.example", "rule-12.example.invalid", "›  12  ", "DIRECT", 11},
		{"tail.example", "tail.example.invalid", "› 100  ", "REJECT", 99},
	} {
		v.Editor.Input(FilterID).SetValue(tc.query)
		block := v.List(88, 22, true)
		rows := listRows(block)
		if len(rows) == 0 || rows[0].ID != RowID(tc.originalIndex) || tc.query != "" && len(rows) != 1 {
			t.Fatalf("filter %q lost original item identity: %+v", tc.query, rows)
		}
		if line := ansi.Strip(block.Lines[rows[0].Y]); !strings.HasPrefix(line, tc.leading+tc.title) || !strings.Contains(line, "  "+tc.policy+"  ") {
			t.Fatalf("misplaced number or title after filter %q: %q", tc.query, line)
		}
		if line := strings.TrimRight(layout.Slice(ansi.Strip(block.Lines[rows[0].Y+1]), 0, rows[0].W), " "); line != strings.Repeat(" ", len([]rune(tc.leading)))+"DOMAIN" {
			t.Fatalf("rule type should begin directly below the title: %q", line)
		}
	}
}

func TestIncrementalRulePoliciesShareTheRowCenter(t *testing.T) {
	const (
		addedTitle    = "added.example.invalid"
		originalTitle = "original.example.invalid"
		removedTitle  = "removed.example.invalid"
		longPolicy    = "这是一个很长的节点策略分组名称"
		removed       = "DOMAIN," + removedTitle + ",REJECT"
	)
	source := "proxy-groups:\n  - {name: 代理, type: select, proxies: [DIRECT]}\n  - {name: " + longPolicy + ", type: select, proxies: [DIRECT]}\nrules:\n  - DOMAIN," + originalTitle + ",代理\n  - " + removed + "\n"
	v := editorView(t, "rules", source,
		mihomo.ConfigEdits{Rules: mihomo.RuleEdits{Prepend: []string{"DOMAIN," + addedTitle + "," + longPolicy}, Remove: []string{removed}}})
	for _, tc := range []struct {
		width, centerTwice, titleWidth int
		longName, removedName          string
	}{
		{88, 88, 24, "这是一个很长的节点…", "REJECT"},
		{48, 50, 13, "这是一个很…", "REJECT"},
		{34, 45, 13, "这是一…", "REJECT"},
		{24, 32, 8, "这…", "REJ…"},
	} {
		t.Run(fmt.Sprintf("width=%d", tc.width), func(t *testing.T) {
			block := v.List(tc.width, 22, tc.width > 40)
			rows := listRows(block)
			if len(rows) != 3 {
				t.Fatalf("want added, original and removed rows, got %+v", rows)
			}
			for index, row := range rows {
				const titleX = 5
				title := []string{addedTitle, originalTitle, removedTitle}[index]
				policy := []string{tc.longName, "代理", tc.removedName}[index]
				actions := []string{" ⤓  × ", "    × ", "    ↶ "}[index]
				first := ansi.Strip(block.Lines[row.Y])
				second := ansi.Strip(block.Lines[row.Y+1])
				policyByte := strings.Index(first, policy)
				if policyByte < 0 || !strings.HasSuffix(first, actions) || ansi.StringWidth(first) != tc.width {
					t.Fatalf("row %d lost its policy, trailing actions or width: %q", index, first)
				}
				if center := 2*ansi.StringWidth(first[:policyByte]) + ansi.StringWidth(policy); center < tc.centerTwice-1 || center > tc.centerTwice+1 {
					t.Fatalf("policy %q center at %g, want %g ± 0.5 cells: %q", policy, float64(center)/2, float64(tc.centerTwice)/2, first)
				}
				if got := strings.TrimRight(layout.Slice(first, titleX, titleX+tc.titleWidth), " "); got != layout.Crop(title, tc.titleWidth) {
					t.Fatalf("rule title lost usable cells: %q", first)
				}
				if strings.TrimRight(second, " ") != strings.Repeat(" ", titleX)+"DOMAIN" {
					t.Fatalf("rule type shifted away from the title column: %q", second)
				}
			}
		})
	}
}

func TestIncrementalListKeepsCompoundAndUnknownRulesIntact(t *testing.T) {
	for _, tc := range []struct{ rule, title, detail, policy string }{
		{"MATCH,DIRECT", "fallback", "MATCH", "DIRECT"},
		{"PROCESS-NAME,fixture,DIRECT", "fixture", "PROCESS-NAME", "DIRECT"},
		{"SRC-IP-CIDR,192.0.2.0/24,DIRECT", "192.0.2.0/24", "SRC-IP-CIDR", "DIRECT"},
		{"AND,((DOMAIN,example.invalid),(NETWORK,tcp)),DIRECT", "AND,((DOMAIN,example.invalid),(NETWORK,tcp)),DIRECT", "AND", ""},
		{"DOMAIN-REGEX,^a{1,2}$,DIRECT", "DOMAIN-REGEX,^a{1,2}$,DIRECT", "DOMAIN-REGEX", ""},
		{"UNKNOWN,selector,DIRECT", "UNKNOWN,selector,DIRECT", "UNKNOWN", ""},
		{"IP-CIDR,192.0.2.0/24,DIRECT,no-resolve", "192.0.2.0/24", "IP-CIDR  ·  no-resolve", "DIRECT"},
	} {
		title, detail, policy := RuleColumns(tc.rule, "fallback")
		if title != tc.title || detail != tc.detail || policy != tc.policy {
			t.Errorf("rule %q rendered as %q / %q / %q, want %q / %q / %q", tc.rule, title, detail, policy, tc.title, tc.detail, tc.policy)
		}
	}
}

func TestIncrementalListRuleActionsUseStableTrailingSlots(t *testing.T) {
	v := ruleView(t, 1)
	v.Plain = true
	v.Focus = RuleActions.ID("relocate", 0)
	v.Page.Focus = v.Focus
	for _, width := range []int{24, 48} {
		block := v.List(width, 22, width > 40)
		rows := listRows(block)
		if len(rows) != 3 {
			t.Fatalf("width %d: want three rows, got %+v", width, rows)
		}
		for index, row := range rows {
			prefix := []string{"›⤓ ", "   ", " ⤒ "}[index]
			if line := ansi.Strip(block.Lines[row.Y]); !strings.HasSuffix(line, prefix+" × ") || ansi.StringWidth(line) != width {
				t.Fatalf("width %d item %d: unstable action slots: %q", width, index, line)
			}
			for _, tc := range []struct {
				action int
				id     string
			}{
				{width - 5, RuleActions.ID("relocate", index)},
				{width - 2, RuleActions.ID("remove", index)},
			} {
				want := tc.id
				if index == 1 && tc.action == width-5 {
					want = row.ID // Missing move slot does not add another hit target.
				}
				hit := ""
				for _, target := range block.Targets {
					if target.Contains(tc.action, row.Y) {
						if target.ID == tc.id && (target.X != tc.action-1 || target.W != 3 || target.H != 1) {
							t.Fatalf("width %d: expected a centered one-cell icon in a three-cell target: %+v", width, target)
						}
						hit = target.ID
						break
					}
				}
				if hit != want {
					t.Fatalf("width %d: point (%d,%d) hits %q, want %q", width, tc.action, row.Y, hit, want)
				}
			}
		}
	}
}

func listRows(block layout.Block) []layout.Region {
	var rows []layout.Region
	for _, target := range block.Targets {
		if strings.HasPrefix(target.ID, "customization.row.") {
			rows = append(rows, target)
		}
	}
	return rows
}

func TestIncrementalRuleScrollbarOnlyOccupiesOverflowGutter(t *testing.T) {
	v := ruleView(t, 16)
	const width, height = 60, 14
	block := v.List(width, height, true)
	rows := listRows(block)
	if len(rows) < 2 || rows[0].W != width-1 {
		t.Fatalf("expected one unclickable overflow cell at the edge: %+v", rows)
	}
	cell := func(block layout.Block, y int) string {
		return layout.Slice(ansi.Strip(block.Lines[y]), width-1, width)
	}
	lastRow := rows[len(rows)-1]
	if first, last := cell(block, rows[0].Y), cell(block, lastRow.Y+1); first != "┃" || last != "│" {
		t.Fatalf("top position should start with the thumb: %q / %q", first, last)
	}
	for _, target := range block.Targets {
		if target.Y >= rows[0].Y && target.X+target.W >= width {
			t.Fatalf("scrollbar must not own mouse input or replace an action: %+v", target)
		}
	}
	c := v.Workspace
	c.Page.Selected = len(c.Rules()) - 1
	block = v.List(width, height, true)
	rows = listRows(block)
	lastRow = rows[len(rows)-1]
	if first, last := cell(block, rows[0].Y), cell(block, lastRow.Y+1); first != "│" || last != "┃" {
		t.Fatalf("bottom position should end with the thumb: %q / %q", first, last)
	}
	c.Editor.Input(FilterID).SetValue("rule-01.example.invalid")
	block = v.List(width, height, true)
	rows = listRows(block)
	if len(rows) != 1 || rows[0].W != width || cell(block, rows[0].Y) != " " {
		t.Fatalf("no scrollbar or reserved cell should remain when the result fits: %+v", rows)
	}
}
