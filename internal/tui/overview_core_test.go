package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
)

func TestCoreStatusHeartbeatReanchorsUptimeWithoutRequestingAFullSnapshot(t *testing.T) {
	m := runtimeModel(t, &fakeBackend{})
	m.syncRuntime()
	defer m.stopRuntime()
	now := time.Now()
	status := service.Status{Active: true, State: "active", PID: 101, StartTimestampMonotonic: 100,
		StartedAt: now.Add(-time.Hour)}
	m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeStatus, Instance: 1, ObservedAt: now.Add(-time.Second),
		Snapshot: app.RuntimeSnapshot{State: "ready", Service: status}})
	m.runtime.history.Observe(app.RuntimeSnapshot{State: "ready", ObservedAt: now.Add(-time.Second), Traffic: &controller.Traffic{Up: 10}}, now)
	status.StartedAt = status.StartedAt.Add(time.Microsecond)
	if m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeStatus, Instance: 1, ObservedAt: now.Add(-time.Millisecond),
		Snapshot: app.RuntimeSnapshot{State: "ready", Service: status}}) {
		t.Fatal("a clock recalibration requested another full settings/profile snapshot")
	}
	if m.snapshot.Service.StartedAt != status.StartedAt || len(m.runtime.history.Points()) != 1 {
		t.Fatal("heartbeat lost the latest anchor or cleared same-process history")
	}
	status.StartTimestampMonotonic = 200
	status.StartedAt = now.Add(-time.Second)
	if !m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeStatus, Instance: 2, ObservedAt: now,
		Snapshot: app.RuntimeSnapshot{State: "ready", Service: status}}) {
		t.Fatal("reused PID with a different process start was not a state change")
	}
	if len(m.runtime.history.Points()) != 0 {
		t.Fatal("reused PID inherited the previous process's traffic history")
	}
	// A stream interruption changes monitoring health without changing the
	// current process label or hiding its valid elapsed time.
	m.runtime.snapshot.TrafficError = "stream unavailable"
	m.snapshot.Service = status
	m.snapshot.Version, m.snapshot.RunningVersion = "v1.19.33", "v1.19.33"
	o := m.navigationOptions()
	plain := ansi.Strip(strings.Join(overviewFrame(o).Card("overview.card.dashboard.control.core", 72).Lines, "\n"))
	if !strings.Contains(plain, "● Running") || !strings.Contains(plain, "Monitoring unavailable") {
		t.Fatalf("source failure replaced the process state:\n%s", plain)
	}
}
