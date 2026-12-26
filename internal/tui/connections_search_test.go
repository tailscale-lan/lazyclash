package tui

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
)

func TestConnectionsInvalidRegexRecoversAndKeepsSnapshot(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m := connectionsModel(t, &fakeBackend{})
			m.locale = i18n.New(language)
			before := append([]controller.Connection(nil), m.connectionSnapshot().Connections...)
			generation := m.runtime.generation
			m, _ = update(m, key("/"))
			m = activateSearchOption(t, m, "conn.regex", special(tea.KeyEnter))
			m, _ = update(m, key("/"), paste("["))
			if _, err := m.connections.Filter().Matcher(); err == nil || len(m.filteredConnections()) != 0 || !strings.Contains(ansi.Strip(m.screen), m.tr("connections.invalid_regex")) || !strings.Contains(ansi.Strip(m.screen), "0 / 2") {
				t.Fatal("invalid expression did not report its error and zero filtered count")
			}
			if hasAction(m.targets, "connection.first") || hasAction(m.targets, "connection.second") {
				t.Fatal("invalid search retained stale row actions")
			}
			m, _ = update(m, special(tea.KeyBackspace))
			m, _ = update(m, tea.PasteMsg{Content: `^one\.example\.invalid$`})
			if _, err := m.connections.Filter().Matcher(); err != nil || len(m.filteredConnections()) != 1 || strings.Contains(ansi.Strip(m.screen), m.tr("connections.invalid_regex")) {
				t.Fatal("correcting the expression did not restore its connection")
			}
			if !m.connections.Editing || !m.connections.Search.Focused() || m.runtime.generation != generation || !reflect.DeepEqual(m.connectionSnapshot().Connections, before) {
				t.Fatal("regular expression editing changed monitoring, data or input ownership")
			}
		})
	}
}

func TestConnectionsSearchButtonsKeepPausedActiveAndHistoricalSnapshots(t *testing.T) {
	calls := 0
	m, first := archiveFixture(t, &fakeBackend{control: func(context.Context, string) error { calls++; return nil }, closeConnection: func(context.Context, string, time.Time) error { calls++; return nil }, closeAllConnections: func(context.Context) error { calls++; return nil }})
	m.connectionActivate("conn.pause")
	frozen, frozenClosed := *m.connectionSnapshot(), append(connections.Rows(nil), m.connections.Capture.Archive()...)
	generation := m.runtime.generation
	m, _ = update(m, key("/"), paste("example"))
	for _, id := range []string{"conn.case", "conn.word", "conn.regex"} {
		m = activateSearchOption(t, m, id, key(" "))
	}
	m, _ = update(m, key("/"))
	if !m.connections.CaseSensitive || !m.connections.WholeWord || !m.connections.Regex || !m.connections.Search.Focused() || m.connections.Search.Value() != "example" {
		t.Fatal("returning to the editor lost a matching mode, focus or query")
	}
	for _, value := range []string{"c", "w", "r"} {
		m, _ = update(m, key(value))
	}
	if m.connections.Search.Value() != "examplecwr" || m.page != "connections" || m.quitting {
		t.Fatal("ordinary matching-option letters escaped the editor")
	}
	m.connections.Search.SetValue(`^one\.example\.invalid$`)
	m.connections.CaseSensitive, m.connections.WholeWord = false, false
	m, _ = update(m, special(tea.KeyEnter))
	m.connectionActivate("conn.closed")
	if list := m.filteredConnections(); len(list) != 1 || list.At(0).ID != first.ID || !m.connections.Regex {
		t.Fatal("historical view lost the query or matching modes")
	}
	archiveObserve(&m, nil, time.Now().Add(-time.Second))
	if len(m.connections.Capture.Archive()) != 1 || len(m.connections.Capture.LiveArchive()) != 2 {
		t.Fatal("search stopped live history collection or changed the frozen view")
	}
	m.connectionActivate("conn.active")
	m.connections.Search.SetValue(`^two\.example\.invalid$`)
	if list := m.filteredConnections(); len(list) != 1 || list.At(0).ID != "second" {
		t.Fatal("active frozen snapshot did not use the same matcher")
	}
	m = activateSearchOption(t, m, "conn.regex", special(tea.KeyEnter))
	if m.connections.Regex || m.connections.Editing || !m.connections.Capture.Paused() || !reflect.DeepEqual(*m.connectionSnapshot(), frozen) || !reflect.DeepEqual(m.connections.Capture.Archive(), frozenClosed) || m.runtime.generation != generation || calls != 0 {
		t.Fatal("browsing search options changed paused observations or invoked a backend action")
	}
}

