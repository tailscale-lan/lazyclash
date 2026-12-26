package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func connectionRateSnapshot(at time.Time, rows ...controller.Connection) app.RuntimeSnapshot {
	return app.RuntimeSnapshot{
		State: "ready", ObservedAt: at, RunningVersion: "v1.19.33", Service: service.Status{PID: 123},
		Connections: &controller.ConnectionSnapshot{UploadTotal: 10000, DownloadTotal: 20000, Connections: rows},
	}
}

func TestConnectionSortModesHaveStableIdentityTies(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{})
	rows := []controller.Connection{
		{
			ID: "c", Start: time.Unix(30, 0), Upload: 30, Download: 10,
			Metadata: controller.ConnectionMetadata{Host: "Zulu", Network: "TCP", Process: " zeta "},
			Chains:   []string{"alpha", "Zulu"}, Rule: "RuleSet", RulePayload: "beta",
		},
		{
			ID: "b", Start: time.Unix(20, 0), Upload: 40, Download: 30,
			Metadata: controller.ConnectionMetadata{Host: "alpha", Network: "udp", Process: "Zeta"},
			Chains:   []string{"zulu", "alpha"}, Rule: "RuleSet", RulePayload: "zulu",
		},
		{
			ID: "a", Start: time.Unix(20, 0), Upload: 40, Download: 20,
			Metadata: controller.ConnectionMetadata{DestinationIP: "Alpha", Network: "tcp", Process: "alpha"},
			Chains:   []string{"DIRECT", "BETA"}, Rule: "RuleSet", RulePayload: "alpha",
		},
		{ID: "d", Download: -1, Upload: -1},
	}
	m.runtime.snapshot = connectionRateSnapshot(time.Unix(100, 0), rows...)
	at := m.runtime.snapshot.ObservedAt
	prior := slices.Clone(rows)
	prior[0].Upload = 0
	prior[1].Upload, prior[1].Download = 30, 10
	prior[2].Upload, prior[2].Download = 20, 0
	m.connections.Capture.Observe(connectionRateSnapshot(at.Add(-time.Second), prior...), at, "")
	m.connections.Capture.Observe(m.runtime.snapshot, at, "")
	tests := []struct {
		order           connections.Sort
		first, reversed string
	}{
		{connections.ByNewest, "cabd", "abcd"},
		{connections.ByDownloadRate, "abcd", "cabd"},
		{connections.ByUploadRate, "cabd", "bacd"},
		{connections.ByDownloadTotal, "bacd", "cabd"},
		{connections.ByUploadTotal, "abcd", "cabd"},
		{connections.ByDuration, "abcd", "cabd"},
		{connections.ByDestination, "abcd", "cabd"},
		{connections.ByProtocol, "acbd", "bacd"},
		{connections.ByProcess, "abcd", "bcad"},
		{connections.ByChain, "bacd", "cabd"},
		{connections.ByRule, "acbd", "bcad"},
	}
	for _, test := range tests {
		t.Run(test.order.Label(false, i18n.Localizer{}, widget.BasicIcons), func(t *testing.T) {
			m.connections.Order = test.order
			for i, want := range []string{test.first, test.reversed} {
				m.connections.Reversed = i == 1
				var ids strings.Builder
				rows := m.filteredConnections()
				for i := range rows {
					ids.WriteString(rows.At(i).ID)
				}
				if ids.String() != want {
					t.Fatalf("reversed=%t: got %q, want %q", m.connections.Reversed, ids.String(), want)
				}
			}
		})
	}
	if rows[0].ID != "c" || rows[1].ID != "b" {
		t.Fatal("sorting reordered the runtime snapshot")
	}
}
