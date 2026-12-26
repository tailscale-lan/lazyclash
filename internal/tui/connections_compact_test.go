package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
)

func TestConnectionsCompactDashboard(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m := connectionsModel(t, &fakeBackend{})
			m.locale = i18n.New(language)
			m.width, m.height = 40, 16
			snapshot := &m.runtime.snapshot
			snapshot.Connections.Connections = nil
			for i := range 48 {
				row := fixtureConnection(fmt.Sprintf("row-%d", i), fmt.Sprintf("test-%d.example.invalid", i), 48-i)
				row.Chains = []string{"HK 01", "PROXY"}
				snapshot.Connections.Connections = append(snapshot.Connections.Connections, row)
			}
			m.connections.Capture.Observe(*snapshot, snapshot.ObservedAt, "fixture")
			snapshot.ObservedAt = snapshot.ObservedAt.Add(time.Second)
			for i := range snapshot.Connections.Connections {
				snapshot.Connections.Connections[i].Download += 4096
			}
			m.connections.Capture.Observe(*snapshot, snapshot.ObservedAt, "fixture")
			m.reconcileConnections()
			m.layout()

			plain := ansi.Strip(m.screen)
			if strings.Count(plain, "48") != 1 || hasAction(m.targets, "conn.regex") {
				t.Fatalf("idle toolbar duplicated counts or matching controls:\n%s", plain)
			}
			search, sort := findTarget(t, m, "conn.search"), findTarget(t, m, "conn.sort")
			if search.H != 1 || search.Y != sort.Y || search.X < sort.X+sort.W {
				t.Fatalf("search and sort should share a row: %+v, %+v", search, sort)
			}
			lines := strings.Split(plain, "\n")
			for i := range 5 {
				row := findTarget(t, m, fmt.Sprintf("connection.row-%d", i))
				if row.H != 2 || !strings.Contains(lines[row.Y], "TCP") || !strings.Contains(lines[row.Y], fmt.Sprintf("test-%d.example.invalid:443", i)) ||
					!strings.Contains(lines[row.Y+1], "PROXY → HK 01") || !strings.Contains(lines[row.Y+1], "↓4.0 KiB/s") {
					t.Fatalf("incomplete compact record %d:\n%s", i, plain)
				}
			}
			m, _ = click(m, search)
			if !m.connections.Editing || findTarget(t, m, "conn.search").H != 3 || !hasAction(m.targets, "conn.regex") {
				t.Fatal("click did not open the complete search editor")
			}
			m, _ = update(m, special(tea.KeyTab))
			assertFocus(t, m, "conn.case")
			m, _ = update(m, key("/"), special(tea.KeyEscape))
			if findTarget(t, m, "conn.search") != search || !hasAction(m.targets, "connection.row-4") {
				t.Fatal("leaving an empty editor did not reclaim space for five rows")
			}
		})
	}
}
