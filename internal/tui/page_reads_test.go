package tui

import (
	"context"
	"fmt"
	"testing"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/pages/rules"
)

func TestPageRuntimeStoppedSessionKeepsCacheAndRejectsCanceledResult(t *testing.T) {
	m := runtimeModel(t, &fakeBackend{})
	m.runtime.snapshot, m.runtime.received = liveRuntime(), true
	m.runtime.active, m.runtime.pending, m.runtime.generation = true, true, 10
	ctx, cancel := context.WithCancel(t.Context())
	m.runtime.cancel = cancel
	m.connections.Search.SetValue("keep query")
	m.stopRuntime()
	if ctx.Err() == nil || m.runtime.active || m.runtime.pending || !m.runtime.received || m.runtime.snapshot.State != "ready" {
		t.Fatal("leaving runtime did not cancel its request while retaining the observation")
	}
	m.acceptRuntime(runtimeResultMsg{generation: 10, events: fixtureRuntimeEvents(app.RuntimeSnapshot{State: "stopped"}, 1)})
	if m.runtime.snapshot.State != "ready" || m.connections.Search.Value() != "keep query" {
		t.Fatal("late canceled runtime result replaced cached state")
	}
	m.page, m.width = "connections", 80
	request := m.syncRuntime()
	if request == nil || !m.runtime.pending || !m.runtime.received || m.runtime.snapshot.State != "ready" {
		t.Fatal("returning runtime did not refresh independently of its usable cache")
	}
	m.stopRuntime()
}

func TestPageRulesDepartureKeepsCacheAndRejectsCanceledResult(t *testing.T) {
	m := rulesModel(t, &fakeBackend{})
	m.rules.Pending, m.rules.Generation = true, 10
	ctx, cancel := context.WithCancel(t.Context())
	m.rules.Cancel = cancel
	m.rules.Search.SetValue("keep query")
	m.rules.Stop()
	if ctx.Err() == nil || m.rules.Active || m.rules.Pending || !m.rules.Received || m.rules.Snapshot.State != "ready" {
		t.Fatal("leaving rules did not cancel its request while retaining the observation")
	}
	m.acceptRules(rules.ReadResult{Generation: 10, Snapshot: app.RuleSnapshot{State: "stopped"}})
	if m.rules.Snapshot.State != "ready" || m.rules.Search.Value() != "keep query" {
		t.Fatal("late canceled rules result replaced cached state")
	}
	request := m.syncRules()
	if request == nil || !m.rules.Pending || !m.rules.Received {
		t.Fatal("returning rules hid the cache while refreshing")
	}
	m.applyRuleAction(rules.Action{Retry: true})
	if !m.rules.Received || m.rules.Snapshot.State != "ready" {
		t.Fatal("explicit reread discarded a usable same-source observation")
	}
	m.rules.Stop()
}

func TestPageConnectionRefreshKeepsStableFocusAndScroll(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{})
	m.connections.Selected, m.focus, m.scroll = "second", "connection.second", 20
	m.connections.SelectedIndex = 1
	m.reconcileConnections()
	if m.focus != "connection.second" || m.scroll != 20 {
		t.Fatal("unchanged connection refresh moved the viewport")
	}
	m.scroll = 0
	m.runtime.snapshot.Connections.Connections = append(m.runtime.snapshot.Connections.Connections, fixtureConnection("newest", "new.example.invalid", 2))
	m.reconcileConnections()
	if m.focus != "connection.second" || m.scroll != 0 || m.connections.SelectedIndex != 2 {
		t.Fatal("connection insertion stole selection or scrolled content")
	}
	m.runtime.snapshot.Connections.Connections = m.runtime.snapshot.Connections.Connections[:1]
	m.reconcileConnections()
	if m.connections.Selected != "first" || m.focus != "connection.first" {
		t.Fatal("removed connection did not choose the closest surviving position")
	}
	m.page, m.focus, m.scroll = "settings", "connection.second", 30
	m.reconcileConnections()
	if m.focus != "connection.second" || m.scroll != 30 {
		t.Fatal("off-page connection refresh changed another page's focus or scroll")
	}
}

func TestPageRuleRefreshKeepsStableFocusAndScroll(t *testing.T) {
	m := rulesModel(t, &fakeBackend{})
	m.rules.Selected, m.focus, m.scroll = rules.Identity(sampleRules()[2]), "rule.2", 20
	m.rules.SelectedIndex = 2
	m.reconcileRules()
	if m.focus != "rule.2" || m.scroll != 20 || m.rules.SelectedIndex != 2 {
		t.Fatal("unchanged rule refresh moved the viewport")
	}
	m.rules.Snapshot.Rules = m.rules.Snapshot.Rules[:2]
	m.reconcileRules()
	if m.rules.Selected != rules.Identity(sampleRules()[1]) || m.focus != "rule.1" {
		t.Fatal("removed rule did not choose the closest surviving position")
	}
	m.page, m.focus, m.scroll = "settings", "rule.2", 30
	m.reconcileRules()
	if m.focus != "rule.2" || m.scroll != 30 {
		t.Fatal("off-page rule refresh changed another page's focus or scroll")
	}
}

