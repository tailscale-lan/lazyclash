package tui

import (
	"context"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/panels/providers"

	"github.com/nelvko/lazyclash/internal/tui/pages/rules"
)

func TestRulesReadOnPageEntryAndSettleWithoutPolling(t *testing.T) {
	reads := 0
	b := &fakeBackend{rules: func(ctx context.Context) (app.RuleSnapshot, error) {
		reads++
		return app.RuleSnapshot{State: "ready", Rules: sampleRules()}, ctx.Err()
	}}
	m := runtimeModel(t, b)
	m.page = "overview"
	if m.syncRules() != nil || reads != 0 {
		t.Fatal("starting outside the Rules page prefetched the rule list")
	}
	m.page = "rules"
	request := m.syncRules()
	if request == nil || m.syncRules() != nil {
		t.Fatal("entering Rules did not start exactly one finite read")
	}
	if !m.acceptRules(request().(rules.ReadResult)) {
		t.Fatal("current rule observation was rejected")
	}
	for range 20 {
		if m.syncRules() != nil {
			t.Fatal("remaining on Rules scheduled another read without a change")
		}
	}
	if reads != 1 {
		t.Fatalf("unchanged page read rules %d times", reads)
	}
	m.rules.Search.SetValue("needle")
	m.reconcileRules()
	m.rules.Expanded = m.rules.Selected
	selected, expanded := m.rules.Selected, m.rules.Expanded
	m.page = "connections"
	if m.syncRules() != nil || !m.rules.Received {
		t.Fatal("leaving Rules discarded its usable cache or started a read")
	}
	m.page = "rules"
	request = m.syncRules()
	if request == nil {
		t.Fatal("returning to Rules did not request its current contents")
	}
	m.acceptRules(request().(rules.ReadResult))
	if reads != 2 || m.rules.Search.Value() != "needle" || m.rules.Selected != selected || m.rules.Expanded != expanded {
		t.Fatal("returning to Rules lost its query or current expansion")
	}
	m.rules.Stop()
}

func TestRulesRefreshWhenAppliedConfigurationOrProcessChanges(t *testing.T) {
	for _, change := range []struct {
		name   string
		mutate func(*app.Snapshot)
	}{
		{"configuration applied", func(s *app.Snapshot) { s.Generation = "generation-2" }},
		{"applied profile switched", func(s *app.Snapshot) { s.Applied = "other" }},
		{"core restarted", func(s *app.Snapshot) { s.Service.PID++ }},
		{"process ID reused", func(s *app.Snapshot) { s.Service.StartTimestampMonotonic++ }},
	} {
		t.Run(change.name, func(t *testing.T) {
			reads := 0
			b := &fakeBackend{rules: func(ctx context.Context) (app.RuleSnapshot, error) {
				reads++
				return app.RuleSnapshot{State: "ready", Rules: sampleRules()}, ctx.Err()
			}}
			m := runtimeModel(t, b)
			m.page = "rules"
			m.snapshot.Generation, m.snapshot.Applied = "generation-1", "work"
			m.snapshot.Service.PID, m.snapshot.Service.StartTimestampMonotonic = 123, 1000
			m.acceptRules(m.syncRules()().(rules.ReadResult))
			change.mutate(&m.snapshot)
			request := m.syncRules()
			if request == nil || m.syncRules() != nil {
				t.Fatal("changed source did not start exactly one replacement read")
			}
			m.acceptRules(request().(rules.ReadResult))
			if reads != 2 || m.syncRules() != nil {
				t.Fatalf("source transition did not settle after one read: reads=%d", reads)
			}
			m.rules.Stop()
		})
	}
}

func TestRulesMetadataChangesDoNotRefreshTheRunningRuleList(t *testing.T) {
	b := &fakeBackend{rules: func(ctx context.Context) (app.RuleSnapshot, error) {
		return app.RuleSnapshot{State: "ready", Rules: sampleRules()}, ctx.Err()
	}}
	m := runtimeModel(t, b)
	m.page = "rules"
	m.snapshot.Generation, m.snapshot.Applied = "generation-1", "work"
	m.snapshot.Service.PID, m.snapshot.Service.StartTimestampMonotonic = 123, 1000
	m.snapshot.Service.StartedAt = time.Now().Add(-time.Minute)
	m.acceptRules(m.syncRules()().(rules.ReadResult))
	// Downloading a newer subscription changes its draft metadata and pending
	// flag, while the published generation and running process stay the same.
	m.snapshot.ProfilePending = true
	m.snapshot.AppliedName = "renamed profile"
	m.snapshot.ProfileDetails = []app.ProfileInfo{{ID: "work", Name: "renamed profile"}}
	m.snapshot.Service.StartedAt = m.snapshot.Service.StartedAt.Add(time.Millisecond)
	m.snapshot.ServiceObservedAt = time.Now()
	if m.syncRules() != nil {
		t.Fatal("draft/profile metadata or a reconstructed uptime anchor reloaded running rules")
	}
	m.rules.Stop()
}

