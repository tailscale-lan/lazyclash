package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/internal/traffic"
)

func trafficScaleRuntimeModel(t *testing.T) (Model, time.Time) {
	t.Helper()
	m := runtimeModel(t, &fakeBackend{})
	base := time.Now().Add(-25 * time.Second)
	low := base.Add(-8 * time.Second)
	sample := liveRuntime()
	sample.ObservedAt, sample.Service.PID = low, 42
	sample.Traffic = &controller.Traffic{}

	// Begin with a peak which expires as the low-rate frames arrive.
	peak := traffic.Point{At: low.Add(-traffic.Window - time.Second), Up: 100000, Valid: true}
	m.overview.ObserveTraffic([]traffic.Point{peak}, peak.At)
	// Seed the observation history with one still-visible low point.
	previous := sample
	previous.ObservedAt = low.Add(-time.Second)
	m.runtime.history.Observe(previous, low)
	m = acceptRuntimeFixture(m, sample)
	for at := low.Add(2 * time.Second); !at.After(base); at = at.Add(2 * time.Second) {
		m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeTraffic, Instance: 1, ObservedAt: at, Traffic: &controller.Traffic{}})
	}
	if !strings.Contains(runtimeChart(&m), "125 KiB/s") {
		t.Fatal("the test fixture lost the previous chart range")
	}
	return m, base
}

func runtimeChart(m *Model) string {
	return ansi.Strip(strings.Join(m.overviewFrame().Card("overview.card.dashboard.traffic.title", 80).Lines, "\n"))
}

func TestTrafficScaleRuntimeOnlyTrafficFramesAdvanceTheRange(t *testing.T) {
	m, base := trafficScaleRuntimeModel(t)
	history := slices.Clone(m.runtime.history.Points())
	memory := uint64(100)
	for _, event := range []app.RuntimeEvent{
		{Source: app.RuntimeMemory, Memory: &memory},
		{Source: app.RuntimeConnections, Connections: &controller.ConnectionSnapshot{}},
		{Source: app.RuntimeStatus, Snapshot: app.RuntimeSnapshot{State: "ready", Service: m.snapshot.Service}},
		{Source: app.RuntimeTraffic, Connected: true},
	} {
		event.Instance, event.ObservedAt = 1, base.Add(time.Second)
		m.acceptRuntimeEvent(event)
		if !strings.Contains(runtimeChart(&m), "125 KiB/s") || !slices.Equal(history, m.runtime.history.Points()) {
			t.Fatalf("source %s advanced traffic presentation state", event.Source)
		}
	}
	for _, size := range [][2]int{{160, 45}, {80, 24}, {40, 16}, {120, 32}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		if !strings.Contains(runtimeChart(&m), "125 KiB/s") || !slices.Equal(history, m.runtime.history.Points()) {
			t.Fatal("rendering or resizing advanced traffic presentation state")
		}
	}
	at := base.Add(2 * time.Second)
	m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeTraffic, Instance: 1, ObservedAt: at, Traffic: &controller.Traffic{}})
	if !strings.Contains(runtimeChart(&m), "1 KiB/s") {
		t.Fatal("a real traffic frame did not complete the ten-second hold")
	}
}

func TestTrafficScaleRuntimeMissingSourcesInterruptTheLowPeakHold(t *testing.T) {
	for _, source := range []string{"traffic", "status", "session"} {
		t.Run(source, func(t *testing.T) {
			m, base := trafficScaleRuntimeModel(t)
			failure := errors.New("temporary observation failure")
			switch source {
			case "traffic":
				m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeTraffic, Instance: 1, ObservedAt: base.Add(time.Second), Err: failure})
				points := m.runtime.history.Points()
				if points[len(points)-1].Valid {
					t.Fatal("traffic failure was not preserved as missing history")
				}
			case "status":
				m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeStatus, Instance: 1, ObservedAt: base.Add(time.Second), Err: failure})
			case "session":
				if m.acceptRuntimeEnded(runtimeEndedMsg{generation: m.runtime.generation, err: failure}) == nil {
					t.Fatal("unexpected session end did not schedule recovery")
				}
			}
			if !strings.Contains(runtimeChart(&m), "125 KiB/s") {
				t.Fatal("missing observation changed the range")
			}
			if source == "session" {
				return
			}
			at := base.Add(2 * time.Second)
			m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeStatus, Instance: 1, ObservedAt: at, Snapshot: app.RuntimeSnapshot{State: "ready", Service: m.snapshot.Service}})
			m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeTraffic, Instance: 1, ObservedAt: at, Traffic: &controller.Traffic{}})
			if !strings.Contains(runtimeChart(&m), "125 KiB/s") {
				t.Fatal("brief missing interval counted toward contraction after recovery")
			}
		})
	}
}

