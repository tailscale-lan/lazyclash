package overview

import (
	"context"
	"errors"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/service"
)

func TestOverviewIPRefreshLifecycle(t *testing.T) {
	info := netprobe.IPInfo{IP: "203.0.113.1"}
	var lookupErr error
	lookup := func(ctx context.Context) (netprobe.IPInfo, error) {
		if ctx.Err() != nil {
			return netprobe.IPInfo{}, ctx.Err()
		}
		if lookupErr != nil {
			return netprobe.IPInfo{}, lookupErr
		}
		return info, nil
	}
	var m Model
	active := true
	snapshot := app.Snapshot{
		Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active", PID: 12},
		Mode: app.ModeStatus{Actual: "rule"}, Groups: []controller.Group{{Name: "PROXY", Now: "A"}},
	}
	m.ObserveRoute(snapshot)
	sync := func(force bool) tea.Cmd { return m.SyncIP(t.Context(), lookup, snapshot, true, active, false, force) }

	first := sync(false)
	if first == nil || sync(true) != nil {
		t.Fatal("the automatic lookup should run once without blocking the overview")
	}
	m.AcceptIP(first().(IPResult))
	active = false
	sync(false)
	active = true
	if sync(false) != nil || m.ipInfo.info != info {
		t.Fatal("a brief visit to another page should keep the current observation")
	}

	m.ipInfo.checkedAt = time.Now().Add(-24 * time.Hour)
	if sync(false) != nil {
		t.Fatal("an unchanged route should not poll for IP info")
	}
	pending := sync(true)
	if pending == nil {
		t.Fatal("manual refresh should start a new lookup")
	}
	s := snapshot
	s.Groups = []controller.Group{{Name: "PROXY", Now: "B"}}
	snapshot = s
	m.ObserveRoute(snapshot)
	current := sync(false)
	if current == nil || m.ipInfo.info.IP != "" {
		t.Fatal("changing the selected node should replace the in-flight lookup")
	}
	stale := pending().(IPResult)
	if !errors.Is(stale.err, context.Canceled) {
		t.Fatal("the previous route's lookup was not canceled")
	}
	// A completed request may already be queued when cancellation reaches it.
	stale.err, stale.info = nil, netprobe.IPInfo{IP: "203.0.113.99"}
	m.AcceptIP(stale)
	if !m.ipInfo.loading || m.ipInfo.failed || m.ipInfo.info.IP != "" {
		t.Fatal("a late result from the previous route replaced the current request")
	}
	lookupErr = errors.New("offline")
	m.AcceptIP(current().(IPResult))
	if !m.ipInfo.failed || sync(false) != nil {
		t.Fatal("a failed lookup should wait for a new route or a manual retry")
	}
	retry := sync(true)
	if retry == nil {
		t.Fatal("the refresh action should allow an immediate retry")
	}
	active = false
	sync(false)
	active = true
	if sync(false) != nil || !m.ipInfo.failed {
		t.Fatal("leaving during a retry should retain the last known failure")
	}
	lookupErr = nil
	retry = sync(true)
	m.AcceptIP(retry().(IPResult))
	m.AcceptIP(stale)
	if m.ipInfo.info != info || m.ipInfo.failed {
		t.Fatal("a late response replaced the successful retry")
	}

	snapshot.Service.PID++
	pending = sync(false)
	if pending == nil || m.ipInfo.info.IP != "" {
		t.Fatal("a restarted core inherited the previous IP")
	}
	active = false
	if sync(false) != nil || !errors.Is(pending().(IPResult).err, context.Canceled) {
		t.Fatal("leaving the overview should cancel an in-flight lookup")
	}
	active = true
	snapshot.Service.Active = false
	if sync(true) != nil || m.ipInfo.loading || m.ipInfo.info.IP != "" {
		t.Fatal("a stopped core should have no exit IP or active request")
	}
}

func TestOverviewIPQueriesLatestObservedRouteOnReturn(t *testing.T) {
	queries := 0
	lookup := func(context.Context) (netprobe.IPInfo, error) {
		queries++
		return netprobe.IPInfo{IP: "203.0.113.7"}, nil
	}
	var m Model
	var snapshot app.Snapshot
	active := true
	sync := func(force bool) tea.Cmd { return m.SyncIP(t.Context(), lookup, snapshot, true, active, false, force) }
	s := app.Snapshot{
		Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active", PID: 12},
		Mode: app.ModeStatus{Actual: "rule"}, Applied: "work", AppliedRecipeHash: "revision-1",
		Groups: []controller.Group{{Name: "Office", Now: "A"}},
	}
	snapshot = s
	m.ObserveRoute(snapshot)
	query := func(want int) {
		t.Helper()
		cmd := sync(false)
		if cmd == nil {
			t.Fatal("expected an automatic exit IP lookup")
		}
		m.AcceptIP(cmd().(IPResult))
		if queries != want || sync(false) != nil {
			t.Fatalf("expected exactly %d queries, got %d", want, queries)
		}
	}
	query(1)

	s.Generation = "settings-only"
	snapshot = s
	m.ObserveRoute(snapshot)
	incomplete := s
	incomplete.APIError, incomplete.Groups = "temporarily unavailable", nil
	snapshot = incomplete
	m.ObserveRoute(snapshot)
	snapshot = s
	m.ObserveRoute(snapshot)
	if sync(false) != nil || m.ipInfo.info.IP == "" {
		t.Fatal("an unrelated setting or temporary control API error invalidated the exit IP")
	}
	active = false
	s.Groups = []controller.Group{{Name: "Office", Now: "B"}}
	snapshot = s
	m.ObserveRoute(snapshot)
	s.Mode.Actual = "global"
	snapshot = s
	m.ObserveRoute(snapshot)
	if sync(false) != nil || m.ipInfo.info.IP != "" {
		t.Fatal("route changes away from the overview must discard the old result and defer the lookup")
	}
	active = true
	query(2)

	s.Applied = "home"
	incomplete = s
	incomplete.APIError, incomplete.Groups = "proxy groups unavailable", nil
	snapshot = incomplete
	m.ObserveRoute(snapshot)
	query(3)
	snapshot = s
	m.ObserveRoute(snapshot)
	if sync(false) != nil {
		t.Fatal("learning the new subscription's group list should not repeat its lookup")
	}
	s.AppliedRecipeHash = "revision-2"
	snapshot = s
	m.ObserveRoute(snapshot)
	query(4)
}
