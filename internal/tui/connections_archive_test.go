package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func archiveFixture(t *testing.T, b *fakeBackend) (Model, controller.Connection) {
	t.Helper()
	m := connectionsModel(t, b)
	m.notification.Items = nil
	base := liveRuntime()
	base.ObservedAt = time.Now().Add(-3 * time.Second)
	base.Service.PID = 101
	first, second := fixtureConnection("first", "one.example.invalid", 1), fixtureConnection("second", "two.example.invalid", 0)
	base.Connections.Connections = []controller.Connection{first, second}
	m.runtime.snapshot = base
	m.observeConnections(base.ObservedAt)
	next := base
	next.ObservedAt = base.ObservedAt.Add(time.Second)
	next.Connections = &controller.ConnectionSnapshot{UploadTotal: base.Connections.UploadTotal, DownloadTotal: base.Connections.DownloadTotal, Connections: []controller.Connection{second}}
	m.runtime.snapshot = next
	m.observeConnections(next.ObservedAt)
	m.layout()
	return m, first
}

func archiveObserve(m *Model, connections []controller.Connection, at time.Time) {
	snapshot := m.runtime.snapshot
	snapshot.ObservedAt = at
	snapshot.Connections = &controller.ConnectionSnapshot{UploadTotal: snapshot.Connections.UploadTotal, DownloadTotal: snapshot.Connections.DownloadTotal, Connections: connections}
	m.runtime.snapshot = snapshot
	m.observeConnections(at)
	m.layout()
}

func TestConnectionsInactiveListKeepsSearchAndArchiveWithoutLiveSample(t *testing.T) {
	for _, installed := range []bool{true, false} {
		m, archived := archiveFixture(t, &fakeBackend{})
		m.width, m.height = 160, 40
		// A service observation can arrive before the runtime feed clears its
		// previous sample. The archive already contains one completed request.
		m.snapshot.Installed = installed
		m.snapshot.Service.State, m.snapshot.Service.Active = "inactive", false
		m.layout()
		toolbar := ansi.Strip(strings.Join(m.connectionView().Toolbar(130, m.connectionView().ToolbarRows(130)).Lines, "\n"))
		if !strings.Contains(toolbar, m.tr("connections.tab_active")+" --") || !strings.Contains(toolbar, m.tr("connections.tab_closed")+" 1") ||
			!hasAction(m.targets, "conn.search") || !hasAction(m.targets, "conn.closed") || len(m.filteredConnections()) != 0 {
			t.Fatalf("inactive list showed a stale sample or lost its controls: %s", toolbar)
		}
		if status, _ := m.connectionView().Status(); status != "" || strings.Count(ansi.Strip(m.connectionTotals(false)), "--") != 2 ||
			m.canCloseAllConnections() || m.canPauseConnections() || m.connectionActive(m.runtime.snapshot.Connections.Connections[0]) {
			t.Fatal("inactive list retained live metrics, status, or actions")
		}
		m.connectionActivate("conn.closed")
		m.connections.Search.SetValue("absent.example.invalid")
		if state := m.connectionsEmptyState(); state.Title != m.tr("connections.no_matches") || state.ActionID != "conn.reset-filter" {
			t.Fatal("searching existing archive records did not distinguish no matches from an empty archive")
		}
		m.connections.Search.SetValue(archived.Metadata.Host)
		if visible := m.filteredConnections(); len(visible) != 1 || visible.At(0).ID != archived.ID {
			t.Fatal("local archive lost its searchable row after live sampling stopped")
		}
	}
}

