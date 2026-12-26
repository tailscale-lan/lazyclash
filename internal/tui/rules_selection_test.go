package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/rules"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func assertRuleSelectionGutter(t *testing.T, screen string, target layout.Region, markers []string, surface string) {
	t.Helper()
	lines := strings.Split(screen, "\n")
	for row, marker := range markers {
		line := lines[target.Y+row]
		gutter := ansi.Cut(line, target.X, target.X+2)
		if plain := ansi.Strip(gutter); plain != marker {
			t.Fatalf("rule row %d gutter=%q; want %q", row, plain, marker)
		}
		if surface == "" {
			continue
		}
		var red, green, blue uint8
		if _, err := fmt.Sscanf(surface, "#%02x%02x%02x", &red, &green, &blue); err != nil {
			t.Fatal(err)
		}
		background := fmt.Sprintf("48;2;%d;%d;%d", red, green, blue)
		lastCell := ansi.Cut(line, target.X+target.W-1, target.X+target.W)
		if !strings.Contains(lastCell, background) {
			t.Fatalf("rule row %d lost its complete %s background: %q", row, surface, lastCell)
		}
		foreground := ""
		switch marker {
		case "› ":
			foreground = theme.Focus
		}
		if foreground != "" {
			if _, err := fmt.Sscanf(foreground, "#%02x%02x%02x", &red, &green, &blue); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(gutter, fmt.Sprintf("38;2;%d;%d;%d", red, green, blue)) {
				t.Fatalf("rule row %d lost marker color %s: %q", row, foreground, gutter)
			}
		}
	}
}

func TestRulesSelectionStaysAsNavigationAnchorAcrossPages(t *testing.T) {
	m := rulesMouseModel(t, 40, 160, 45)
	m, _ = clickTarget(t, m, "rule.3")
	selected := m.rules.Selected
	if m.focus != "rule.3" || m.rules.Expanded != "" {
		t.Fatal("click did not select a list rule")
	}
	m.returnToNavigation()
	m.layout()
	m, _ = update(m, special(tea.KeyUp))
	if m.page != "connections" || m.focus != "nav.connections" {
		t.Fatal("navigation did not leave Rules")
	}
	m, _ = update(m, special(tea.KeyDown))
	if m.page != "rules" || m.focus != "nav.rules" || m.rules.Selected != selected || m.rules.Expanded != "" {
		t.Fatal("browsing back lost rule selection or navigation focus")
	}
	assertRuleSelectionGutter(t, m.screen, findTarget(t, m, "rule.3"), []string{"  "}, theme.Background)
	m, _ = update(m, special(tea.KeyEnter))
	if m.focus != "rule.3" || m.rules.Selected != selected || m.rules.Expanded != "" {
		t.Fatal("entering content did not restore the selected rule focus")
	}
	assertRuleSelectionGutter(t, m.screen, findTarget(t, m, "rule.3"), []string{"› "}, theme.Panel)
	m, _ = update(m, special(tea.KeyEnter))
	if m.rules.Expanded != rules.Identity(m.rules.Snapshot.Rules[3]) {
		t.Fatal("Enter on the focused rule did not expand in place")
	}
	m.returnToNavigation()
	m.layout()
	target := findTarget(t, m, "rule.3")
	markers := make([]string, target.H)
	for i := range markers {
		markers[i] = "  "
	}
	assertRuleSelectionGutter(t, m.screen, target, markers, theme.Background)
}

func TestRulesSelectionAndHoverKeepIndependentFeedback(t *testing.T) {
	m := rulesMouseModel(t, 40, 160, 45)
	m, _ = clickTarget(t, m, "rule.3")
	m, _ = update(m, tea.MouseMotionMsg{X: 0, Y: 0})
	assertRuleSelectionGutter(t, m.screen, findTarget(t, m, "rule.3"), []string{"  "}, theme.Background)
	m.returnToNavigation()
	m.layout()
	selected := m.rules.Selected
	for _, id := range []string{"rule.3", "rule.5", "rule.3"} {
		target := findTarget(t, m, id)
		m, _ = update(m, tea.MouseMotionMsg{X: target.X + 8, Y: target.Y + target.H - 1})
		if m.rules.Selected != selected || m.focus != "nav.rules" || m.rules.Expanded != "" {
			t.Fatal("hover changed selection or keyboard ownership")
		}
		surface := theme.Background
		if id == "rule.3" {
			surface = theme.HoverBackground
		}
		assertRuleSelectionGutter(t, m.screen, findTarget(t, m, "rule.3"), []string{"  "}, surface)
		if id == "rule.5" {
			assertRuleSelectionGutter(t, m.screen, target, []string{"  "}, theme.HoverBackground)
		}
	}
	m.enterContent()
	m.layout()
	if m.focus != "rule.3" || m.hover != "rule.3" {
		t.Fatal("content focus did not return to the selected hovered rule")
	}
	assertRuleSelectionGutter(t, m.screen, findTarget(t, m, "rule.3"), []string{"› "}, theme.HoverBackground)
}