func TestConnectionsMatchingOptionsUseMouseAndPreserveGeometry(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, size := range [][2]int{{160, 45}, {80, 24}, {60, 20}, {40, 16}, {40, 9}} {
			t.Run(fmt.Sprint(language, "/", size), func(t *testing.T) {
				m := connectionsModel(t, &fakeBackend{})
				m.locale = i18n.New(language)
				m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				m, _ = update(m, key("/"), paste("one"))
				field := listSearchTarget(t, m.focusTargets(), "conn.search")
				generation := m.runtime.generation
				for _, id := range []string{"conn.case", "conn.word", "conn.regex"} {
					for remaining := len(m.focusTargets()); m.focus != id && remaining > 0; remaining-- {
						m, _ = update(m, special(tea.KeyTab))
					}
					assertFocus(t, m, id)
					m, _ = clickTarget(t, m, id)
				}
				if !m.connections.CaseSensitive || !m.connections.WholeWord || !m.connections.Regex || m.connections.Editing || m.connections.Search.Value() != "one" || len(m.filteredConnections()) != 1 || m.runtime.generation != generation {
					t.Fatal("matching-option click changed input ownership, query, results or monitoring")
				}
				if got := listSearchTarget(t, m.focusTargets(), "conn.search"); got.X != field.X || got.Y != field.Y || got.W != field.W || got.InputWidth != field.InputWidth {
					t.Fatal("toggling matching options moved the input frame")
				}
				assertScreen(t, m, size[0], size[1])
			})
		}
	}
}

func TestConnectionsSearchClearKeepsModesAndResetFiltersClearsThem(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{})
	m.connections.Search.SetValue("one")
	m.connections.CaseSensitive, m.connections.WholeWord, m.connections.Regex = true, true, true
	generation := m.runtime.generation
	m.connectionActivate("conn.clear")
	if m.connections.Search.Value() != "" || !m.connections.CaseSensitive || !m.connections.WholeWord || !m.connections.Regex || !m.connections.Editing {
		t.Fatal("clear search reset matching modes or failed to return to the editor")
	}
	m.connections.Search.SetValue("[")
	m.connectionActivate("conn.reset-filter")
	if m.connections.Search.Value() != "" || m.connections.CaseSensitive || m.connections.WholeWord || m.connections.Regex || len(m.filteredConnections()) != 2 || m.runtime.generation != generation {
		t.Fatal("clear filters did not reset text and matching modes locally")
	}
}

func TestConnectionsIgnoreAltKeysInDetailsAndConfirmation(t *testing.T) {
	for _, modal := range []string{"details", "confirmation", "network", "busy"} {
		t.Run(modal, func(t *testing.T) {
			m := connectionsModel(t, &fakeBackend{})
			m.connections.Search.SetValue("one")
			m.reconcileConnections()
			switch modal {
			case "details":
				m.connectionActivate("connection.first")
			case "confirmation":
				m, _ = clickTarget(t, m, "conn.close-all")
			case "network":
				m.openDownloads()
			case "busy":
				m.busy = true
			}
			for _, code := range []rune{'c', 'w', 'r'} {
				m, _ = update(m, tea.KeyPressMsg{Code: code, Mod: tea.ModAlt})
			}
			if m.connections.CaseSensitive || m.connections.WholeWord || m.connections.Regex || m.connections.Search.Value() != "one" || m.connections.Editing {
				t.Fatalf("matching shortcut escaped %s", modal)
			}
		})
	}
}