func TestConnectionsForegroundServiceObservationGuardsLiveSample(t *testing.T) {
	for _, test := range []struct {
		name    string
		update  func(*app.Snapshot)
		visible bool
	}{
		{"same process", func(*app.Snapshot) {}, true},
		{"unreported PID", func(s *app.Snapshot) { s.Service.PID = 0 }, true},
		{"unreported start time", func(s *app.Snapshot) { s.Service.StartTimestampMonotonic = 0 }, true},
		{"failed service", func(s *app.Snapshot) { s.Service.State, s.Service.Active = "failed", false }, false},
		{"service read error", func(s *app.Snapshot) { s.ServiceError = "service query failed" }, false},
		{"new PID", func(s *app.Snapshot) { s.Service.PID++ }, false},
		{"reused PID", func(s *app.Snapshot) { s.Service.StartTimestampMonotonic++ }, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			m, archived := archiveFixture(t, &fakeBackend{})
			m.runtime.snapshot.Service.StartTimestampMonotonic = 1000
			current := m.snapshot
			current.Service, current.ServiceObservedAt = m.runtime.snapshot.Service, time.Now()
			test.update(&current)
			m.adoptSnapshot(current)
			m.layout()
			live := m.runtime.snapshot.Connections.Connections[0]
			if (len(m.filteredConnections()) == 1) != test.visible || m.connectionActive(live) != test.visible ||
				m.canCloseAllConnections() != test.visible || m.canPauseConnections() != test.visible {
				t.Fatal("list or actions used a different observation from the confirmed service")
			}
			if _, known := m.connectionView().TotalCount(); known != test.visible || strings.Contains(ansi.Strip(m.connectionTotals(false)), "--") == test.visible {
				t.Fatal("live counts or totals did not follow the observation")
			}
			if !test.visible {
				m.connectionActivate("conn.close-all")
				if m.connections.Confirming || hasAction(m.targets, "conn.close-all") {
					t.Fatal("the old sample offered to close connections on the current service")
				}
				if status, _ := m.connectionView().Status(); status == m.tr("runtime.status.live") {
					t.Fatal("a superseded connection sample was reported live")
				}
			}
			m.connectionActivate("conn.closed")
			if rows := m.filteredConnections(); len(rows) != 1 || rows.At(0).ID != archived.ID {
				t.Fatal("a foreground service read changed the local archive")
			}
		})
	}
}

func TestConnectionsArchiveTabsSearchAndKeyboardPreserveQuery(t *testing.T) {
	m, first := archiveFixture(t, &fakeBackend{})
	m.connections.Search.SetValue("ONE.EXAMPLE.INVALID")
	m.reconcileConnections()
	m.layout()
	if len(m.filteredConnections()) != 0 {
		t.Fatal("active search unexpectedly matched an archived connection")
	}
	m, _ = clickTarget(t, m, "conn.closed")
	if !m.connections.ClosedView || len(m.filteredConnections()) != 1 || m.filteredConnections().At(0).ID != first.ID || m.connections.Search.Value() != "ONE.EXAMPLE.INVALID" {
		t.Fatal("closed tab did not search archived metadata while retaining the query")
	}
	if hintHasKey(m.contextHelp(), "x") || !strings.Contains(m.contextHelp(), m.tr("navigation.connections.active")) {
		t.Fatal("closed view still advertises actions for live connections")
	}
	findTarget(t, m, "connection."+m.connections.RowKey(first))
	m, _ = update(m, key("v"))
	if m.connections.ClosedView || m.connections.Search.Value() != "ONE.EXAMPLE.INVALID" || len(m.filteredConnections()) != 0 {
		t.Fatal("view toggle did not return to the filtered active list")
	}
	m, _ = update(m, key("v"))
	if !m.connections.ClosedView || len(m.filteredConnections()) != 1 {
		t.Fatal("view toggle could not return to the archive")
	}
}

func TestConnectionsArchiveDetailAlwaysReadonlyWhenIDReappears(t *testing.T) {
	closes := 0
	m, first := archiveFixture(t, &fakeBackend{closeConnection: func(context.Context, string, time.Time) error { closes++; return nil }})
	m.connectionActivate("conn.closed")
	m.layout()
	rowKey := m.connections.RowKey(first)
	m, _ = clickTarget(t, m, "connection."+rowKey)
	if !m.connections.DetailHistorical || m.detailActive() || hasAction(m.targets, "conn.close") {
		t.Fatal("historical details exposed a live close action")
	}
	closedAt := m.connections.DetailClosedAt
	body := strings.Join(m.connectionInspector(false).Lines(60), "\n")
	if closedAt.IsZero() || !strings.Contains(ansi.Strip(body), m.tr("connections.archived_hint")) {
		t.Fatal("historical details lost their observed close time or last-sample explanation")
	}
	replacement := first
	replacement.Start = first.Start.Add(time.Hour)
	replacement.Metadata.Host = "replacement.example.invalid"
	archiveObserve(&m, []controller.Connection{replacement}, time.Now().Add(-time.Second))
	if !m.connections.DetailHistorical || !m.connections.Detail.Start.Equal(first.Start) || m.connections.Detail.Metadata.Host != first.Metadata.Host || !m.connections.DetailClosedAt.Equal(closedAt) || m.detailActive() {
		t.Fatal("a reused live ID replaced the historical detail or re-enabled its close action")
	}
	m, _ = update(m, key("x"))
	if cmd := m.connectionActivate("conn.close"); cmd != nil || m.busy || m.connections.Confirming || closes != 0 || hasAction(m.targets, "conn.close") {
		t.Fatal("historical details allowed a close operation")
	}
	m, _ = update(m, key("v"))
	if !m.connections.ClosedView || m.connections.Detail == nil {
		t.Fatal("list-only view shortcut unexpectedly switched an open detail")
	}
}