func TestRulesSelectionDoesNotDecorateClippedRows(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {80, 24}, {60, 20}, {40, 9}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m := rulesMouseModel(t, 100, size[0], size[1])
			m.selectRule("rule.60")
			m.focus = "rules.case"
			g := dashboardGeometry(m.dashboardOptions())
			var logical layout.Region
			for _, target := range m.rulesView().Targets(g.Width) {
				if target.ID == "rule.60" {
					logical = target
				}
			}
			row := logical.Y
			// The final content line remains at the top of the viewport.
			m.scroll = row + logical.H - 1
			m.renderLayout()
			target := findTarget(t, m, "rule.60")
			if target.Y != g.Y || target.H != 1 {
				t.Fatalf("second-line target did not clip to top: %+v", target)
			}
			assertRuleSelectionGutter(t, m.screen, target, []string{"  "}, theme.Background)
			// Scrolling past the remembered row must not decorate the next rule.
			m.scroll = row + logical.H
			m.renderLayout()
			line := strings.Split(m.screen, "\n")[g.Y]
			if hasAction(m.targets, "rule.60") || strings.Contains(ansi.Strip(ansi.Cut(line, g.X, g.X+2)), "▌") {
				t.Fatal("selection marker leaked onto the next rule")
			}
			// The first content line can also be the last visible viewport row.
			m.scroll = row - g.Height + 1
			m.renderLayout()
			target = findTarget(t, m, "rule.60")
			if target.Y != g.Y+g.Height-1 || target.H != 1 {
				t.Fatalf("first-line target did not clip to bottom: %+v", target)
			}
			assertRuleSelectionGutter(t, m.screen, target, []string{"  "}, theme.Background)
			assertScreen(t, m, size[0], size[1])
		})
	}
}

func TestRulesSelectionOnlyShowsCurrentFocusWithoutColor(t *testing.T) {
	for _, noColor := range []bool{false, true} {
		t.Run(fmt.Sprintf("NO_COLOR=%t", noColor), func(t *testing.T) {
			m := rulesMouseModel(t, 40, 160, 45)
			m.selectRule("rule.3")
			m.focus = "rules.case"
			m.noColor, m.colorProfile = noColor, colorprofile.ASCII
			if noColor {
				m.colorProfile = colorprofile.TrueColor
			}
			m.layout()
			content := m.View().Content
			if strings.Contains(content, "\x1b") {
				t.Fatal("monochrome view retained terminal styling")
			}
			assertRuleSelectionGutter(t, content, findTarget(t, m, "rule.3"), []string{"  "}, "")
			m.focus = "rule.3"
			m.layout()
			assertRuleSelectionGutter(t, m.View().Content, findTarget(t, m, "rule.3"), []string{"› "}, "")
		})
	}
}

// Expanding a browsed rule must not move the metadata columns while revealing
// its complete values below the same payload.
func TestRulesExpansionKeepsMetadataColumns(t *testing.T) {
	for _, width := range []int{20, 34, 60, 160} {
		t.Run(fmt.Sprintf("width=%d", width), func(t *testing.T) {
			m := rulesModel(t, &fakeBackend{})
			r := sampleRules()[2]
			r.Payload, r.Proxy = "all", "组名"
			rows := m.rulesView().RowLines(r, width, 1)
			metadataRow := len(rows) - 1
			collapsed := ansi.Strip(rows[metadataRow])
			m.rules.Expanded = rules.Identity(r)
			expanded := ansi.Strip(m.rulesView().RowLines(r, width, 1)[metadataRow])
			for _, value := range []string{"→", r.Proxy} {
				before, _, found := strings.Cut(collapsed, value)
				if !found {
					t.Fatalf("collapsed row missing %q: %q", value, collapsed)
				}
				after, _, found := strings.Cut(expanded, value)
				if !found || ansi.StringWidth(before) != ansi.StringWidth(after) {
					t.Fatalf("expansion moved %q column: collapsed=%q expanded=%q", value, collapsed, expanded)
				}
			}
		})
	}
}

func TestRulesExpandedMetadataHeightMatchesWrappedRows(t *testing.T) {
	m := rulesModel(t, &fakeBackend{})
	for _, width := range []int{12, 20, 34, 60} {
		for _, ruleType := range []string{"Match", "DomainSuffix", "UnusuallyLongRuleTypeName"} {
			t.Run(fmt.Sprintf("width=%d/type=%s", width, ruleType), func(t *testing.T) {
				r := sampleRules()[0]
				r.Type, r.Proxy = ruleType, "一个完整的目标组名-with-a-long-target"
				r.Size, r.Extra = 12345, &controller.RuleExtra{Disabled: true}
				m.rules.Expanded = rules.Identity(r)
				rows := m.rulesView().RowLines(r, width, 1)
				if height := m.rulesView().RowHeight(r, width, 1); height != len(rows) {
					t.Fatalf("geometry height=%d, rendered=%d: %q", height, len(rows), rows)
				}
				var complete strings.Builder
				for _, row := range rows {
					if cells := ansi.StringWidth(row); cells > width {
						t.Fatalf("wrapped row exceeds width %d: %d cells", width, cells)
					}
					complete.WriteString(strings.TrimSpace(ansi.Strip(ansi.Cut(row, 5, width))))
				}
				for _, value := range []string{r.Type, r.Proxy} {
					if width >= 20 && !strings.Contains(complete.String(), value) {
						t.Fatalf("expanded metadata lost full value %q: %q", value, complete.String())
					}
				}
			})
		}
	}
}
