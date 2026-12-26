package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/pages/logs"
)

func redesignedLogsModel(width, height, count int) Model {
	m := logsModel()
	m.width, m.height = width, height
	for n := 0; n < count; n++ {
		m.logs.Append(controller.LogEntry{Time: time.Unix(int64(n), 0), Level: "info", Message: fmt.Sprintf("event-%03d 中文🚀", n)})
	}
	m.syncRuntime()
	primeLogRuntime(&m)
	m.layout()
	return m
}

func TestLogsBrowsingPinsVisibleRowsWhileCaptureContinuesAndEntriesExpire(t *testing.T) {
	m := redesignedLogsModel(120, 32, logs.RetainedLimit)
	defer m.stopRuntime()
	ctx, generation := m.runtime.ctx, m.runtime.generation
	m.applyLogs(m.logs.Scroll(-20, m.logViewport()))
	before := logReadingView(m)
	for n := logs.RetainedLimit; n < logs.RetainedLimit+12; n++ {
		acceptLogFixture(&m, generation, controller.LogEntry{Level: "info", Message: fmt.Sprintf("event-%03d", n)})
	}
	if got := logReadingView(m); got != before {
		t.Fatalf("incoming entries moved the pinned reading view:\nbefore:\n%s\nafter:\n%s", before, got)
	}
	if !m.runtime.active || m.logs.Reading().Paused || ctx.Err() != nil || m.runtime.generation != generation || m.logs.Reading().Unread != 12 {
		t.Fatal("browsing changed capture ownership or failed to count new events")
	}
	if cmd := m.logsActivate("logs.latest"); cmd != nil || m.logs.Reading().Browsing || m.logs.Reading().Unread != 0 || m.runtime.generation != generation {
		t.Fatal("returning to the live tail restarted capture or kept the unread state")
	}
	if !strings.Contains(logReadingView(m), "event-211") {
		t.Fatal("returning to latest did not reveal the newest event")
	}
	logKey(&m, special(tea.KeyHome))
	m.logs.Append(controller.LogEntry{Level: "info", Message: "event-212"}, controller.LogEntry{Level: "info", Message: "event-213"})
	got := logReadingView(m)
	if !strings.Contains(got, "event-014") || strings.Contains(got, "event-212") {
		t.Fatalf("expired anchor did not fall back to the oldest retained event:\n%s", got)
	}
	m.logs.Append(make([]controller.LogEntry, logs.RetainedLimit+20)...)
	if m.logs.Reading().Unread != logs.RetainedLimit || m.logs.Reading().Retained != logs.RetainedLimit {
		t.Fatal("unread count or retained storage grew beyond the visible retention bound")
	}
}

func TestLogsClearOnlyRemovesRetainedEntriesAndPreservesStreamAndFilters(t *testing.T) {
	m := redesignedLogsModel(120, 32, 20)
	defer m.stopRuntime()
	setLogQuery(&m, "Needle")
	setLogLevel(&m, 3)
	logKey(&m, key("v"))
	ctx, generation := m.runtime.ctx, m.runtime.generation
	if cmd := m.logsActivate("logs.clear"); cmd != nil {
		t.Fatal("clear unexpectedly started a backend operation")
	}
	if m.logs.Reading().Retained != 0 || m.logs.Reading().Browsing || m.logs.Reading().Unread != 0 || m.logs.Filters().Query != "Needle" || m.logs.Filters().Level != 3 || !m.logs.Reading().SingleLine {
		t.Fatal("clear did not reset only retained log data and reading state")
	}
	if ctx.Err() != nil || !m.runtime.active || m.logs.Reading().Paused || m.runtime.generation != generation {
		t.Fatal("clear interrupted capture or reused expired entry identities")
	}
	acceptLogFixture(&m, generation-1, controller.LogEntry{Level: "error", Message: "Needle stale"})
	acceptLogFixture(&m, generation, controller.LogEntry{Level: "error", Message: "Needle current"})
	if m.logs.Reading().Retained != 1 || m.logs.Entries()[0].Message != "Needle current" || !strings.Contains(logReadingView(m), "Needle current") {
		t.Fatal("clear accepted an old stream result or failed to continue the existing stream")
	}
	m.logsActivate("logs.reset-search")
	if m.logs.Filters().Query != "" || m.logs.Filters().Level != 3 || !m.logs.Reading().SingleLine || m.logs.Reading().Retained != 1 {
		t.Fatal("search reset cleared filters, layout or retained events")
	}
	pauseLogFixture(&m)
	m.logs.Append(controller.LogEntry{Message: "received after pause"})
	m.logsActivate("logs.clear")
	if !m.logs.Reading().Paused || !m.runtime.active || m.logs.Reading().Frozen != 0 || m.logs.Reading().Unread != 0 {
		t.Fatal("clearing paused display changed capture or retained its frozen records")
	}
}