func TestConnectionsArchiveEndedActiveDetailStaysReadonly(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{})
	at := time.Now().Add(-3 * time.Second)
	m.runtime.snapshot.ObservedAt = at
	m.observeConnections(at)
	rows := append([]controller.Connection(nil), m.runtime.snapshot.Connections.Connections...)
	m.connectionActivate("connection.first")
	archiveObserve(&m, rows[1:], at.Add(time.Second))
	if !m.connections.DetailHistorical || m.detailActive() {
		t.Fatal("ending a viewed active connection did not make its details read only")
	}
	archiveObserve(&m, rows, at.Add(2*time.Second))
	if m.detailActive() || hasAction(m.targets, "conn.close") {
		t.Fatal("a repeated lifetime made an already archived detail actionable")
	}
}

func TestConnectionsArchiveRowsCannotCloseAndUseDistinctKeys(t *testing.T) {
	closes := 0
	m, first := archiveFixture(t, &fakeBackend{closeConnection: func(context.Context, string, time.Time) error { closes++; return nil }})
	m.connectionActivate("conn.closed")
	m.layout()
	if got := m.connections.RowKey(first); got != "closed."+first.ID+"."+first.Start.UTC().Format(time.RFC3339Nano) {
		t.Fatalf("historical row key lost its connection lifetime: %q", got)
	}
	m, _ = update(m, key("x"))
	if m.busy || m.connections.Confirming || closes != 0 {
		t.Fatal("archive list close shortcut reached the core")
	}
}

func TestConnectionsArchivePauseFreezesBothViewsWhileHistoryContinues(t *testing.T) {
	m, first := archiveFixture(t, &fakeBackend{})
	m, _ = update(m, key("p"))
	archiveObserve(&m, nil, time.Now().Add(-time.Second))
	if len(m.connections.Capture.LiveArchive()) != 2 || len(m.connections.Capture.Archive()) != 1 {
		t.Fatal("pause stopped collecting history or exposed new archived rows")
	}
	m.connectionActivate("conn.closed")
	m.layout()
	if list := m.filteredConnections(); len(list) != 1 || list.At(0).ID != first.ID {
		t.Fatal("switching tabs discarded the explicitly frozen history")
	}
	m, _ = update(m, key("p"))
	if m.connections.Capture.Paused() || len(m.connections.Capture.Archive()) != 2 || len(m.filteredConnections()) != 2 {
		t.Fatal("resume did not reveal history collected during pause")
	}
}

func TestConnectionsPausedInspectorOpensLatestMatchingLifetime(t *testing.T) {
	m, _ := archiveFixture(t, &fakeBackend{})
	m.connectionActivate("conn.pause")
	frozenAt := m.connectionNow()
	frozen := m.filteredConnections().At(0)
	current := frozen
	current.Download += 65536
	at := m.runtime.snapshot.ObservedAt.Add(time.Second)
	archiveObserve(&m, []controller.Connection{current}, at)
	if status, _ := m.connectionView().Status(); !strings.Contains(status, frozenAt.Local().Format("15:04:05")) || m.filteredConnections().At(0).Download != frozen.Download {
		t.Fatal("the list did not retain its frozen timestamp and traffic")
	}
	m, _ = clickTarget(t, m, "connection."+frozen.ID)
	if m.focus != "conn.back" || !m.canCloseDetail() || m.connections.Detail.Download != current.Download ||
		!strings.Contains(ansi.Strip(m.screen), m.tr("connections.live")+" · "+m.tr("connections.active")) {
		t.Fatalf("inspector opened with stale counters or state:\n%s", ansi.Strip(m.screen))
	}
	m, _ = update(m, special(tea.KeyEnd), special(tea.KeyTab))
	if m.focus != "conn.close" || !strings.Contains(ansi.Strip(m.screen), m.tr("connections.live")+" · two.example.invalid:443") {
		t.Fatalf("closing a scrolled detail lost its live target:\n%s", ansi.Strip(m.screen))
	}
	m, _ = update(m, special(tea.KeyEscape))
	replacement := current
	replacement.Start = current.Start.Add(time.Second)
	replacement.Download = 1
	archiveObserve(&m, []controller.Connection{replacement}, at.Add(time.Second))
	m, _ = clickTarget(t, m, "connection."+frozen.ID)
	if !m.connections.DetailHistorical || m.connections.Detail.Download != current.Download ||
		m.canCloseDetail() || hasAction(m.targets, "conn.close") || !strings.Contains(ansi.Strip(m.screen), m.tr("connections.archived")) {
		t.Fatalf("inspector failed to resolve the paused lifetime to its last observation:\n%s", ansi.Strip(m.screen))
	}
}

