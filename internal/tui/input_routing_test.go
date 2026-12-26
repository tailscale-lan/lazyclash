package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestInputOnlyReachesTheVisiblePage(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{})
	m.focusConnectionSearch()
	m.connections.Search.SetValue("keep")
	// An outgoing search's focus flag can outlive the frame it was painted in.
	m.page = "rules"
	m.rules.Editing = true
	m.rules.Search.Focus()
	m.focus = "rules.search"
	m.forwardTextInput(tea.PasteMsg{Content: "visible"})
	if m.rules.Search.Value() != "visible" || m.connections.Search.Value() != "keep" {
		t.Fatal("paste reached the previous page's editor")
	}
	m.sidebarOpen = true
	m.forwardTextInput(tea.PasteMsg{Content: "behind drawer"})
	if _, _, active := m.activeInputField(); active || m.rules.Search.Value() != "visible" {
		t.Fatal("hidden search retained input behind navigation")
	}
}

func TestConnectionConfirmationOwnsInputBeforePageSearch(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{})
	m, _ = clickTarget(t, m, "conn.close-all")
	m.connections.Editing = true
	m.connections.Search.Focus()
	m.connections.Search.SetValue("keep")
	m.forwardTextInput(tea.PasteMsg{Content: "y"})
	if _, _, active := m.activeInputField(); active || m.connections.Search.Value() != "keep" || m.busy {
		t.Fatal("confirmation leaked paste or cursor to a hidden search")
	}
	m.handleKey(special(tea.KeyEscape))
	if m.connections.Confirming || m.busy || m.connections.Search.Value() != "keep" {
		t.Fatal("Escape did not dismiss only the topmost surface")
	}
}

func TestDismissingDrawerLeavesSearchTextButReleasesKeys(t *testing.T) {
	for _, page := range []string{"connections", "rules", "proxies", "logs"} {
		for _, dismiss := range []string{"outside", "escape"} {
			t.Run(page+"/"+dismiss, func(t *testing.T) {
				var m Model
				switch page {
				case "proxies":
					m, _ = proxiesModel(t, 80, 24)
				case "logs":
					m = runtimeModel(t, &fakeBackend{})
					m.navigate("logs")
				default:
					m, _ = searchFieldModel(t, page, 80, 24)
				}
				m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
				m, _ = update(m, key("/"), key("a"))
				if input, _, ok := m.activeInputField(); !ok || input.Value() != "a" {
					t.Fatal("search did not accept text")
				}
				m, _ = clickTarget(t, m, "menu")
				if !m.sidebarOpen {
					t.Fatal("drawer did not open")
				}
				if dismiss == "escape" {
					m, _ = update(m, special(tea.KeyEscape))
				} else {
					m, _ = update(m, tea.MouseClickMsg{Button: tea.MouseLeft, X: 78, Y: 10})
				}
				m, _ = update(m, paste("hidden"))
				if m.focus != "menu" || m.sidebarOpen {
					t.Fatalf("drawer retained focus: %s", m.focus)
				}
				input, _, active := m.activeInputField()
				if active || input.Value() != "a" || input.Focused() {
					t.Fatalf("search after %s: %q, active=%t", dismiss, input.Value(), active)
				}
				m, _ = update(m, key("1"))
				if m.page != "overview" {
					t.Fatalf("numeric navigation leaked into %s", m.page)
				}
			})
		}
	}
}

func TestHiddenSourceDialogRejectsPasteAndKeys(t *testing.T) {
	m := runtimeModel(t, &fakeBackend{})
	m.navigate("overview")
	m.layout()
	m, _ = update(m, key("a"))
	if m.form != "source" || !m.input.Focused() {
		t.Fatal("expected source dialog")
	}
	before := m.input.Value()
	m, _ = update(m, tea.WindowSizeMsg{Width: 20, Height: 7})
	if _, _, active := m.activeInputField(); active || len(m.targets) > 0 {
		t.Fatal("hidden dialog retained an active input")
	}
	m, _ = update(m, key("z"), paste("hidden"))
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if input, _, active := m.activeInputField(); !active || input.Value() != before {
		t.Fatalf("dialog changed under resize notice: %q", m.input.Value())
	}
}

func TestHiddenPortsDialogRejectsPasteAndKeysUntilVisible(t *testing.T) {
	b := &fakeBackend{}
	b.snapshot.Installed = true
	m := portsModel(t, b)
	m.network.Mixed.SetValue("7897")
	for _, size := range []tea.WindowSizeMsg{{Width: 20, Height: 8}, {Width: 5, Height: 2}, {Width: 80, Height: 9}} {
		m, _ = update(m, size)
		_, _, active := m.activeInputField()
		m, _ = update(m, key("9"), paste("8"))
		if active || m.network.Mixed.Value() != "7897" {
			t.Fatalf("%dx%d: hidden editor received input: active=%v value=%q", size.Width, size.Height, active, m.network.Mixed.Value())
		}
		m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
		if _, field, ok := m.activeInputField(); !ok || field != "ports.mixed" {
			t.Fatal("restoring the terminal lost the focused port")
		}
	}
	m, _ = update(m, paste("6"))
	if m.network.Mixed.Value() == "7897" {
		t.Fatal("visible editor did not resume accepting paste")
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 20, Height: 8})
	m, _ = update(m, special(tea.KeyEscape))
	if m.network.Open {
		t.Fatal("resize notice consumed Escape")
	}
}