func TestLogsIdleFilteringAndFailureHaveDistinctStates(t *testing.T) {
	m := redesignedLogsModel(120, 32, 0)
	defer m.stopRuntime()
	if got := ansi.Strip(m.screen); !strings.Contains(got, m.tr("logs.waiting")) || m.logs.EmptyState(m.logViewport()).Detail != "" || hasAction(m.targets, "logs.latest") || strings.Contains(got, "Start Mihomo") {
		t.Fatalf("healthy idle capture gave misleading guidance:\n%s", got)
	}
	body, _ := m.logsBody(dashboardBodyWidth(m.dashboardOptions()))
	if got := strings.TrimSpace(ansi.Strip(body)); got != m.tr("logs.waiting") {
		t.Fatalf("unexpected idle log body: %q", got)
	}
	m.logs.Append(controller.LogEntry{Level: "info", Message: "first event"})
	m.layout()
	m, _ = update(m, special(tea.KeyUp))
	if m.logs.Reading().Browsing || hasAction(m.targets, "logs.latest") || !strings.Contains(ansi.Strip(m.screen), m.tr("logs.capturing")) {
		t.Fatal("a log that fits on screen should stay at the live tail")
	}
	setLogQuery(&m, "no-such-event")
	m.layout()
	if got := ansi.Strip(m.screen); !strings.Contains(got, m.tr("logs.no_matches")) || !m.runtime.active {
		t.Fatal("empty filtered view looked like a stopped capture")
	}
	m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeLogs, Instance: m.runtime.instance, ObservedAt: time.Now(), Err: errors.New("fixture disconnected")})
	m.layout()
	if got := ansi.Strip(m.screen); !strings.Contains(got, "fixture disconnected") || !strings.Contains(got, m.tr("logs.reconnecting")) || m.syncRuntime() != nil {
		t.Fatal("failed capture concealed the failure or spawned a duplicate session")
	}
}

func TestLogsLatestActionWhileBrowsingOrPaused(t *testing.T) {
	for _, width := range []int{40, 120} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m := redesignedLogsModel(width, 24, 60)
			defer m.stopRuntime()
			assertFooter := func(status, latest string) {
				t.Helper()
				body, _ := m.logsBody(dashboardBodyWidth(m.dashboardOptions()))
				lines := strings.Split(ansi.Strip(body), "\n")
				footer := strings.TrimSpace(lines[len(lines)-1])
				wantButton := latest != ""
				if latest == "" && footer != status || latest != "" && (!strings.Contains(footer, latest) || !strings.HasPrefix(footer, status)) {
					t.Fatalf("unexpected footer %q for status %q and action %q", footer, status, latest)
				}
				if hasAction(m.targets, "logs.latest") != wantButton || hasAction(m.focusTargets(), "logs.latest") != wantButton || hintHasKey(m.logs.Hints(m.locale, m.focus, m.coreListIdle(), m.logStreamAvailable()).String(), "End") != wantButton {
					t.Fatalf("mouse, Tab or End availability did not match footer %q", footer)
				}
			}
			label := m.tr("logs.latest") + " ↓"
			m, _ = update(m, special(tea.KeyDown))
			assertFooter(m.tr("logs.capturing"), "")
			list := findTarget(t, m, "logs.list")
			m, _ = update(m, tea.MouseWheelMsg{X: list.X, Y: list.Y, Button: tea.MouseWheelUp})
			assertFooter(m.tr("logs.browsing"), label)
			m.logs.Append(controller.LogEntry{Level: "info", Message: "incoming"})
			m.layout()
			assertFooter(m.tr("logs.browsing")+" · "+m.tr("logs.new_count", 1), label)
			m, _ = update(m, special(tea.KeyPgDown))
			assertFooter(m.tr("logs.capturing"), "")
			if m.logs.Reading().Browsing || m.logs.Reading().Unread != 0 {
				t.Fatal("scrolling to the live tail did not restore following")
			}

			m, _ = update(m, key("f"), special(tea.KeyUp), special(tea.KeyPgDown))
			assertFooter(m.tr("logs.display_paused"), label)
			m, _ = clickTarget(t, m, "logs.latest")
			assertFooter(m.tr("logs.capturing"), "")
			if m.logs.Reading().Paused || m.focus != "logs.list" {
				t.Fatalf("clicking Latest did not resume on the log list: focus=%s", m.focus)
			}
		})
	}
}

func TestLogsToolbarKeepsKeyboardOrderAndMouseTargetsWhileBrowsing(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {80, 24}, {60, 20}, {40, 16}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m := redesignedLogsModel(size[0], size[1], 50)
			defer m.stopRuntime()
			ctx, generation := m.runtime.ctx, m.runtime.generation
			search := findTarget(t, m, "logs.search")
			m, _ = update(m, special(tea.KeyHome), special(tea.KeyDown))
			before := logReadingView(m)
			if got := findTarget(t, m, "logs.search"); got != search {
				t.Fatal("reading history moved the fixed search toolbar")
			}
			m, _ = click(m, search)
			// Opening the compact search editor takes three lines from the
			// bottom of the viewport, without changing its reading anchor.
			after := logReadingView(m)
			if !m.logs.Editing() || !m.logs.Input().Focused() || m.logs.Reading().Paused || !m.runtime.active || strings.TrimSpace(after) == "" || !strings.HasPrefix(before, after) {
				t.Fatal("search focus interrupted capture or the reading position")
			}
			order := []string{"logs.case", "logs.word", "logs.regex", "logs.list", "logs.latest"}
			for _, id := range order {
				m, _ = update(m, special(tea.KeyTab))
				if m.focus != id || m.logs.Editing() || m.logs.Input().Focused() {
					t.Fatalf("Tab should visit %s; got %s (editing=%t)", id, m.focus, m.logs.Editing())
				}
			}
			if logReadingView(m) != before {
				t.Fatal("leaving an empty search did not restore the original reading area")
			}
			m, _ = clickTarget(t, m, "logs.level")
			if !m.menu.IsOpen() || m.logs.Filters().Level != 0 {
				t.Fatal("level click did not open a selector without changing the filter")
			}
			m, _ = update(m, special(tea.KeyDown), special(tea.KeyEnter))
			if m.logs.Filters().Level != 1 || ctx.Err() != nil || m.runtime.generation != generation {
				t.Fatal("level click changed capture instead of only filtering display")
			}
			assertScreen(t, m, size[0], size[1])
		})
	}
}
