package tui

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
)

func TestConnectionsFrameRefreshesInPlaceChanges(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{})
	rows := m.runtime.snapshot.Connections.Connections
	m.connections.Search.SetValue("one.example")
	m.layout()
	if !hasAction(m.targets, "connection.first") || hasAction(m.targets, "connection.second") {
		t.Fatal("initial frame did not apply the filter")
	}

	// Reuse the backing array, source pointer, timestamp and row count.
	rows[0].Metadata.Host, rows[1].Metadata.Host = rows[1].Metadata.Host, rows[0].Metadata.Host
	m.renderLayout()
	if hasAction(m.targets, "connection.first") || !hasAction(m.targets, "connection.second") {
		t.Fatal("render retained the previous frame's filtered rows")
	}
	if m.connections.Frame != nil {
		t.Fatal("render retained frame data for the next action")
	}
	rows[1].Start = rows[1].Start.Add(time.Second)
	m.connections.Selected = "second"
	m.openSelectedConnection()
	if m.connections.Detail == nil || !m.detailActive() {
		t.Fatal("the current row was not selected")
	}
	rows[1].Start = rows[1].Start.Add(time.Second)
	m.layout()
	if m.detailActive() || m.canCloseDetail() || hasAction(m.targets, "conn.close") {
		t.Fatal("a reused ID inherited the previous lifetime's close action")
	}
}

func TestConnectionNavigationTargetsMatchRenderedGeometry(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{})
	for _, size := range [][2]int{{120, 32}, {80, 24}, {40, 10}} {
		m.width, m.height = size[0], size[1]
		for _, query := range []string{"", "none.invalid"} {
			m.connections.Search.SetValue(query)
			m.runtime.snapshot.ConnectionsError = "fixture connection warning"
			width := dashboardBodyWidth(m.dashboardOptions())
			_, painted := m.connectionsBody(width)
			if targets := m.contentTargets(); !slices.Equal(targets, painted) {
				t.Fatalf("navigation diverged from painted rows at %v with filter %q", size, query)
			}
		}
	}
}

func BenchmarkConnections5000(b *testing.B) {
	backend := &fakeBackend{}
	m := newTestModel(b.Context(), backend, "en")
	b.Cleanup(func() { m.stopRuntime() })
	m.snapshotReady, m.snapshot.Installed, m.snapshot.ConfigReady = true, true, true
	m.snapshot.Service = service.Status{Active: true, State: "active"}
	m.width, m.height, m.page, m.busy = 120, 32, "connections", false
	m.runtime.active, m.runtime.received, m.runtime.snapshot = true, true, liveRuntime()
	rows := make([]controller.Connection, 5000)
	for i := range rows {
		host := fmt.Sprintf("edge-%04d.example.invalid", i*1709%len(rows))
		if i%5 == 0 {
			host = "other.example.invalid"
		}
		rows[i] = fixtureConnection(fmt.Sprintf("conn-%04d", i), host, i)
	}
	m.runtime.snapshot.Connections.Connections = rows
	m.connections.Order = connections.ByDestination
	m.connections.Search.SetValue("edge")
	m.reconcileConnections()
	m.focus = "connection." + m.connections.Selected
	m.layout()
	if got := len(m.filteredConnections()); got != 4000 {
		b.Fatalf("matched %d rows, want 4000", got)
	}
	b.Run("FilterSort", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			m.filteredConnections()
		}
	})
	b.Run("Layout", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			m.layout()
		}
	})
	b.Run("Navigate", func(b *testing.B) {
		current := m
		direction := key("j")
		if next, _ := update(current, direction); next.connections.SelectedIndex != 1 {
			b.Fatal("navigation did not advance")
		}
		b.ReportAllocs()
		for b.Loop() {
			current, _ = update(current, direction)
			if current.connections.SelectedIndex == 3999 {
				direction = key("k")
			} else if current.connections.SelectedIndex == 0 {
				direction = key("j")
			}
		}
	})
}
