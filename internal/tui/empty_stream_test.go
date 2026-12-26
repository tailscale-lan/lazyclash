package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/pages/logs"
)

func emptyStreamModel(t *testing.T, language, page string) Model {
	t.Helper()
	m := runtimeModel(t, &fakeBackend{})
	m.locale, m.page = i18n.New(language), page
	m.runtime.received, m.runtime.snapshot = true, liveRuntime()
	m.logs = logs.New(m.locale)
	m.runtime.active = true
	m.logs.Connected(time.Now())
	return m
}

func TestConnectionsEmptyStatesDistinguishSourceFailuresFromFilters(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, test := range []struct {
			name, title, action string
			prepare             func(*Model)
		}{
			{"empty", "connections.empty", "", func(*Model) {}},
			{"filter", "connections.no_matches", "conn.reset-filter", func(m *Model) {
				m.runtime.snapshot.Connections.Connections = []controller.Connection{fixtureConnection("first", "one.example.invalid", 0)}
				m.connections.Search.SetValue("missing")
			}},
			{"filtered-empty", "connections.empty", "", func(m *Model) { m.connections.Search.SetValue("missing") }},
			{"uninstalled", "runtime.status.not_installed", "card.install", func(m *Model) {
				m.snapshot.Installed = false
			}},
			{"stopped", "runtime.status.stopped", "core.start", func(m *Model) {
				m.snapshot.Service.State, m.snapshot.Service.Active = "inactive", false
			}},
			{"filtered-stopped", "runtime.status.stopped", "core.start", func(m *Model) {
				m.snapshot.Service.State, m.snapshot.Service.Active = "inactive", false
				m.runtime.snapshot.State, m.runtime.snapshot.Connections = "stopped", nil
				m.connections.Search.SetValue("missing")
			}},
			{"filtered-uninstalled", "runtime.status.not_installed", "card.install", func(m *Model) {
				m.snapshot.Installed = false
				m.connections.Search.SetValue("missing")
			}},
			{"invalid-regex-stopped", "connections.invalid_regex", "conn.reset-filter", func(m *Model) {
				m.snapshot.Service.State, m.snapshot.Service.Active = "inactive", false
				m.connections.Regex = true
				m.connections.Search.SetValue("[")
			}},
			{"failed-service", "runtime.status.failed", "core.start", func(m *Model) {
				m.snapshot.Service.State, m.snapshot.Service.Active = "failed", false
			}},
			{"read-failure", "empty.read_failed", "conn.retry", func(m *Model) {
				m.runtime.snapshot.Connections, m.runtime.snapshot.ConnectionsError = nil, "connection source unavailable"
				m.connections.Search.SetValue("missing")
			}},
			{"loading", "connections.loading", "", func(m *Model) {
				m.runtime.received = false
				m.connections.Search.SetValue("missing")
			}},
			{"closed-history", "connections.closed_empty", "", func(m *Model) {
				m.connections.ClosedView = true
				m.snapshot.Service.State, m.snapshot.Service.Active = "inactive", false
				m.connections.Search.SetValue("missing")
			}},
			{"invalid-regex-archive", "connections.invalid_regex", "conn.reset-filter", func(m *Model) {
				m.connections.ClosedView, m.connections.Regex = true, true
				m.connections.Search.SetValue("[")
			}},
		} {
			t.Run(language+"/"+test.name, func(t *testing.T) {
				m := emptyStreamModel(t, language, "connections")
				test.prepare(&m)
				state := m.connectionsEmptyState()
				if state.Title != m.tr(test.title) || state.ActionID != test.action {
					t.Fatalf("wrong state: %+v", state)
				}
				for _, size := range [][2]int{{160, 45}, {80, 24}, {60, 18}, {40, 16}} {
					m.width, m.height = size[0], size[1]
					body, targets := m.connectionsBody(dashboardBodyWidth(m.dashboardOptions()))
					assertStreamEmptyCentered(t, body, dashboardBodyWidth(m.dashboardOptions()), 0)
					if test.action == "conn.retry" && size[0] >= 80 {
						m.layout()
						retry := findTarget(t, m, test.action)
						if row := ansi.Strip(strings.Split(m.screen, "\n")[retry.Y]); !strings.Contains(row, state.Title) {
							t.Fatalf("connection retry is on a separate row at %v: %q", size, row)
						}
					}
					if test.action != "" && !hasAction(targets, test.action) {
						t.Fatalf("recovery action %s disappeared at %v", test.action, size)
					}
				}
			})
		}
	}
}

