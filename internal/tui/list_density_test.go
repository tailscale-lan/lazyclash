package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"

	"github.com/nelvko/lazyclash/internal/tui/pages/rules"
)

func TestRulesUseAlignedSingleRowsAndKeepExpandedValues(t *testing.T) {
	for _, width := range []int{80, 95, 135} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m := rulesModel(t, &fakeBackend{})
			r := sampleRules()[0]
			r.Payload = strings.Repeat("条件.example/", 9)
			r.Type = "UnusuallyLongRuleTypeName"
			r.Proxy = "完整目标组名-with-a-long-target"
			r.Extra, r.Size = &controller.RuleExtra{Disabled: true}, 123
			collapsed := m.rulesView().RowLines(r, width, 1)
			if len(collapsed) != 1 || !strings.Contains(ansi.Strip(collapsed[0]), m.tr("rules.disabled_suffix")) {
				t.Fatal("wide rules did not use a single row with the disabled state")
			}
			m.rules.Expanded = rules.Identity(r)
			expanded := m.rulesView().RowLines(r, width, 1)
			if len(expanded) != m.rulesView().RowHeight(r, width, 1) || len(expanded) <= 1 {
				t.Fatal("expanded geometry did not include the complete fields")
			}
			columns, _ := rules.TableColumns(width, 1)
			for column, expected := range []string{r.Payload, r.Type, r.Proxy + m.tr("rules.disabled_suffix")} {
				x := 5
				if column >= 1 {
					x += columns[0] + 2
				}
				if column == 2 {
					x += columns[1] + 3
				}
				var actual strings.Builder
				for _, row := range expanded[:len(expanded)-1] {
					actual.WriteString(strings.TrimSpace(ansi.Strip(ansi.Cut(row, x, x+columns[column]))))
				}
				if strings.ReplaceAll(actual.String(), " ", "") != strings.ReplaceAll(expected, " ", "") {
					t.Fatalf("expanded column %d lost data: got %q, want %q", column, actual.String(), expected)
				}
			}
			if !strings.Contains(ansi.Strip(expanded[len(expanded)-1]), "123") {
				t.Fatal("expanded rule lost its entry count")
			}
			for _, row := range expanded {
				if ansi.StringWidth(row) != width {
					t.Fatal("expanded table row escaped its columns")
				}
			}
		})
	}
}

func TestRulesRowsHaveNoSeparatorAndPreserveMatchOrder(t *testing.T) {
	m := rulesModel(t, &fakeBackend{})
	long := sampleRules()[0]
	long.Payload = strings.Repeat("example.", 10)
	m.rules.Snapshot.Rules = []controller.Rule{sampleRules()[2], long, sampleRules()[1]}
	for _, width := range []int{56, 76, 95, 135} {
		body := m.rulesView().Window(width, 0, -1)
		heights := []int{1, 1, 1}
		if width < 80 {
			heights[1] = 2
		}
		if len(body.Targets) != len(heights) {
			t.Fatalf("width %d: unexpected targets %v", width, body.Targets)
		}
		y := 0
		for index, id := range []string{"rule.2", "rule.0", "rule.1"} {
			target := body.Targets[index]
			if target.ID != id || target.Y != y || target.H != heights[index] {
				t.Fatalf("width %d reordered or misplaced %s: %+v", width, id, target)
			}
			y += target.H
		}
		if body.Total != y || len(body.Lines) != y {
			t.Fatalf("width %d retained separator rows: total=%d want=%d", width, body.Total, y)
		}
	}
}

func TestListToolbarsReserveOnlyVisibleSearchAndStatusRows(t *testing.T) {
	m := rulesModel(t, &fakeBackend{})
	m.width, m.height = 80, 24
	for _, page := range []string{"rules", "logs"} {
		m.page = page
		rows := m.filterToolbarRows(76)
		bar := m.rulesView().Toolbar(76, rows)
		if page == "logs" {
			bar = m.logs.Toolbar(76, rows, m.logControls())
		}
		wantRows := 3

		if rows != wantRows || len(bar.Lines) != wantRows || strings.TrimSpace(ansi.Strip(bar.Lines[0])) == "" || strings.TrimSpace(ansi.Strip(bar.Lines[wantRows-1])) == "" {
			t.Fatalf("%s reserves blank space around its three-row search frame", page)
		}
	}
	m.page, m.rules.Regex = "rules", true
	m.rules.Search.SetValue("[")
	rows := m.filterToolbarRows(76)
	bar := m.rulesView().Toolbar(76, rows)
	if rows != 3 || len(bar.Lines) != rows {
		t.Fatal("invalid search changed the toolbar height")
	}
}
