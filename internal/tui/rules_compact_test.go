package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func BenchmarkRulesProxyWindow5000(b *testing.B) {
	for _, width := range []int{40, 80, 160} {
		model := rulesMouseModel(b, 5000, width, 32)
		model.snapshot.Mode.Actual = "rule"
		for i := range 200 {
			model.snapshot.Groups = append(model.snapshot.Groups, controller.Group{Name: fmt.Sprintf("G%03d", i), Type: "Selector"})
		}
		model.rules.Snapshot.Rules = append([]controller.Rule(nil), model.rules.Snapshot.Rules...)
		for i := range model.rules.Snapshot.Rules {
			rule := &model.rules.Snapshot.Rules[i]
			if i%2 == 0 {
				rule.Payload = "short"
			}
			rule.Proxy = fmt.Sprintf("G%03d", i%200)
		}
		model.reconcileRules()
		model.layout()
		b.Run(fmt.Sprintf("%d/Lookup", width), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				frame := model.rulesView()
				for i := 0; i < 30; i++ {
					if !frame.CanOpenProxy(model.rules.Snapshot.Rules[100+i].Proxy) {
						b.Fatal("missing group")
					}
				}
			}
		})
		b.Run(fmt.Sprintf("%d/Window", width), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				frame := model.rulesView()
				body := frame.Window(frame.Width, 2345, frame.Height)
				if len(body.Lines) != frame.Height || len(body.Targets) > frame.Height*2+2 {
					b.Fatal("window exceeded visible rules")
				}
			}
		})
	}
}

func TestRulesRowDensityIndependentOfSearchFrame(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m := rulesMouseModel(t, 60, 47, 16)
		m.locale = i18n.New(language)
		m.rules.Snapshot.Rules = newRulesPTYBackend(60).entries
		m.reconcileRules()
		for _, tc := range []struct{ width, height, searchRows, complete int }{
			{47, 16, 1, 10}, {48, 16, 3, 8}, {80, 24, 3, 17}, {84, 24, 3, 17},
		} {
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			g := dashboardGeometry(m.dashboardOptions())
			complete := 0
			for _, target := range m.rulesView().Targets(g.Width) {
				if strings.HasPrefix(target.ID, "rule.") && target.Y+target.H <= g.Height {
					complete++
				}
			}
			if got := findTarget(t, m, "rules.search").H; got != tc.searchRows || complete != tc.complete {
				t.Errorf("%s %dx%d: search height %d, complete rules %d, want %d and %d\n%s",
					language, tc.width, tc.height, got, complete, tc.searchRows, tc.complete, ansi.Strip(m.screen))
			}
			if tc.width == 80 && !strings.Contains(ansi.Strip(m.screen), "CaseSensitive.example.invalid") {
				t.Error("flexible rule row truncated a domain that fits with its type and destination")
			}
		}
	}
}

func TestRulesCompactTargetsRespectLifetimeOfProxyDirectory(t *testing.T) {
	m := rulesMouseModel(t, 3, 40, 16)
	m.snapshot.Mode.Actual = "rule"
	m.snapshot.Groups = []controller.Group{{Name: "代理", Type: "Selector", All: []string{"A"}}, {Name: "DIRECT"}, {Name: "REJECT"}, {Name: "REJECT-DROP"}}
	m.rules.Snapshot.Rules = []controller.Rule{
		{Index: 0, Type: "Domain", Payload: "test", Proxy: "代理", Size: -1},
		{Index: 1, Type: "DomainSuffix", Payload: strings.Repeat("example.invalid/", 32), Proxy: "代理", Size: -1},
		{Index: 2, Type: "Domain", Payload: "free", Proxy: "DIRECT", Size: -1},
	}
	m.reconcileRules()
	m.layout()
	if findTarget(t, m, "rules.search").H != 1 || findTarget(t, m, "rule.0").H != 1 || findTarget(t, m, "rule.1").H != 2 {
		t.Fatalf("compact rule layout did not preserve conditions:\n%s", ansi.Strip(m.screen))
	}
	for _, index := range []int{0, 1} {
		link := findTarget(t, m, fmt.Sprintf("rules.proxy.%d", index))
		line := strings.Split(m.screen, "\n")[link.Y]
		if got := ansi.Strip(ansi.Cut(line, link.X, link.X+link.W)); got != "代理" {
			t.Fatalf("target includes non-name cells: %q", got)
		}
	}
	frame := m.rulesView()
	for _, target := range []string{"", "DIRECT", "REJECT", "REJECT-DROP", "absent"} {
		if frame.CanOpenProxy(target) {
			t.Fatalf("unreachable target %q was interactive", target)
		}
	}
	m, _ = update(m, special(tea.KeyDown), special(tea.KeyEnter))
	if !hasAction(m.targets, "rules.proxy.1") || m.rules.Expanded == "" {
		t.Fatalf("expanding a long condition hid its target:\n%s", ansi.Strip(m.screen))
	}
	m, _ = update(m, special(tea.KeyEscape))
	m.snapshot.Groups = nil
	m.openRuleProxy("rule.0")
	if m.page != "rules" || m.rulesView().CanOpenProxy("代理") {
		t.Fatal("stale rendered target opened a removed proxy")
	}
}

