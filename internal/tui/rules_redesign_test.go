package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/pages/rules"
)

func TestRulesInvalidRegexRecoversWhileEditing(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{{Width: 160, Height: 45}, {Width: 40, Height: 9}, {Width: 40, Height: 8}} {
		t.Run(fmt.Sprintf("%dx%d", size.Width, size.Height), func(t *testing.T) {
			m := rulesModel(t, &fakeBackend{})
			m, _ = update(m, size)
			m, _ = update(m, key("/"))
			m = activateSearchOption(t, m, "rules.regex", special(tea.KeyEnter))
			m, _ = update(m, key("/"), paste("["))
			message := m.tr("rules.invalid_regex")
			if !m.rules.Regex || len(m.rules.List(m.coreListIdle()).Rows) != 0 || strings.Count(ansi.Strip(m.screen), message) != 1 || hasAction(m.targets, "rule.0") {
				t.Fatalf("invalid expression should hide results and report one error:\n%s", ansi.Strip(m.screen))
			}
			if !hasAction(m.targets, "rules.empty.clear") {
				g := dashboardGeometry(m.dashboardOptions())
				m, _ = update(m, tea.MouseWheelMsg{X: g.X, Y: g.Y + g.Height - 1, Button: tea.MouseWheelDown})
			}
			if !hasAction(m.targets, "rules.empty.clear") {
				t.Fatalf("clear search is unreachable below the error:\n%s", ansi.Strip(m.screen))
			}
			m, _ = update(m, special(tea.KeyBackspace), paste("^needle\\."))
			if list := m.rules.List(m.coreListIdle()).Rows; len(list) != 1 || list[0].Index != 1 || strings.Contains(ansi.Strip(m.screen), message) {
				t.Fatal("correcting the expression did not restore current matches")
			}
			m, _ = update(m, special(tea.KeyEnter))
			if m.rules.Editing || m.focus != "rule.1" {
				t.Fatal("finishing corrected search did not select its result")
			}
		})
	}
}

func TestRulesSearchTabVisitsFiltersAndClearRestoresInput(t *testing.T) {
	m := rulesModel(t, &fakeBackend{})
	m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 45})
	m, _ = update(m, key("/"), paste("NEEDLE"))
	for _, id := range []string{"rules.clear", "rules.case", "rules.word", "rules.regex"} {
		m, _ = update(m, special(tea.KeyTab))
		if m.focus != id || m.rules.Editing || m.rules.Search.Focused() {
			t.Fatalf("Tab should visit %s after leaving input; focus=%s editing=%t", id, m.focus, m.rules.Editing)
		}
		m = finishFocusTooltip(t, m)
		tip := m.tooltip.focused(id).Tooltip.Text
		if tip == "" || m.tooltip.open != id || strings.Count(ansi.Strip(m.screen), tip) != 1 {
			t.Fatalf("%s should show just one tooltip %q, open=%q", id, tip, m.tooltip.open)
		}
	}
	for _, id := range []string{"rules.word", "rules.case", "rules.clear"} {
		m, _ = update(m, shiftTab())
		assertFocus(t, m, id)
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.focus != "rules.search" || !m.rules.Editing || !m.rules.Search.Focused() || m.rules.Search.Value() != "" || len(m.rules.List(m.coreListIdle()).Rows) != len(sampleRules()) {
		t.Fatal("clear did not restore a focused empty search and complete results")
	}
	m, _ = update(m, shiftTab())
	if m.focus != "nav.rules" || m.rules.Editing || m.rules.Search.Focused() {
		t.Fatalf("Shift+Tab did not return to the preceding fixed control: %s", m.focus)
	}
}

func longRedesignedRules(t *testing.T, width, height int) Model {
	t.Helper()
	m := rulesModel(t, &fakeBackend{})
	m.rules.Snapshot.Rules = nil
	for i := 0; i < 60; i++ {
		m.rules.Snapshot.Rules = append(m.rules.Snapshot.Rules, controller.Rule{Index: i, Type: "DomainSuffix", Payload: fmt.Sprintf("%02d.中文🚀.example.invalid", i), Proxy: "中文代理", Size: -1})
	}
	m.reconcileRules()
	m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: height})
	return m
}

func TestRulesFixedToolbarRetainsScrollDuringTabNavigation(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {80, 24}, {60, 20}, {40, 16}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m := longRedesignedRules(t, size[0], size[1])
			before := findTarget(t, m, "rules.search")
			for i := 0; i < 50; i++ {
				m, _ = update(m, special(tea.KeyDown))
			}
			if m.scroll == 0 || m.focus != "rule.50" {
				t.Fatal("long list did not scroll to its selected rule")
			}
			scroll := m.scroll
			navigation := "menu"
			if dashboardGeometry(m.dashboardOptions()).Sidebar {
				navigation = "nav.rules"
			}
			for _, id := range []string{"rules.regex", "rules.word", "rules.case", "rules.search", navigation} {
				m, _ = update(m, shiftTab())
				if m.focus != id || m.scroll != scroll {
					t.Fatalf("fixed control %s changed list viewport: focus=%s scroll=%d want=%d", id, m.focus, m.scroll, scroll)
				}
			}
			after := findTarget(t, m, "rules.search")
			if before != after {
				t.Fatalf("search moved with list: before=%+v after=%+v", before, after)
			}
			assertScreen(t, m, size[0], size[1])
		})
	}
}