func TestRulesSourceChangeCancelsInflightReadAndRejectsItsResult(t *testing.T) {
	var requests []context.Context
	b := &fakeBackend{rules: func(ctx context.Context) (app.RuleSnapshot, error) {
		requests = append(requests, ctx)
		return app.RuleSnapshot{State: "ready", Rules: sampleRules()}, nil
	}}
	m := runtimeModel(t, b)
	m.page = "rules"
	m.snapshot.Generation = "generation-1"
	oldRequest := m.syncRules()
	old := oldRequest().(rules.ReadResult)
	m.snapshot.Generation = "generation-2"
	m.acceptRules(old)
	if m.rules.Received || !m.rules.Pending {
		t.Fatal("a stale result was accepted before the new source read was scheduled")
	}
	currentRequest := m.syncRules()
	if currentRequest == nil || requests[0].Err() == nil {
		t.Fatal("a new applied configuration did not cancel the old rule request")
	}
	m.acceptRules(old)
	if m.rules.Received || !m.rules.Pending {
		t.Fatal("a result from the previous applied configuration was published")
	}
	m.acceptRules(currentRequest().(rules.ReadResult))
	if !m.rules.Received || m.rules.Pending || len(m.rules.List(m.coreListIdle()).Rows) != len(sampleRules()) {
		t.Fatal("the current configuration could not publish its rule observation")
	}
	m.rules.Stop()
}

func TestRulesManualReloadKeepsTheCurrentListWhileReading(t *testing.T) {
	for _, trigger := range []tea.KeyPressMsg{key("g"), {Code: 'r', Mod: tea.ModCtrl}} {
		t.Run(trigger.String(), func(t *testing.T) {
			m := rulesMouseModel(t, 60, 160, 45)
			m.syncRuntime()
			b := m.backend.(*fakeBackend)
			fresh := m.rules.Snapshot
			b.rules = func(ctx context.Context) (app.RuleSnapshot, error) { return fresh, ctx.Err() }
			m.rules.Search.SetValue("中文")
			m.rules.Selected = rules.Identity(fresh.Rules[40])
			m.rules.Expanded, m.focus = m.rules.Selected, "rule.40"
			m.revealRule()
			m.layout()
			scroll, selected, expanded := m.scroll, m.rules.Selected, m.rules.Expanded
			m, request := update(m, trigger)
			if request == nil || !m.rules.Pending || !m.rules.Received || len(m.rules.List(m.coreListIdle()).Rows) != 60 || m.scroll != scroll {
				t.Fatal("manual reload hid or moved its usable rule observation")
			}
			m, _ = update(m, request())
			if m.rules.Pending || m.rules.Search.Value() != "中文" || m.rules.Selected != selected || m.rules.Expanded != expanded || m.scroll != scroll {
				t.Fatal("manual reload changed the query, selected rule, expansion or scroll")
			}
			m.rules.Stop()
		})
	}
}

func TestRulesProviderCompletionAfterPanelCloseRefreshesOnlyItsCurrentCore(t *testing.T) {
	for _, current := range []bool{false, true} {
		t.Run(map[bool]string{false: "old core", true: "current core"}[current], func(t *testing.T) {
			reads := 0
			b := &fakeBackend{rules: func(ctx context.Context) (app.RuleSnapshot, error) {
				reads++
				return app.RuleSnapshot{State: "ready", Rules: sampleRules()}, ctx.Err()
			}}
			m := rulesModel(t, b)
			m.rules.Stop()
			m.acceptRules(m.syncRules()().(rules.ReadResult))
			// An update may have reached Mihomo before closing the panel canceled
			// its client request. Its row completion is stale, but this core's
			// effective rule observation must still be invalidated.
			source := m.providerFrame().Source
			if !current {
				source.Generation += "-stale"
			}
			m.providersOpen = false
			m.updateProviders(providers.UpdateResult{Kind: providers.Rules, Source: source})
			request := m.syncRules()
			if !current {
				if request != nil || !m.rules.Active || reads != 1 {
					t.Fatal("an old core's provider completion invalidated current effective rules")
				}
				return
			}
			if request == nil || m.syncRules() != nil {
				t.Fatal("provider completion after closing its panel did not start exactly one rule read")
			}
			m.acceptRules(request().(rules.ReadResult))
			if reads != 2 || m.syncRules() != nil {
				t.Fatal("provider-triggered rule refresh did not settle after completion")
			}
			m.rules.Stop()
		})
	}
}

func TestRulesRuntimeAvailabilityTransitionsInvalidateOnce(t *testing.T) {
	reads := 0
	observed := app.RuleSnapshot{State: "ready", Rules: sampleRules()}
	b := &fakeBackend{rules: func(ctx context.Context) (app.RuleSnapshot, error) {
		reads++
		return observed, ctx.Err()
	}}
	m := runtimeModel(t, b)
	m.page = "rules"
	m.acceptRules(m.syncRules()().(rules.ReadResult))
	m.snapshot.ServiceError = "fixture owner inspection failed"
	observed = app.RuleSnapshot{State: "unavailable", Error: "fixture owner inspection failed"}
	request := m.syncRules()
	if request == nil || m.rules.Received || len(m.rules.List(m.coreListIdle()).Rows) != 0 {
		t.Fatal("lost process observation kept a ready rule list")
	}
	m.acceptRules(request().(rules.ReadResult))
	m.snapshot.ServiceError = "fixture owner inspection still failing with another message"
	m.snapshot.APIError = "an independent proxy query failed"
	if m.syncRules() != nil || reads != 2 || m.rules.Snapshot.State != "unavailable" {
		t.Fatal("diagnostic wording or an independent API failure retriggered rule reads")
	}
	m.snapshot.ServiceError = ""
	observed = app.RuleSnapshot{State: "ready", Rules: sampleRules()}
	request = m.syncRules()
	if request == nil {
		t.Fatal("restored process observation did not recover its rules")
	}
	m.acceptRules(request().(rules.ReadResult))
	m.snapshot.APIError = "another independent proxy query failure"
	if reads != 3 || m.syncRules() != nil || len(m.rules.List(m.coreListIdle()).Rows) != len(sampleRules()) {
		t.Fatal("recovered rules failed to settle independently of proxy API observations")
	}
	m.rules.Stop()
}