func TestPageRuleReorderingKeepsKeyboardFocusVisible(t *testing.T) {
	m := rulesModel(t, &fakeBackend{})
	m.width, m.height = 80, 24
	var fresh []controller.Rule
	for index := 0; index < 35; index++ {
		fresh = append(fresh, controller.Rule{Index: 100 + index, Type: "Domain", Payload: fmt.Sprintf("new-%d.example.invalid", index), Proxy: "DIRECT"})
	}
	fresh = append(fresh, sampleRules()[0])
	m.rules.Pending = true
	m.acceptRules(rules.ReadResult{Generation: m.rules.Generation, Snapshot: app.RuleSnapshot{State: "ready", Rules: fresh}})
	m.layout()
	if m.focus != "rule.0" || !hasAction(m.targets, "rule.0") {
		t.Fatal("inserting rules before the selected item hid keyboard focus")
	}
	scroll := m.scroll
	m.rules.Pending = true
	m.acceptRules(rules.ReadResult{Generation: m.rules.Generation, Snapshot: app.RuleSnapshot{State: "ready", Rules: fresh}})
	if m.scroll != scroll {
		t.Fatal("unchanged rule refresh moved an already visible focus")
	}
}

func TestPageDetailsReturnToRememberedListScroll(t *testing.T) {
	t.Run("connections", func(t *testing.T) {
		m := connectionsModel(t, &fakeBackend{})
		// Use a scrollable list whose selected row is actually visible at the
		// remembered offset; the two-row fixture cannot have a scroll of eight.
		m.runtime.snapshot.Connections.Connections = nil
		for index := range 30 {
			m.runtime.snapshot.Connections.Connections = append(m.runtime.snapshot.Connections.Connections, fixtureConnection(fmt.Sprintf("connection-%02d", index), "example.invalid", 30-index))
		}
		m.scroll = 8
		m.connectionActivate("connection.connection-08")
		if m.connections.Detail == nil || m.scroll != 8 {
			t.Fatal("connection details did not open")
		}
		m.connectionActivate("conn.back")
		if m.scroll != 8 || m.focus != "connection.connection-08" || m.connections.Detail != nil {
			t.Fatal("returning from connection details lost the list position")
		}
	})
	t.Run("rules", func(t *testing.T) {
		m := rulesModel(t, &fakeBackend{})
		for index := 3; index < 35; index++ {
			m.rules.Snapshot.Rules = append(m.rules.Snapshot.Rules, controller.Rule{Index: index, Type: "Domain", Payload: "example.invalid", Proxy: "DIRECT", Size: -1})
		}
		m.rules.Snapshot.Rules[8].Type, m.rules.Snapshot.Rules[8].Size = "RuleSet", 12
		m.selectRule("rule.8")
		m.scroll = 8
		m.applyRuleAction(m.rulesView().Activate("rule.8"))
		if m.rules.Expanded != rules.Identity(m.rules.Snapshot.Rules[8]) || m.focus != "rule.8" || m.scroll != 8 {
			t.Fatal("inline expansion lost the list position")
		}
		m.applyRuleAction(m.rulesView().Activate("rule.8"))
		if m.scroll != 8 || m.focus != "rule.8" || m.rules.Expanded != "" {
			t.Fatal("collapsing an inline rule lost the list position")
		}
	})
}

func TestPageEmptyListsRecoverToSafeContentFocus(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{})
	m.runtime.snapshot.Connections.Connections = nil
	m.reconcileConnections()
	assertFocus(t, m, "content")
	r := rulesModel(t, &fakeBackend{})
	r.rules.Snapshot.Rules = nil
	r.reconcileRules()
	if r.focus != "content" {
		t.Fatal("empty rules focused a search or mutation control")
	}
}

func TestPageLogsDepartureKeepsPauseQueryAndHistory(t *testing.T) {
	m := logsModel()
	m.logs.Append(controller.LogEntry{Level: "info", Message: "retained"})
	setLogQuery(&m, "retained")
	m.syncRuntime()
	primeLogRuntime(&m)
	defer m.stopRuntime()
	pauseLogFixture(&m)
	before := logReadingView(m)
	ctx, generation := m.runtime.ctx, m.runtime.generation
	m.browsePage("settings")
	if m.syncRuntime() != nil || ctx.Err() != nil {
		t.Fatal("leaving logs interrupted the session")
	}
	acceptLogFixture(&m, generation, controller.LogEntry{Message: "received while away"})
	m.browsePage("logs")
	if m.syncRuntime() != nil || !m.logs.Reading().Paused || logReadingView(m) != before || m.logs.Filters().Query != "retained" || m.logs.Reading().Retained != 2 || m.logs.Reading().Frozen != 1 {
		t.Fatal("returning to logs replaced the session, resumed display or lost history")
	}
}