func TestConnectionsArchiveRemainsSearchableWhenCoreUnavailable(t *testing.T) {
	m, first := archiveFixture(t, &fakeBackend{})
	m.runtime.snapshot = app.RuntimeSnapshot{State: "unavailable", Service: m.runtime.snapshot.Service, RunningVersion: m.runtime.snapshot.RunningVersion, ObservedAt: time.Now().Add(-time.Second)}
	m.observeConnections(m.runtime.snapshot.ObservedAt)
	m.connectionActivate("conn.closed")
	m.connections.Search.SetValue("one.example.invalid")
	m.reconcileConnections()
	m.layout()
	if list := m.filteredConnections(); len(list) != 1 || list.At(0).ID != first.ID {
		t.Fatal("temporary unavailability erased or hid known historical connections")
	}
	m, _ = click(m, findTarget(t, m, "connection."+m.connections.RowKey(first)))
	if !m.connections.DetailHistorical || m.detailActive() || hasAction(m.targets, "conn.close") {
		t.Fatal("offline historical detail became actionable")
	}
}

func TestConnectionsArchiveCoreChangeMakesInspectedConnectionReadonly(t *testing.T) {
	closes := 0
	m, _ := archiveFixture(t, &fakeBackend{closeConnection: func(context.Context, string, time.Time) error { closes++; return nil }})
	m, _ = update(m, key("x"))
	if m.connections.Detail == nil || !m.detailActive() {
		t.Fatal("fixture did not open a live connection inspector")
	}
	m.runtime.snapshot.Service.PID = 202
	archiveObserve(&m, m.runtime.snapshot.Connections.Connections, time.Now().Add(-time.Second))
	if cmd := m.connectionActivate("conn.close"); cmd != nil || m.busy || closes != 0 || m.detailActive() || hasAction(m.targets, "conn.close") {
		t.Fatal("a previous core’s inspector could close a connection on the replacement core")
	}
}

func TestConnectionsArchiveTabsLayoutAndSelectionAcrossSizes(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m, first := archiveFixture(t, &fakeBackend{})
			m.locale = i18n.New(language)
			m.connectionActivate("conn.closed")
			for _, size := range [][2]int{{160, 45}, {120, 32}, {80, 24}, {60, 20}, {40, 16}, {20, 7}, {5, 2}, {160, 45}} {
				m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				assertScreen(t, m, size[0], size[1])
				if m.connections.Selected != m.connections.RowKey(first) {
					t.Fatalf("resize %v replaced the selected archived lifetime: %q", size, m.connections.Selected)
				}
				if size[0] < 40 || size[1] < 16 {
					continue
				}
				findTarget(t, m, "connection."+m.connections.RowKey(first))
				active := findTarget(t, m, "conn.active")
				closed := findTarget(t, m, "conn.closed")
				search := findTarget(t, m, "conn.search")
				if size[0] == 160 && (active.X >= closed.X || closed.X+closed.W > search.X) {
					t.Fatalf("tabs do not precede search horizontally: %v %v %v", active, closed, search)
				}
				findTarget(t, m, "conn.clear-history")
			}
		})
	}
}

func TestConnectionsArchiveTabCountsIgnoreQueryAndRepresentUnavailableLiveData(t *testing.T) {
	m, _ := archiveFixture(t, &fakeBackend{})
	m.connections.Search.SetValue("no-match.example.invalid")
	m.reconcileConnections()
	for _, unavailable := range []bool{false, true} {
		if unavailable {
			m.runtime.snapshot = app.RuntimeSnapshot{State: "unavailable", Service: m.runtime.snapshot.Service, RunningVersion: m.runtime.snapshot.RunningVersion, ObservedAt: time.Now().Add(-time.Second)}
			m.observeConnections(m.runtime.snapshot.ObservedAt)
		}
		active := "1"
		if unavailable {
			active = "--"
		}
		bar := m.connectionView().Toolbar(160, m.connectionView().ToolbarRows(160))
		plain := ansi.Strip(strings.Join(bar.Lines, "\n"))
		if !strings.Contains(plain, m.tr("connections.tab_active")+" "+active) || !strings.Contains(plain, m.tr("connections.tab_closed")+" 1") {
			t.Fatalf("tabs used filtered counts or confused unavailable data with zero: %q", plain)
		}
	}
}

