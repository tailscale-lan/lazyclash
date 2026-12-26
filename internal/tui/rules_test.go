package tui

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/rules"
)

func sampleRules() []controller.Rule {
	return []controller.Rule{{Index: 0, Type: "DomainSuffix", Payload: "one.example.invalid", Proxy: "PROXY", Size: -1}, {Index: 1, Type: "Domain", Payload: "needle.example.invalid", Proxy: "REJECT", Size: -1}, {Index: 2, Type: "Match", Proxy: "DIRECT", Size: -1}}
}

func rulesModel(t *testing.T, b *fakeBackend) Model {
	t.Helper()
	m := runtimeModel(t, b)
	// Rules tests drive their finite reader while the application already owns
	// its independent realtime session.
	m.syncRuntime()
	m.page, m.focus = "rules", "rule.0"
	m.rules.Active, m.rules.Received = true, true
	m.rules.Source = rules.SourceOf(m.snapshot)
	m.rules.Snapshot = app.RuleSnapshot{State: "ready", Rules: sampleRules(), ObservedAt: time.Now()}
	m.reconcileRules()
	m.layout()
	return m
}

func TestRulesPreserveOrderAndSearchInputExpandsInPlace(t *testing.T) {
	m := rulesModel(t, &fakeBackend{})
	rule := sampleRules()[1]
	rule.Proxy = "REJECT-" + strings.Repeat("long-target-", 10)
	// API sequence is authoritative, even if a response uses sparse indexes.
	m.rules.Snapshot.Rules = []controller.Rule{sampleRules()[2], sampleRules()[0], rule}
	list := m.rules.List(m.coreListIdle()).Rows
	if len(list) != 3 || list[0].Index != 2 || list[1].Index != 0 || list[2].Index != 1 {
		t.Fatal("rules were reordered")
	}
	m, _ = update(m, key("/"))
	for _, value := range []string{"q", "1", "2", "3", "4", "5", "6"} {
		m, _ = update(m, key(value))
	}
	if m.page != "rules" || m.quitting || m.rules.Search.Value() != "q123456" {
		t.Fatal("search characters triggered global commands")
	}
	m.rules.Search.Reset()
	m, _ = update(m, paste("NEEDLE"))
	list = m.rules.List(m.coreListIdle()).Rows
	if len(list) != 1 || list[0].Index != 1 {
		t.Fatal("case-insensitive payload search failed")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.rules.Editing || m.focus != "rule.1" || m.rules.Expanded != "" {
		t.Fatal("finishing search did not focus its first result")
	}
	m, _ = update(m, special(tea.KeyEnter))
	plain := ansi.Strip(m.screen)
	if m.rules.Expanded != rules.Identity(rule) || !hasAction(m.targets, "rules.search") || !hasAction(m.targets, "rule.1") || !strings.Contains(plain, "needle.example.invalid") || !strings.Contains(plain, "REJECT") {
		t.Fatal("matched rule did not expand within its list")
	}
	if strings.Contains(plain, "Entries:") || strings.Contains(plain, "Rule details") || hasAction(m.targets, "rules.back") {
		t.Fatal("inapplicable count or removed details page was displayed")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.rules.Expanded != "" || m.focus != "rule.1" || m.rules.Search.Value() != "NEEDLE" {
		t.Fatal("collapsing lost query or selection")
	}
}

func TestRulesRefreshCollapsesExpansionWhenIndexIsReused(t *testing.T) {
	m := rulesModel(t, &fakeBackend{})
	m.rules.Snapshot.Rules[0].Proxy = strings.Repeat("long-target-", 10)
	m.reconcileRules()
	m, _ = update(m, special(tea.KeyEnter))
	before := m.rules.Expanded
	fresh := sampleRules()
	fresh[0].Payload = "replacement.example.invalid"
	fresh[0].Proxy = strings.Repeat("long-target-", 10)
	m.rules.Pending = true
	m, _ = update(m, rules.ReadResult{Generation: m.rules.Generation, Snapshot: app.RuleSnapshot{State: "ready", Rules: fresh}})
	if before == "" || m.rules.Expanded != "" || m.rules.Selected != rules.Identity(fresh[0]) || strings.Contains(ansi.Strip(m.screen), "one.example.invalid") {
		t.Fatal("index reuse retargeted an expansion or retained a stale rule")
	}
	m, _ = update(m, special(tea.KeyEnter))
	fresh[0].Extra = &controller.RuleExtra{HitCount: 7}
	m.rules.Pending = true
	m, _ = update(m, rules.ReadResult{Generation: m.rules.Generation, Snapshot: app.RuleSnapshot{State: "ready", Rules: fresh}})
	if m.rules.Expanded != rules.Identity(fresh[0]) || !strings.Contains(ansi.Strip(m.screen), fresh[0].Payload) {
		t.Fatal("updated statistics lost a current expansion")
	}
}

func TestRulesExpandedCountOmitsDiagnosticStatistics(t *testing.T) {
	m := rulesModel(t, &fakeBackend{})
	r := sampleRules()[0]
	r.Size, r.Extra = 0, &controller.RuleExtra{Disabled: true, HitCount: 4, MissCount: 9}
	m.rules.Snapshot.Rules[0] = r
	m, _ = update(m, special(tea.KeyEnter))
	plain := ansi.Strip(m.screen)
	for _, expected := range []string{"Entries: 0", m.tr("rules.disabled_suffix")} {
		if !strings.Contains(plain, expected) {
			t.Fatalf("missing rule metadata %q", expected)
		}
	}
	for _, removed := range []string{"State:", "Enabled", "Hits / misses:", "4 / 9"} {
		if strings.Contains(plain, removed) {
			t.Fatalf("expanded rule retained diagnostic field %q", removed)
		}
	}
	for _, target := range m.targets {
		if target.ID == "rules.back" || strings.Contains(target.ID, "enable") || strings.Contains(target.ID, "disable") {
			t.Fatalf("unexpected inspection action %s", target.ID)
		}
	}
}

func TestRulesQueriesRemainIndependentAndRejectLateMessages(t *testing.T) {
	calls := 0
	b := &fakeBackend{rules: func(context.Context) (app.RuleSnapshot, error) {
		calls++
		return app.RuleSnapshot{State: "ready", Rules: sampleRules()}, nil
	}}
	m := rulesModel(t, b)
	m.rules.Stop()
	first := m.syncRules()
	firstID := m.rules.Generation
	if first == nil || m.busy || !m.rules.Pending || m.syncRules() != nil {
		t.Fatal("rules query did not have an independent single-task lifecycle")
	}
	m, resized := update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if resized != nil || m.rules.Generation != firstID {
		t.Fatal("resize repeated the request")
	}
	second := m.applyRuleAction(rules.Action{Retry: true})
	secondID := m.rules.Generation
	m, _ = update(m, first())
	if !m.rules.Pending || !m.rules.Received || m.rules.Generation != secondID {
		t.Fatal("late response replaced retry")
	}
	if !m.acceptRules(second().(rules.ReadResult)) {
		t.Fatal("current rule observation was rejected")
	}
	if calls != 2 || m.rules.Pending || !m.rules.Received || m.syncRules() != nil {
		t.Fatal("completed rules read did not settle without another request")
	}
	m, _ = update(m, rules.ReadResult{Generation: firstID, Snapshot: app.RuleSnapshot{State: "stopped"}})
	if m.rules.Pending || m.rules.Snapshot.State != "ready" || calls != 2 {
		t.Fatal("older message replaced the completed current observation")
	}
}

func TestRulesRequestsCancelOnNavigationModalActionAndQuit(t *testing.T) {
	for _, action := range []string{"1", "i", "n", "a", "start", "q", "ctrl+c"} {
		t.Run(action, func(t *testing.T) {
			started := make(chan context.Context, 1)
			done := make(chan tea.Msg, 1)
			b := &fakeBackend{rules: func(ctx context.Context) (app.RuleSnapshot, error) {
				started <- ctx
				<-ctx.Done()
				return app.RuleSnapshot{}, ctx.Err()
			}}
			m := rulesModel(t, b)
			m.rules.Stop()
			request := m.syncRules()
			go func() { done <- request() }()
			ctx := <-started
			switch action {
			case "ctrl+c":
				m, _ = confirmCtrlCForTest(m)
			case "start":
				m, _ = update(m, key("s"))
				if ctx.Err() != nil || m.busy {
					t.Fatal("a bare s must leave the active rules query alone")
				}
				m.activate("start")
			default:
				m, _ = update(m, key(action))
			}
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
				t.Fatal("leaving the rules query did not cancel it")
			}
			cached, stoppedGeneration := m.rules.Snapshot, m.rules.Generation
			if !m.rules.Received || cached.State != "ready" {
				t.Fatal("canceling the rules query discarded its previous observation")
			}
			late := <-done
			m, _ = update(m, late)
			if !m.rules.Received || m.rules.Generation != stoppedGeneration || !reflect.DeepEqual(m.rules.Snapshot, cached) {
				t.Fatal("canceled result changed the cached rules observation")
			}
		})
	}
}

func TestRulesEmptyFailuresAndRecoveryDoNotShowOldRows(t *testing.T) {
	for _, state := range []string{"uninstalled", "unsupported", "stopped", "unavailable", "empty", "error"} {
		t.Run(state, func(t *testing.T) {
			m := rulesModel(t, &fakeBackend{})
			m.rules.Pending = true
			result := rules.ReadResult{Generation: m.rules.Generation, Snapshot: app.RuleSnapshot{State: state, Error: "diagnostic fixture"}}
			if state == "empty" {
				result.Snapshot = app.RuleSnapshot{State: "ready", Rules: []controller.Rule{}}
			}
			if state == "error" {
				result.Err = errors.New("query interrupted")
			}
			m, _ = update(m, result)
			if len(m.rules.List(m.coreListIdle()).Rows) != 0 || strings.Contains(ansi.Strip(m.screen), "one.example.invalid") {
				t.Fatal("unavailable/empty query displayed stale data")
			}
			if state == "empty" && !strings.Contains(ansi.Strip(m.screen), "No effective rules") {
				t.Fatal("valid empty rules did not have a distinct status")
			}
			request := m.applyRuleAction(rules.Action{Retry: true})
			if request == nil || !m.rules.Pending {
				t.Fatal("manual retry unavailable")
			}
			m, _ = update(m, rules.ReadResult{Generation: m.rules.Generation, Snapshot: app.RuleSnapshot{State: "ready", Rules: sampleRules()}})
			if m.rulesView().CountLabel() != "3" || len(m.rules.List(m.coreListIdle()).Rows) != 3 {
				t.Fatal("fresh rules did not recover from failure")
			}
		})
	}
}

func TestRulesKeyboardMouseAndResponsiveFocus(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {120, 32}, {100, 28}, {100, 20}, {80, 24}, {60, 20}, {120, 18}, {20, 7}, {5, 2}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m := rulesModel(t, &fakeBackend{})
			m.rules.Snapshot.Rules = nil
			for i := 0; i < 50; i++ {
				m.rules.Snapshot.Rules = append(m.rules.Snapshot.Rules, controller.Rule{Index: i, Type: "DomainSuffix", Payload: strings.Repeat("中文长规则/", 30), Proxy: "PROXY", Size: -1})
			}
			m.reconcileRules()
			m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			for i := 0; i < 30; i++ {
				m, _ = update(m, special(tea.KeyDown))
			}
			assertScreen(t, m, size[0], size[1])
			if size[0] >= 20 && size[1] >= 8 && !hasAction(m.targets, "rule.30") {
				t.Fatal("selected rule scrolled outside the viewport")
			}
			if frame.SidebarVisible(size[0], size[1]) {
				if !hasAction(m.targets, "nav.rules") || !strings.Contains(ansi.Strip(m.screen), "Rules") {
					t.Fatal("sidebar core summary covered Rules navigation")
				}
			}
			m, _ = update(m, special(tea.KeyEnter))
			assertScreen(t, m, size[0], size[1])
			m, _ = update(m, special(tea.KeyEscape))
			if m.rules.Expanded != "" {
				t.Fatal("tiny rules expansion could not be collapsed")
			}
		})
	}
	m := rulesModel(t, &fakeBackend{})
	m.rules.Snapshot.Rules[1].Proxy = strings.Repeat("long-target-", 10)
	m.reconcileRules()
	m, _ = clickTarget(t, m, "rule.1")
	if m.rules.Expanded != "" || m.focus != "rule.1" || m.rules.Selected != rules.Identity(m.rules.Snapshot.Rules[1]) {
		t.Fatal("mouse click did not select its rule in the list")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.rules.Expanded != rules.Identity(m.rules.Snapshot.Rules[1]) {
		t.Fatal("Enter did not open the clicked rule")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.rules.Expanded != "" {
		t.Fatal("Enter did not collapse its inline expansion")
	}
}

func TestRulesNavigationMatchesMenuShortcuts(t *testing.T) {
	m := rulesModel(t, &fakeBackend{})
	for _, item := range []struct{ key, page string }{{"1", "overview"}, {"2", "proxies"}, {"3", "profiles"}, {"4", "connections"}, {"5", "rules"}, {"6", "logs"}, {"7", "settings"}} {
		m, _ = update(m, key(item.key))
		if m.page != item.page {
			t.Fatalf("%s went to %s", item.key, m.page)
		}
	}
}

func TestRulesInlineExpansionWrapsFullPayloadAndKeepsListControls(t *testing.T) {
	m := rulesModel(t, &fakeBackend{})
	m.width, m.height = 80, 24
	r := sampleRules()[0]
	r.Payload = strings.Repeat("中文规则🚀", 35) + "tail.example.invalid"
	m.rules.Snapshot.Rules[0] = r
	m.reconcileRules()
	m.layout()
	if target := findTarget(t, m, "rule.0"); target.H != 2 {
		t.Fatal("collapsed rule wrapped without an explicit expansion")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.rules.Expanded != rules.Identity(r) || m.focus != "rule.0" || !hasAction(m.targets, "rules.search") || hasAction(m.targets, "rules.back") {
		t.Fatal("expansion did not remain within the list")
	}
	width := dashboardBodyWidth(m.dashboardOptions())
	body, targets := bodyText(m.rulesView().Window(width, 0, -1).Block)
	var expanded layout.Region
	for _, target := range targets {
		if target.ID == "rule.0" {
			expanded = target
		}
	}
	if expanded.H < 4 {
		t.Fatal("long payload did not expand to multiple lines")
	}
	var complete strings.Builder
	rows := strings.Split(body, "\n")[expanded.Y : expanded.Y+expanded.H]
	if !strings.Contains(ansi.Strip(rows[0]), r.Proxy) {
		t.Fatal("expanding a long condition pushed the target below the viewport")
	}
	for _, line := range rows[1:] {
		complete.WriteString(strings.TrimSpace(ansi.Strip(ansi.Cut(line, 5, width-1))))
	}
	if complete.String() != r.Payload {
		t.Fatalf("wrapped expansion changed its payload: %q", complete.String())
	}
	m, _ = update(m, special(tea.KeyDown))
	if m.focus != "rule.1" || m.rules.Expanded == rules.Identity(sampleRules()[1]) {
		t.Fatal("moving selection automatically expanded the next rule")
	}
	m, _ = update(m, key("/"), paste("needle"))
	if m.rules.Expanded != "" || len(m.rules.List(m.coreListIdle()).Rows) != 1 {
		t.Fatal("filtering away an expanded rule retained its expansion")
	}
}