func TestLogsEmptyStatesKeepFailureAndPauseMeaning(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, test := range []struct {
			name, title, action string
			prepare             func(*Model)
		}{
			{"empty", "logs.waiting", "", func(*Model) {}},
			{"filtered-empty", "logs.waiting", "", func(m *Model) { setLogLevel(m, 2) }},
			{"filter", "logs.no_matches", "logs.reset-filters", func(m *Model) {
				setLogLevel(m, 2)
				m.logs.Append(controller.LogEntry{Level: "info", Message: "retained entry"})
			}},
			{"reconnecting", "logs.reconnecting", "", func(m *Model) { m.logs.StartReconnect(nil) }},
			{"stopped", "runtime.status.stopped", "", func(m *Model) {
				m.snapshot.Service.State, m.snapshot.Service.Active = "inactive", false
				m.logs.StartReconnect(errors.New("old stream failure"))
				setLogQuery(m, "missing")
			}},
			{"read-failure", "logs.reconnecting", "", func(m *Model) {
				m.logs.StartReconnect(errors.New("log source unavailable"))
				setLogQuery(m, "missing")
			}},
			{"opening", "logs.opening", "", func(m *Model) { m.logs.StopFeed() }},
			{"paused-empty", "logs.display_paused", "", func(m *Model) {
				pauseLogFixture(m)
				m.logs.Append(controller.LogEntry{Level: "info", Message: "arrived while paused"})
			}},
		} {
			t.Run(language+"/"+test.name, func(t *testing.T) {
				m := emptyStreamModel(t, language, "logs")
				test.prepare(&m)
				state := m.logs.EmptyState(m.logViewport())
				if state.Title != m.tr(test.title) || state.ActionID != test.action {
					t.Fatalf("wrong state: %+v", state)
				}
				for _, size := range [][2]int{{160, 45}, {80, 24}, {60, 18}, {40, 16}} {
					m.width, m.height = size[0], size[1]
					body, targets := m.logsBody(dashboardBodyWidth(m.dashboardOptions()))
					footerRows := 0
					if status, _ := m.logs.Status(m.logViewport()); status != "" || (m.logs.Reading().Paused || m.logs.Reading().Browsing) {
						footerRows = 1
					}
					assertStreamEmptyCentered(t, body, dashboardBodyWidth(m.dashboardOptions()), footerRows)
					if test.name == "paused-empty" {
						m.layout()
						if strings.Count(ansi.Strip(m.screen), state.Title) != 1 || m.pageHeader().summary != "" || !hasAction(m.targets, "logs.latest") || !hasAction(m.focusTargets(), "logs.follow") {
							t.Fatalf("empty paused display repeated its status or lost a resume control at %v", size)
						}
					}
					if test.action != "" && !hasAction(targets, test.action) {
						t.Fatalf("recovery action %s disappeared at %v", test.action, size)
					}
				}
			})
		}
	}
}

func TestLogsZeroRecordsKeepFiltersAndShowStreamStateOnce(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m := emptyStreamModel(t, language, "logs")
		m.width, m.height = 100, 28
		setLogQuery(&m, "retained filter")
		setLogLevel(&m, 2)
		for _, state := range []string{"logs.core_idle", "logs.opening", "logs.reconnecting", "logs.waiting"} {
			m.snapshot.Installed = state != "logs.core_idle"
			m.logs.ObserveCore(true, false, true)
			if state == "logs.reconnecting" {
				m.logs.StartReconnect(errors.New("stream interrupted"))
			} else if state == "logs.waiting" {
				m.logs.Connected(time.Now())
			}
			m.layout()
			screen := ansi.Strip(m.screen)
			if strings.Count(screen, m.tr(state)) != 1 || m.logs.Feed().Reconnecting && strings.Count(screen, "stream interrupted") != 1 {
				t.Fatalf("%s: incorrect empty stream state or diagnostic:\n%s", state, screen)
			}
			if m.logs.Count(m.locale) != "0" || hasAction(m.focusTargets(), "logs.reset-filters") || m.logs.Filters().Query != "retained filter" || m.logs.Filters().Level != 2 {
				t.Fatalf("%s: empty stream lost filters, offered a reset or counted false matches", state)
			}
		}
	}
}

