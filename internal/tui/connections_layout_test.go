package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
)

func TestConnectionsTableFits85ColumnsAnd120ColumnTerminal(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{})
	for _, width := range []int{84, 85, 94, 95, 100, 124, 125, 154, 155, 200} {
		body, targets := m.connectionsBody(width)
		assertCanvas(t, body, width, 1000)
		for _, target := range targets {
			if !strings.HasPrefix(target.ID, "connection.") {
				continue
			}
			want := 1
			if width == 84 {
				want = 2
			}
			if target.H != want {
				t.Fatalf("width %d renders %d rows per connection, want %d", width, target.H, want)
			}
		}
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	if hit := findTarget(t, m, "connection.first"); hit.H != 1 {
		t.Fatal("a 120-column terminal still uses the compact list")
	}
}

func TestConnectionsClickDisplayedHeaderSortsFilteredRowsInBothDirections(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m := connectionsModel(t, &fakeBackend{})
			m.locale, m.noColor = i18n.New(language), true
			m.runtime.snapshot.Connections.Connections[0].Chains = []string{"Zulu"}
			m.runtime.snapshot.Connections.Connections[1].Chains = []string{"Alpha"}
			m.runtime.snapshot.Connections.Connections = append(m.runtime.snapshot.Connections.Connections,
				fixtureConnection("hidden", "outside.invalid", 2))
			m.connections.Search.SetValue("example")
			m.notification.Items = nil
			m.reconcileConnections()
			m, _ = update(m, tea.WindowSizeMsg{Width: 200, Height: 40})
			selected := m.connections.Selected
			search := findTarget(t, m, "conn.search")
			m, _ = click(m, search)
			chain := findTarget(t, m, "conn.sort.chain")
			for _, step := range []struct{ arrow, first string }{{"▲", "second"}, {"▼", "first"}} {
				// Click the printed label, independently of the hit region's X.
				line := ansi.Strip(strings.Split(m.View().Content, "\n")[chain.Y])
				label := strings.Index(line, m.tr("connections.chain"))
				if label < 0 {
					t.Fatalf("missing chain header in %q", line)
				}
				m, _ = update(m, tea.MouseClickMsg{X: ansi.StringWidth(line[:label]), Y: chain.Y, Button: tea.MouseLeft})
				list := m.filteredConnections()
				if m.connections.Editing || m.connections.Detail != nil || len(list) != 2 || list.At(0).ID != step.first || m.connections.Selected != selected {
					t.Fatalf("click on chain %s did not sort the filtered rows and preserve selection: %+v", step.arrow, list)
				}
				if m.connections.Search.Value() != "example" || findTarget(t, m, "conn.search") != search || findTarget(t, m, "conn.sort.chain") != chain {
					t.Fatal("clicking the column moved the search or column or discarded the query")
				}
				line = ansi.Strip(strings.Split(m.View().Content, "\n")[chain.Y])
				cell := ansi.Cut(line, chain.X, chain.X+chain.W)
				if !strings.Contains(cell, step.arrow) || strings.Count(line, "▲")+strings.Count(line, "▼") != 1 {
					t.Fatalf("active sort direction is unclear: %q", line)
				}
			}
			if !strings.Contains(m.contextHelp(), m.tr("navigation.connections.action.default_sort")) {
				t.Fatal("focused header did not offer to restore the default order")
			}
			m, _ = update(m, special(tea.KeyEnter))
			heading := ansi.Strip(strings.Split(m.View().Content, "\n")[chain.Y])
			if strings.ContainsAny(heading, "▲▼") || m.connections.Order != connections.ByNewest || m.connections.Reversed ||
				m.filteredConnections().At(0).ID != "first" || m.focus != chain.ID {
				t.Fatal("third activation did not restore newest first and clear the indicator")
			}
			m, _ = click(m, chain)
			m, _ = update(m, key("S"))
			if list := m.filteredConnections(); list.At(0).ID != "first" || m.connections.Order != connections.ByChain {
				t.Fatal("S did not reverse the selected column")
			}
			m, _ = update(m, key("/"), key("S"))
			if m.connections.Search.Value() != "exampleS" {
				t.Fatal("the sort shortcut consumed text in the search field")
			}
		})
	}
}

func TestConnectionsSortFocusAndDirectionSurviveResponsiveLayouts(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{})
	m.notification.Items = nil
	m, _ = update(m, tea.WindowSizeMsg{Width: 200, Height: 40})
	total := findTarget(t, m, "conn.sort.download_total")
	m, _ = click(m, total)
	m, _ = click(m, total)
	for _, width := range []int{120, 60, 200} {
		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 32})
		if !hasAction(m.targets, m.focus) || m.connections.Order != connections.ByDownloadTotal || !m.connections.Reversed {
			t.Fatalf("resizing to %d lost actionable focus or the intended sort direction: focus=%q", width, m.focus)
		}
	}
	if m.focus != total.ID {
		t.Fatalf("returning from compact sort did not focus its visible header: %q", m.focus)
	}
}

func TestConnectionsSortTargetsFollowVisibleColumnsAndHistory(t *testing.T) {
	m, _ := archiveFixture(t, &fakeBackend{})
	for _, closed := range []bool{false, true} {
		if closed {
			m.connectionActivate("conn.closed")
		}
		for _, width := range []int{200, 160, 120, 60, 200} {
			m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 32})
			bodyWidth := dashboardGeometry(m.dashboardOptions()).Width
			for _, field := range []struct {
				id         string
				minWidth   int
				activeOnly bool
			}{
				{"destination", 85, false}, {"protocol", 85, false}, {"chain", 85, false}, {"duration", 85, false},
				{"download_rate", 85, true}, {"upload_rate", 85, true}, {"process", 125, false}, {"rule", 125, false},
				{"download_total", 155, false}, {"upload_total", 155, false},
			} {
				want := bodyWidth >= field.minWidth && !(closed && field.activeOnly)
				if hasAction(m.targets, "conn.sort."+field.id) != want {
					t.Fatalf("closed=%t width=%d: sortable header %s available, want %t", closed, bodyWidth, field.id, want)
				}
			}
			if hasAction(m.targets, "conn.sort") != (bodyWidth < connections.TableMinWidth) {
				t.Fatalf("width %d: compact sort control does not match card layout", bodyWidth)
			}
		}
	}
}
