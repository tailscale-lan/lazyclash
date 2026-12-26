package tui

import (
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func TestConnectionsFollowProcessAcrossIndependentRuntimeEvents(t *testing.T) {
	m := runtimeModel(t, &fakeBackend{})
	m.runtime.active = true
	at := time.Now().Add(-time.Minute)
	emit := func(event app.RuntimeEvent) {
		at = at.Add(time.Second)
		event.ObservedAt, event.Snapshot.ObservedAt = at, at
		event.Installation = "fixture"
		m.acceptRuntimeEvent(event)
	}
	status := liveRuntime()
	status.Service.PID, status.Service.StartTimestampMonotonic = 123, 5
	status.RunningVersion, status.Generation = "", "first"
	status.Traffic, status.Connections, status.Memory = nil, nil, nil
	emit(app.RuntimeEvent{Source: app.RuntimeStatus, Instance: 1, Snapshot: status})
	row := fixtureConnection("active", "example.invalid", 0)
	ended := fixtureConnection("ended", "closed.invalid", 1)
	emit(app.RuntimeEvent{Source: app.RuntimeConnections, Instance: 1, Connections: &controller.ConnectionSnapshot{Connections: []controller.Connection{row, ended}}})
	capture := &m.connections.Capture
	capture.Pause(m.runtime.snapshot, at)

	// Both the independent version query and a hot reload can precede the next sample.
	emit(app.RuntimeEvent{Source: app.RuntimeVersion, Instance: 1, Snapshot: app.RuntimeSnapshot{RunningVersion: "v1.19.33"}})
	status.Generation = "reloaded"
	emit(app.RuntimeEvent{Source: app.RuntimeStatus, Instance: 1, Snapshot: status})
	row.Download += 300
	emit(app.RuntimeEvent{Source: app.RuntimeConnections, Instance: 1, Connections: &controller.ConnectionSnapshot{Connections: []controller.Connection{row}}})
	if !capture.Paused() || capture.Generation() != 0 || len(capture.Archive()) != 0 || len(capture.LiveArchive()) != 1 {
		t.Error("version discovery or hot reload disrupted paused and live observations")
	}
	if rate := capture.LiveRate(row.ID); !rate.Valid || rate.Download != 100 {
		t.Errorf("same process lost live rate across version discovery and reload: %+v", rate)
	}

	status.Service.StartTimestampMonotonic++
	emit(app.RuntimeEvent{Source: app.RuntimeStatus, Instance: 2, Snapshot: status})
	if capture.Paused() || capture.Generation() != 1 || len(capture.LiveArchive()) != 0 {
		t.Error("a replacement process reusing the PID inherited the pause or archive")
	}
	emit(app.RuntimeEvent{Source: app.RuntimeConnections, Instance: 2, Connections: &controller.ConnectionSnapshot{Connections: []controller.Connection{row}}})
	if capture.LiveRate(row.ID).Valid || len(capture.LiveArchive()) != 0 {
		t.Error("first sample after restart reused the old process baseline")
	}
}