func TestConnectionSortingTracksLiveSamplesAndOfflineHistory(t *testing.T) {
	for _, size := range [][2]int{{40, 16}, {160, 40}} {
		m, _ := archiveFixture(t, &fakeBackend{})
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		sortID := "conn.sort"
		if size[0] == 160 {
			sortID = "conn.sort.destination"
		}
		assertSort := func(enabled bool) {
			t.Helper()
			if hasAction(m.targets, sortID) != enabled || hasAction(m.focusTargets(), sortID) != enabled || strings.Contains(m.connectionHints().String(), m.tr("navigation.connections.sort")) != enabled {
				t.Fatalf("size=%v closed=%v: sort hit regions, Tab order and hint should be available=%v", size, m.connections.ClosedView, enabled)
			}
			order, reverse := m.connections.Order, m.connections.Reversed
			m, _ = update(m, key("s"), key("S"))
			if (m.connections.Order != order) != enabled || enabled && !m.connections.Reversed || !enabled && m.connections.Reversed != reverse {
				t.Fatal("sort shortcuts did not follow the visible controls")
			}
		}
		m.runtime.snapshot.Connections.Connections = nil
		m.reconcileConnections()
		m.layout()
		assertSort(true)
		m.focus = sortID
		m.snapshot.Installed = false
		m.layout()
		assertFocus(t, m, "conn.active")
		assertSort(false)
		m, _ = clickTarget(t, m, "conn.closed")
		assertSort(true)
		m, _ = clickTarget(t, m, "conn.clear-history")
		assertSort(false)
		m.snapshot.Installed = true
		m, _ = clickTarget(t, m, "conn.active")
		assertSort(true)
	}
}

func assertStreamEmptyCentered(t *testing.T, body string, width, suffix int) {
	t.Helper()
	lines := strings.Split(ansi.Strip(body), "\n")
	lines = lines[:len(lines)-suffix]
	first, last := -1, -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if first < 0 {
			first = i
		}
		last = i
		left := len(line) - len(strings.TrimLeft(line, " "))
		right := width - left - ansi.StringWidth(strings.TrimSpace(line))
		if difference := left - right; i == first && (difference < -1 || difference > 1) {
			t.Fatalf("empty row is not centered: %q", line)
		}
	}
	difference := first - (len(lines) - last - 1)
	if first < 0 || difference < -1 || difference > 1 {
		t.Fatalf("empty block is not vertically centered:\n%s", body)
	}
}

func TestEmptyStreamRecoveryControlsPerformTheirAdvertisedActions(t *testing.T) {
	m := emptyStreamModel(t, i18n.English, "logs")
	m.logs.Append(controller.LogEntry{Level: "info", Message: "retained"})
	setLogQuery(&m, "missing")
	setLogLevel(&m, 3)
	m.logsActivate("logs.reset-filters")
	if m.logs.Filters().Query != "" || m.logs.Filters().Level != 0 || m.focus != "logs.list" || !strings.Contains(logReadingView(m), "retained") {
		t.Fatal("clear filters did not restore retained log entries")
	}
	m.focus = "logs.reset-filters"
	if !strings.HasPrefix(m.logs.Hints(m.locale, m.focus, m.coreListIdle(), m.logStreamAvailable()).String(), m.tr("empty.clear_filters_hint")) {
		t.Fatal("clear filters advertised a different action")
	}
	m = emptyStreamModel(t, i18n.English, "connections")
	m.runtime.active, m.runtime.pending = false, false
	m.runtime.snapshot.Connections, m.runtime.snapshot.ConnectionsError = nil, "connection source unavailable"
	m.focus = "conn.retry"
	if m.activate("conn.retry") == nil || !m.runtime.active || !strings.HasPrefix(m.connectionHints().String(), m.tr("empty.connections.retry_hint")) {
		t.Fatal("connection retry did not restart observation with a matching hint")
	}
	m.stopRuntime()
	m.busy = true
	if m.connectionActivate("conn.retry") != nil || m.runtime.active {
		t.Fatal("busy connection retry started another observation")
	}
	m.busy = false
	m.connections.Search.SetValue("missing")
	m.focus = "conn.reset-filter"
	if !strings.HasPrefix(m.connectionHints().String(), m.tr("empty.clear_filters_hint")) {
		t.Fatal("clear connection filters advertised a different action")
	}
	m.connectionActivate("conn.reset-filter")
	if m.connections.Search.Value() != "" || !m.connections.Editing {
		t.Fatal("clear connection search did not restore the list input")
	}
}