func TestTrafficScaleRuntimeNewCoreNeverInheritsThePreviousRange(t *testing.T) {
	for _, invalidFirst := range []bool{false, true} {
		t.Run(map[bool]string{false: "valid first frame", true: "missing first frame"}[invalidFirst], func(t *testing.T) {
			m, base := trafficScaleRuntimeModel(t)
			m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeStatus, Instance: 2, ObservedAt: base.Add(time.Second), Snapshot: app.RuntimeSnapshot{
				State: "ready", Service: service.Status{Active: true, State: "active", PID: 43},
			}})
			if len(m.runtime.history.Points()) != 0 || !strings.Contains(runtimeChart(&m), "1 KiB/s") {
				t.Fatal("a new core's empty chart retained the previous scale")
			}
			at := base.Add(2 * time.Second)
			if invalidFirst {
				m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeTraffic, Instance: 2, ObservedAt: at, Err: errors.New("first frame missing")})
				if points := m.runtime.history.Points(); len(points) != 1 || points[0].Valid {
					t.Fatal("new history's missing first frame was changed into zero")
				}
				at = at.Add(time.Second)
			}
			m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeTraffic, Instance: 2, ObservedAt: at, Traffic: &controller.Traffic{}})
			if !strings.Contains(runtimeChart(&m), "1 KiB/s") {
				t.Fatal("new core's first valid observation inherited the old peak range")
			}
		})
	}
}

func TestStoppedTrafficHistoryExpiresAndANewRunStartsFresh(t *testing.T) {
	m, base := trafficScaleRuntimeModel(t)
	at := base.Add(time.Second)
	m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeTraffic, Instance: 1, ObservedAt: at, Traffic: &controller.Traffic{Down: 1024}})
	stop := app.RuntimeEvent{Source: app.RuntimeStatus, Instance: 2, ObservedAt: at.Add(time.Second), Snapshot: app.RuntimeSnapshot{
		State: "stopped", Service: service.Status{State: "inactive"}}}
	stopped := m.snapshot
	stopped.Service, stopped.ServiceObservedAt = stop.Snapshot.Service, stop.ObservedAt
	m.adoptSnapshot(stopped)
	m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeTraffic, Instance: 1, ObservedAt: at.Add(time.Millisecond), Traffic: &controller.Traffic{Down: 999}})
	m.acceptRuntimeEvent(stop)
	before := slices.Clone(m.runtime.history.Points())
	if len(before) == 0 || before[len(before)-1].Down != 1024 || !strings.Contains(runtimeChart(&m), "125 KiB/s") {
		t.Fatal("stop lost recent history or its scale")
	}
	m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeTraffic, Instance: 1, ObservedAt: stop.ObservedAt.Add(time.Second), Traffic: &controller.Traffic{Down: 999}})
	stop.ObservedAt = stop.ObservedAt.Add(2 * time.Second)
	m.acceptRuntimeEvent(stop)
	if !slices.Equal(before, m.runtime.history.Points()) {
		t.Fatal("late traffic or a second stopped heartbeat altered recent samples")
	}

	t.Run("expiry without traffic", func(t *testing.T) {
		idle := m
		idle.runtime.history = traffic.History{}
		old := time.Now().Add(-traffic.Window - time.Second)
		idle.runtime.history.Observe(app.RuntimeSnapshot{State: "ready", Traffic: &controller.Traffic{Down: 1024}}, old)
		stop.ObservedAt = time.Now()
		idle.acceptRuntimeEvent(stop)
		if len(idle.dashboardOptions().TrafficHistory) > 0 {
			t.Fatal("the stopped heartbeat retained traffic older than sixty seconds")
		}
	})
	m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeStatus, Instance: 3, ObservedAt: time.Now(), Snapshot: app.RuntimeSnapshot{
		State: "ready", Service: service.Status{State: "active", Active: true, PID: 42}}})
	if len(m.runtime.history.Points()) != 0 || !strings.Contains(runtimeChart(&m), "1 KiB/s") {
		t.Fatal("reused PID inherited history across a confirmed stop")
	}
}