func TestConnectionsArchiveViewShortcutRemainsTextInsideSearch(t *testing.T) {
	m, _ := archiveFixture(t, &fakeBackend{})
	m, _ = update(m, key("/"), key("v"))
	if m.connections.ClosedView || !m.connections.Editing || m.connections.Search.Value() != "v" {
		t.Fatal("view shortcut intercepted ordinary search text")
	}
	m, _ = update(m, special(tea.KeyEscape))
	m.connections.Search.Reset()
	m.reconcileConnections()
	m.layout()
	seen := map[string]bool{}
	for range len(m.focusTargets()) + 2 {
		m, _ = update(m, special(tea.KeyTab))
		seen[m.focus] = true
	}
	if !seen["conn.active"] || !seen["conn.closed"] {
		t.Fatal("view tabs are missing from keyboard focus navigation")
	}
}

func TestConnectionsClearHistoryIgnoresFilterAndClearsPausedCopy(t *testing.T) {
	m, _ := archiveFixture(t, &fakeBackend{
		closeConnection:     func(context.Context, string, time.Time) error { t.Fatal("clear called CloseConnection"); return nil },
		closeAllConnections: func(context.Context) error { t.Fatal("clear called CloseAllConnections"); return nil },
	})
	m.connectionActivate("conn.closed")
	m.connectionActivate("conn.pause")
	at := m.runtime.snapshot.ObservedAt.Add(time.Second)
	next := fixtureConnection("next", "next.invalid", 3)
	archiveObserve(&m, []controller.Connection{next}, at)
	m.connections.Search.SetValue("no-match")
	m.reconcileConnections()
	m.layout()
	if got := m.connectionView().SearchCount(true); got != "0 / 1" || len(m.connections.Capture.LiveArchive()) != 2 {
		t.Fatalf("expected a filtered, frozen view and two recorded closures, got %q", got)
	}
	m.focus = "conn.clear-history"
	m.layout()
	if !strings.Contains(ansi.Strip(m.screen), m.tr("connections.clear_history", 2)) ||
		!strings.Contains(m.contextHelp(), m.tr("connections.clear_history_scope")) {
		t.Fatalf("clear action omitted hidden records or scope:\n%s", ansi.Strip(m.screen))
	}
	totals := m.connectionTotals(false)
	m, cmd := clickTarget(t, m, "conn.clear-history")
	if cmd != nil || m.busy || m.connections.Confirming || m.focus != "conn.closed" {
		t.Fatal("clearing history should complete locally and return focus to the closed tab")
	}
	if !m.connections.Capture.Paused() || m.connectionView().SearchCount(true) != "0 / 0" || m.connections.Search.Value() != "no-match" || m.connectionTotals(false) != totals {
		t.Fatal("clearing changed the pause, search or core totals, or retained frozen history")
	}
	if len(m.connections.Capture.LiveArchive()) != 0 || m.pageHeader().enabled("conn.clear-history") || hasAction(m.targets, "conn.close-all") {
		t.Fatal("empty history still has records or a bulk action")
	}
	m.connectionActivate("conn.pause")
	if len(m.connections.Capture.Archive()) != 0 || len(m.connectionSnapshot().Connections) != 1 {
		t.Fatal("resuming restored old records or lost the live connection")
	}
	archiveObserve(&m, nil, at.Add(time.Second))
	entries := m.connections.Capture.Archive()
	if len(entries) != 1 || entries[0].Connection.ID != next.ID || !m.pageHeader().enabled("conn.clear-history") {
		t.Fatal("clearing lost the observation baseline for the next closure")
	}
}

func TestConnectionsClearHistoryOnlyAvailableInClosedList(t *testing.T) {
	m, first := archiveFixture(t, &fakeBackend{})
	if m.pageHeader().owns("conn.clear-history") {
		t.Fatal("active header offered to clear local history")
	}
	m.connectionActivate("conn.clear-history")
	m.connectionActivate("conn.closed")
	if m.pageHeader().owns("conn.close-all") {
		t.Fatal("closed header offered to close live connections")
	}
	m.connectionActivate("conn.close-all")
	if m.connections.Confirming {
		t.Fatal("archive allowed a stale Close all target")
	}
	m.connectionActivate("connection." + m.connections.RowKey(first))
	if m.connections.Detail == nil || m.pageHeader().enabled("conn.clear-history") {
		t.Fatal("history was lost or the inspector allowed clearing history behind it")
	}
	m.connectionActivate("conn.clear-history")
	if len(m.connections.Capture.Archive()) != 1 {
		t.Fatal("a stale header action cleared the archive behind its inspector")
	}
}