func TestLivePageRecoveryLeavesSearchWithoutClearingTheQuery(t *testing.T) {
	for _, page := range []string{"connections", "rules", "logs"} {
		for _, action := range []string{"core.start", "snapshot.retry", "card.install"} {
			t.Run(page+"/"+action, func(t *testing.T) {
				m := emptyStreamModel(t, i18n.English, page)
				m.width, m.height = 80, 24
				m.snapshot.Installed = action != "card.install"
				m.snapshot.Service.State, m.snapshot.Service.Active = "inactive", false
				if action == "snapshot.retry" {
					m.snapshot.Service.State, m.snapshot.ServiceError = "unknown", "unavailable"
				}
				m.runtime.snapshot.State, m.runtime.snapshot.Connections = "stopped", nil
				m.rules.Snapshot.State, m.rules.Received = "stopped", true
				m.enterContent()
				m.layout()
				m, _ = update(m, key("/"), key("z"))
				m, _ = clickTarget(t, m, action)
				if m.rules.Editing || m.connections.Editing || m.logs.Editing() ||
					m.rules.Search.Value()+m.connections.Search.Value()+m.logs.Filters().Query != "z" {
					t.Fatal("recovery left a hidden editor active or lost the search")
				}
				if action == "card.install" {
					if m.page != "overview" {
						t.Fatal("installation did not open")
					}
					return
				}
				if !m.busy {
					t.Fatal("recovery did not start")
				}
				fresh := m.snapshot
				fresh.Service.State, fresh.Service.Active, fresh.ServiceError = "active", true, ""
				m, _ = update(m, resultMsg{id: m.id, snapshot: fresh, hasSnapshot: true, actionSucceeded: true})
				m, _ = update(m, key("7"))
				if m.page != "settings" {
					t.Fatalf("page shortcut intercepted after recovery, focus=%s", m.focus)
				}
			})
		}
	}
}

func TestEmptyStreamControlsRemainUniqueAndResetScrollWhenDataReturns(t *testing.T) {
	for _, page := range []string{"connections", "logs"} {
		for _, size := range [][2]int{{80, 24}, {60, 18}} {
			for _, condition := range []string{"empty", "filter", "failure", "service-unavailable", "initial-failure", "stopped", "paused"} {
				t.Run(page+"/"+condition, func(t *testing.T) {
					m := emptyStreamModel(t, i18n.English, page)
					m.width, m.height = size[0], size[1]
					switch condition {
					case "filter":
						setLogQuery(&m, "missing")
						m.connections.Search.SetValue("missing")
					case "failure":
						m.logs.StartReconnect(errors.New("log source unavailable"))
						m.runtime.snapshot.Connections, m.runtime.snapshot.ConnectionsError = nil, "connection source unavailable"
					case "service-unavailable":
						m.snapshot.ServiceError = "service state unreadable"
					case "initial-failure":
						m.snapshotReady, m.snapshot.Installed = false, false
						m.failure = "initial state unreadable"
					case "stopped":
						m.snapshot.Service.State, m.snapshot.Service.Active = "inactive", false
					case "paused":
						pauseLogFixture(&m)
					}
					m.layout()
					seen := map[string]bool{}
					for _, target := range m.focusTargets() {
						if seen[target.ID] {
							t.Fatalf("duplicate keyboard stop %s at %v", target.ID, size)
						}
						seen[target.ID] = true
					}
				})
			}
		}
		m := emptyStreamModel(t, i18n.English, page)
		m.width, m.height, m.scroll = 80, 24, 200
		m.layout()
		if m.scroll != 0 {
			t.Fatal("empty viewport retained an old list scroll offset")
		}
		m.logs.Append(controller.LogEntry{Level: "info", Message: "new log record"})
		m.runtime.snapshot.Connections.Connections = []controller.Connection{fixtureConnection("new", "new.example.invalid", 0)}
		m.reconcileConnections()
		m.layout()
		want := "new log record"
		if page == "connections" {
			want = "new.example.invalid"
		}
		if !strings.Contains(ansi.Strip(m.screen), want) {
			t.Fatalf("new data remained outside the empty viewport:\n%s", ansi.Strip(m.screen))
		}
	}
}