func TestRulesCompactWindowReindexesAfterFilterAndResize(t *testing.T) {
	m := rulesMouseModel(t, 45, 40, 16)
	rows := append([]controller.Rule(nil), m.rules.Snapshot.Rules...)
	for i := range rows {
		if i%2 == 1 {
			rows[i].Payload = "tiny"
		}
	}
	m.rules.Snapshot.Rules = rows
	for _, q := range []string{"", "tiny", "example", ""} {
		m.rules.Search.SetValue(q)
		m.reconcileRules()
		for _, width := range []int{36, 30, 44, 56, 79, 80, 44, 36} {
			view := m.rulesView()
			full := view.Window(width, 0, -1)
			for _, start := range []int{0, 1, 2, 6, 11, 24, 70} {
				window := view.Window(width, start, 7)
				if window.Total != len(full.Lines) || strings.Join(window.Lines, "\n") != strings.Join(full.Lines[window.Start:min(window.Start+7, len(full.Lines))], "\n") {
					t.Fatalf("stale geometry in %q width=%d offset=%d", q, width, start)
				}
			}
			if q == "tiny" && (!hasAction(full.Targets, "rule.1") || hasAction(full.Targets, "rule.0")) {
				t.Fatal("filter lost original rule numbers")
			}
		}
	}
}

func TestRulesMatchReflowsAfterLanguageChange(t *testing.T) {
	m := rulesMouseModel(t, 1, 40, 16)
	m.rules.Snapshot.Rules = []controller.Rule{{Type: "Match", Proxy: "DIRECT", Size: -1}}
	for _, tc := range []struct {
		language string
		height   int
	}{{i18n.Chinese, 1}, {i18n.English, 2}, {i18n.Chinese, 1}} {
		m.locale = i18n.New(tc.language)
		body := m.rulesView().Window(36, 0, -1)
		if body.Total != tc.height || len(body.Lines) != tc.height || !strings.Contains(ansi.Strip(body.Lines[0]), m.tr("rules.match_all")) {
			t.Fatalf("%s: stale height %d for localized MATCH: %q", tc.language, body.Total, body.Lines)
		}
	}
}

func TestRulesMixedRowsKeepClickAndExpansionAligned(t *testing.T) {
	m := rulesMouseModel(t, 60, 48, 16)
	m.rules.Snapshot.Rules = newRulesPTYBackend(60).entries
	m.reconcileRules()
	m.layout()
	m, _ = update(m, tea.MouseWheelMsg{X: 15, Y: 10, Button: tea.MouseWheelDown})
	if m.focus != "rule.0" || m.scroll != 3 || !strings.Contains(ansi.Strip(m.screen), "Jump Desktop") {
		t.Fatal("scrolling across a two-line rule lost its destination or moved focus")
	}
	target := findTarget(t, m, "rule.6")
	m, _ = click(m, target)
	if target.H != 1 || m.focus != target.ID || m.rules.Expanded != "" {
		t.Fatal("click did not select the inline rule below the wrapped one")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if expanded := findTarget(t, m, target.ID); expanded.H != 2 || findTarget(t, m, "rule.7").Y != expanded.Y+expanded.H {
		t.Fatal("the expanded set count did not shift its neighbor down by one row")
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = update(m, special(tea.KeyEscape))
	if m.focus != target.ID || m.rules.Expanded != "" || findTarget(t, m, "rule.7").Y != findTarget(t, m, target.ID).Y+1 {
		t.Fatal("collapsing after resize did not restore the inline rule")
	}
}

func TestRulesCompactClickRevealsClippedDestination(t *testing.T) {
	m := rulesMouseModel(t, 30, 40, 16)
	last := findTarget(t, m, "rule.5")
	if last.H != 1 {
		t.Fatalf("expected a single visible condition at the edge: %+v", last)
	}
	m, _ = click(m, last)
	if m.focus != "rule.5" || findTarget(t, m, "rule.5").H != 2 || m.rules.Expanded != "" {
		t.Fatalf("clicking a partial row did not reveal the target:\n%s", ansi.Strip(m.screen))
	}
}