func TestRulesBothRowLinesSelectWithoutExpanding(t *testing.T) {
	for _, row := range []int{0, 1} {
		t.Run(fmt.Sprint(row), func(t *testing.T) {
			m := rulesModel(t, &fakeBackend{})
			m.rules.Snapshot.Rules[1].Proxy = strings.Repeat("long-target-", 10)
			m.reconcileRules()
			m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
			target := findTarget(t, m, "rule.1")
			if target.H != 2 {
				t.Fatalf("rule should occupy two interactive lines: %+v", target)
			}
			m, _ = update(m, tea.MouseClickMsg{X: target.X + target.W/2, Y: target.Y + row, Button: tea.MouseLeft})
			if m.rules.Expanded != "" || m.focus != "rule.1" || m.rules.Selected != rules.Identity(m.rules.Snapshot.Rules[1]) || !hasAction(m.targets, "rules.search") {
				t.Fatal("rule click did not keep the selected rule in the list")
			}
			m, _ = update(m, special(tea.KeyEnter))
			if m.rules.Expanded != rules.Identity(m.rules.Snapshot.Rules[1]) || !hasAction(m.targets, "rules.search") || m.focus != "rule.1" || hasAction(m.targets, "rules.back") {
				t.Fatal("Enter did not expand the selected rule in place")
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.rules.Expanded != "" || m.focus != "rule.1" || !hasAction(m.targets, "rules.search") {
				t.Fatal("collapsing did not retain the rule and toolbar")
			}
		})
	}
}

func TestRulesDisabledAndMatchRowsRetainMeaning(t *testing.T) {
	m := rulesModel(t, &fakeBackend{})
	m.rules.Snapshot.Rules[0].Extra = &controller.RuleExtra{Disabled: true}
	m.layout()
	plain := ansi.Strip(m.screen)
	if !strings.Contains(plain, m.tr("rules.disabled_suffix")) || !strings.Contains(plain, m.tr("rules.match_all")) || !strings.Contains(plain, "DIRECT") {
		t.Fatal("disabled state or empty MATCH meaning disappeared from list")
	}
	if m.rules.Snapshot.Rules[2].Payload != "" {
		t.Fatal("list presentation changed the raw MATCH payload")
	}
	m, _ = clickTarget(t, m, "rule.2")
	m, _ = update(m, special(tea.KeyEnter))
	if m.rules.Snapshot.Rules[2].Payload != "" || !strings.Contains(ansi.Strip(m.screen), m.tr("rules.match_all")) {
		t.Fatal("inline MATCH presentation changed its empty payload")
	}
}

func TestRulesClickPreservesFilterAndScrolledPosition(t *testing.T) {
	m := rulesMouseModel(t, 670, 160, 45)
	m.rules.Search.SetValue("中文规则")
	m.rules.Regex = true
	m.rules.Editing = true
	m.rules.Search.Focus()
	m.scroll = 10
	m.renderLayout()
	scroll, generation := m.scroll, m.rules.Generation
	target := findTarget(t, m, "rule.15")
	m, _ = update(m, tea.MouseClickMsg{X: target.X + target.W - 1, Y: target.Y + target.H - 1, Button: tea.MouseLeft})
	if m.rules.Expanded != "" || m.focus != "rule.15" || m.rules.SelectedIndex != 15 || m.scroll != scroll || m.rules.Editing || m.rules.Search.Focused() {
		t.Fatal("click did not select in place and finish editing")
	}
	if m.rules.Search.Value() != "中文规则" || !m.rules.Regex || m.rules.Generation != generation {
		t.Fatal("click changed the filter or requested fresh data")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.rules.Expanded != rules.Identity(m.rules.Snapshot.Rules[15]) {
		t.Fatal("Enter did not inspect the clicked rule")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.rules.Expanded != "" || m.focus != "rule.15" || m.scroll != scroll || m.rules.Search.Value() != "中文规则" || !m.rules.Regex {
		t.Fatal("collapsing lost the clicked rule, filter or viewport")
	}
}

func TestRulesResizeAndExpansionPreserveFilteredSelection(t *testing.T) {
	m := longRedesignedRules(t, 160, 45)
	m.rules.Snapshot.Rules[20].Proxy = strings.Repeat("long-target-", 10)
	m.rules.Search.SetValue("example")
	m.rules.WholeWord, m.rules.Regex = true, true
	m.reconcileRules()
	for i := 0; i < 20; i++ {
		m, _ = update(m, special(tea.KeyDown))
	}
	identity, generation := m.rules.Selected, m.rules.Generation
	for _, size := range [][2]int{{80, 24}, {60, 20}, {40, 16}, {120, 18}, {20, 7}, {5, 2}, {160, 45}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		assertScreen(t, m, size[0], size[1])
		if m.rules.Selected != identity || m.rules.Generation != generation || m.rules.Search.Value() != "example" || !m.rules.WholeWord || !m.rules.Regex {
			t.Fatalf("resize to %v changed search, selection or request", size)
		}
		if size[0] >= 20 && size[1] > 7 && !hasAction(m.targets, "rule.20") {
			t.Fatalf("resize to %v concealed selected row", size)
		}
	}
	scroll := m.scroll
	m, _ = update(m, special(tea.KeyEnter))
	if m.rules.Expanded != identity {
		t.Fatal("selected filtered rule did not expand")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.rules.Expanded != "" || m.rules.Selected != identity || m.focus != "rule.20" || m.scroll != scroll || m.rules.Search.Value() != "example" || !m.rules.WholeWord || !m.rules.Regex {
		t.Fatal("collapsing lost selected rule, viewport or search modes")
	}
}