func TestTinyConnectionsCanPageFromCompleteToolbarToEmptyReasonAndAction(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, size := range [][2]int{{60, 9}, {40, 9}, {40, 7}} {
			for _, condition := range []string{"filter", "failure", "initial-failure", "stopped"} {
				t.Run(language+"/"+condition, func(t *testing.T) {
					m := emptyStreamModel(t, language, "connections")
					m.width, m.height, m.focus = size[0], size[1], "content"
					switch condition {
					case "filter":
						m.runtime.snapshot.Connections.Connections = []controller.Connection{fixtureConnection("first", "one.example.invalid", 0)}
						m.connections.Search.SetValue("missing")
					case "failure":
						m.runtime.snapshot.Connections, m.runtime.snapshot.ConnectionsError = nil, "source unreadable"
					case "initial-failure":
						m.snapshotReady, m.snapshot.Installed = false, false
						m.failure = "initial state unreadable"
					case "stopped":
						m.snapshot.Service.Active, m.snapshot.Service.State = false, "inactive"
					}
					if m.snapshotReady {
						// A source failure occurs inside the existing monitor, not
						// during the first pending subscription.
						m.runtime.active, m.runtime.pending = true, false
					} else if status, _ := m.connectionView().Status(); status != "" || m.connectionsEmptyState().Title != m.tr("empty.read_failed") {
						t.Fatal("initial failure should only appear in the empty viewport")
					}
					m.layout()
					o := m.dashboardOptions()
					pinned := size == [2]int{40, 9} && condition != "filter"
					if (o.BodyTopRows != 0) != pinned {
						t.Fatalf("toolbar height at %v = %d, want pinned=%t", size, o.BodyTopRows, pinned)
					}
					g := dashboardGeometry(o)
					bar := m.connectionView().Toolbar(g.Width, m.connectionView().ToolbarRows(g.Width))
					body, _ := m.connectionsBody(g.Width)
					if !pinned && !strings.HasPrefix(body, strings.Join(bar.Lines, "\n")) {
						t.Fatal("making room for an empty state truncated the toolbar")
					}
					state := m.connectionsEmptyState()
					if condition != "stopped" && state.ActionID == "" {
						t.Fatal("test did not exercise an empty state with a recovery action")
					}
					m, _ = update(m, special(tea.KeyPgDown))
					if len(strings.Split(body, "\n")) > g.Height && m.scroll == 0 {
						t.Fatal("empty list swallowed PgDn instead of scrolling its document")
					}
					m, _ = update(m, special(tea.KeyEnd))
					plain := ansi.Strip(m.screen)
					joined := strings.Join(strings.Fields(plain), " ")
					if !strings.Contains(joined, state.Title) || state.ActionID != "" && !hasAction(m.targets, state.ActionID) {
						t.Fatalf("empty reason or action was unreachable at %v:\n%s", size, plain)
					}
					assertScreen(t, m, size[0], size[1])
					m, _ = update(m, special(tea.KeyHome))
					if m.scroll != 0 {
						t.Fatal("Home did not return to the complete toolbar")
					}
				})
			}
		}
	}
}
