package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func TestNavigationShellBusyNoticeCancelsRealOperationWithoutQuitting(t *testing.T) {
	m := ready(&fakeBackend{})
	m.width, m.height = 120, 32
	ctx := m.newJob("action")
	m.message = "Updating subscription"
	m.syncNotification()
	m.notification.Items[0].ShowAfter = time.Time{} // The operation has passed the quiet-progress delay.
	m.layout()
	if len(m.notification.Items) != 1 || m.notification.Items[0].Kind != "working" {
		t.Fatal("real operation did not produce a working notification")
	}
	id := m.notification.Items[0].ID
	m.focus = "content"
	m, _ = update(m, special(tea.KeyEscape))
	if ctx.Err() != nil || m.focus != "nav.overview" || !m.busy {
		t.Fatal("Esc must return to navigation without cancelling the operation")
	}
	m, _ = click(m, findTarget(t, m, fmt.Sprintf("notification.cancel.%d", id)))
	if ctx.Err() == nil || m.quitting || !m.busy || m.job != "action" {
		t.Fatal("notice cancellation did not wait for operation cleanup independently of quitting")
	}
}

func TestNavigationShellConnectionConfirmationOwnsPageShortcuts(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{})
	m, _ = clickTarget(t, m, "conn.close-all")
	for _, digit := range []string{"1", "2", "3", "4", "5", "6", "7"} {
		m, _ = update(m, key(digit))
		if m.page != "connections" || !m.connections.Confirming || m.focus != "conn.cancel" {
			t.Fatalf("%s escaped the connection confirmation", digit)
		}
	}
	m, _ = update(m, ctrlT())
	if m.keyHints.hidden || m.keyHints.generation != 0 || m.keyHints.pending || !m.connections.Confirming {
		t.Fatal("connection confirmation leaked Ctrl+T to the global display shortcut")
	}
}

func TestNavigationShellTextInputsOwnQuestionMarks(t *testing.T) {
	for _, page := range []string{"profiles", "connections", "rules", "logs"} {
		t.Run(page, func(t *testing.T) {
			m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: page == "profiles"}})
			m.page = page
			if page == "profiles" {
				m, _ = update(m, key("a"))
			} else {
				m, _ = update(m, key("/"))
			}
			m, _ = update(m, key("?"), key("？"), ctrlT())
			input, _, editing := m.activeInputField()
			if !editing || input.Value() != "?？" || m.keyHints.generation != 0 || m.page != page {
				t.Fatalf("question marks escaped the editor: value=%q editing=%t changed=%t", input.Value(), editing, m.keyHints.generation != 0)
			}
		})
	}
}

func TestNavigationShellBusyHintToggleAndQuitRespectCleanup(t *testing.T) {
	m := ready(&fakeBackend{})
	m.width, m.height = 120, 32
	ctx := m.newJob("action")
	m.message = "Updating subscription"
	m.syncNotification()
	m.focus = "content"
	m.layout()
	m, save := update(m, ctrlT())
	m = finishKeyHintsSave(t, m, save)
	if !m.keyHints.hidden || m.focus != "content" || !m.busy || ctx.Err() != nil {
		t.Fatal("hiding the footer disturbed the underlying focus or operation")
	}
	m, cmd := update(m, key("q"))
	if cmd != nil || !m.quitting || !m.busy || ctx.Err() == nil {
		t.Fatal("quitting after a display change did not wait for safe operation cleanup")
	}
	m, cmd = update(m, resultMsg{id: m.id})
	if m.busy {
		t.Fatal("operation completion did not release busy state")
	}
	expectQuit(t, cmd)
}

func TestNavigationShellDrawerTabRestoresContentWithoutActivation(t *testing.T) {
	for _, modifiers := range []tea.KeyMod{0, tea.ModShift} {
		t.Run(fmt.Sprint(modifiers), func(t *testing.T) {
			m := ready(&fakeBackend{})
			m.width, m.height = 80, 24
			m.pageViews = map[string]pageViewState{"settings": {focus: "key-hints.toggle"}}
			m.browsePage("settings")
			m.sidebarOpen = true
			m.layout()
			m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: modifiers})
			if m.sidebarOpen || m.focus != "key-hints.toggle" || m.keyHints.generation != 0 || m.keyHints.hidden {
				t.Fatal("drawer Tab did not restore content without activating it")
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.sidebarOpen || m.focus != "menu" || m.page != "settings" {
				t.Fatal("Esc did not return to the compact navigation entry")
			}
		})
	}
}

func TestNavigationShellHintResizeKeepsFocusedListRowVisible(t *testing.T) {
	m := ready(&fakeBackend{})
	m.width, m.height = 120, 32
	m.page, m.keyHints.hidden = "proxies", true
	m.snapshot.Installed, m.snapshot.Service.Active = true, true
	for i := 0; i < 40; i++ {
		m.snapshot.Groups = append(m.snapshot.Groups, controller.Group{Name: fmt.Sprintf("Group %02d", i), Type: "Selector", Now: "DIRECT"})
	}
	m.focus = "group.30"
	for _, target := range m.contentTargets() {
		if target.ID == m.focus {
			m.revealBodyTarget(target)
			break
		}
	}
	m.layout()
	if !hasAction(m.targets, m.focus) {
		t.Fatal("fixture did not position the focused row in the visible viewport")
	}
	m, save := update(m, ctrlT())
	m = finishKeyHintsSave(t, m, save)
	if m.keyHints.hidden || !hasAction(m.targets, m.focus) {
		t.Fatal("restoring the hint bar hid the focused row")
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 20})
	if !hasAction(m.targets, m.focus) || strings.HasPrefix(m.focus, "nav.") || m.sidebarOpen {
		t.Fatal("resize lost the visible content focus after the footer changed")
	}
	assertScreen(t, m, m.width, m.height)
}
