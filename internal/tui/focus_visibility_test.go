package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
)

func TestOffscreenEditorHintsFollowThePaintedField(t *testing.T) {
	check := func(m Model, hint string) {
		t.Helper()
		lines := strings.Split(ansi.Strip(m.screen), "\n")
		want, _, _ := strings.Cut(m.tr(hint), " · ")
		if !strings.Contains(lines[len(lines)-1], want) {
			t.Fatalf("%s: expected %q on the footer, got %q", m.focus, want, lines[len(lines)-1])
		}
	}
	setup := inlineScrolledAway(t, "setup.version-input", 10)
	directionCleanup(t, &setup)
	check(setup, "navigation.hints.reveal")
	setup.scroll = setup.total
	setup.notification.Items = []notice.Item{{ID: 1, Page: setup.page, Kind: "error", Message: "Refresh failed", Details: "Try again."}}
	setup.layout()
	if notice.Covering(setup.notification.Overlays, setup.focus) == "" {
		t.Fatal("expected the version editor to be under the error notice")
	}
	check(setup, "navigation.hints.covered")

	m := profileNavigationModel(40, 16)
	directionCleanup(t, &m)
	m, _ = update(m, key("a"), paste("https://example.invalid/demo"))
	for range 3 {
		m, _ = update(m, tea.MouseWheelMsg{X: 9, Y: 10, Button: tea.MouseWheelDown})
	}
	check(m, "navigation.hints.reveal")
	m, _ = update(m, special(tea.KeyEnter))
	if !m.inputVisible(m.focus) || m.busy {
		t.Fatal("locating the address did not restore an editable field")
	}
}

func TestOffscreenServiceControlNeedsVisibleFreshActivation(t *testing.T) {
	for _, size := range [][2]int{{40, 16}, {80, 24}, {120, 22}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			s := settingsTestSnapshot()
			s.Service.State, s.Service.Active, s.Service.PID = "active", true, 123
			var requests []string
			m := ready(&fakeBackend{snapshot: s, control: func(_ context.Context, action string) error {
				requests = append(requests, action)
				return nil
			}})
			t.Cleanup(m.cancel)
			m.locale = i18n.New(i18n.Chinese)
			m.width, m.height = size[0], size[1]
			m.navigate("settings")
			m.layout()
			for i := 0; i < 100 && m.focus != "restart"; i++ {
				m, _ = update(m, special(tea.KeyTab))
			}
			if m.focus != "restart" || !m.targetVisible(m.focus) {
				t.Fatal("Tab did not reach the visible restart button")
			}
			m, _ = update(m, special(tea.KeyHome))
			if m.targetVisible(m.focus) || m.focus != "restart" {
				t.Fatal("Home should leave the focused restart button outside the viewport")
			}
			lines := strings.Split(ansi.Strip(m.screen), "\n")
			if footer := lines[len(lines)-1]; !strings.Contains(footer, "Enter 定位") || strings.Contains(footer, "重启") {
				t.Fatalf("footer did not describe the next action: %s", footer)
			}
			m, _ = update(m, special(tea.KeyEnter))
			if m.busy || !m.targetVisible("restart") || m.focus != "restart" {
				t.Fatal("Enter must only reveal the offscreen control")
			}
			m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
			if m.busy {
				t.Fatal("held Enter should not execute the revealed action")
			}
			m, cmd := update(m, special(tea.KeyEnter))
			if !m.busy {
				t.Fatal("a fresh Enter should activate the visible control")
			}
			actionCmd(t, cmd)()
			if len(requests) != 1 || requests[0] != "restart" {
				t.Fatalf("expected a single explicit restart, got %v", requests)
			}
		})
	}
}

func TestOffscreenLanguageAndReverseTraversal(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	t.Cleanup(m.cancel)
	m.width, m.height = 40, 16
	m.navigate("settings")
	m.layout()
	m, _ = update(m, special(tea.KeyEnd))
	if m.focus != "settings.language" || m.targetVisible(m.focus) {
		t.Fatal("expected a scrolled-away language control")
	}
	m, _ = update(m, special(tea.KeySpace))
	if !m.targetVisible(m.focus) || m.menu.IsOpen() {
		t.Fatal("Space must reveal the language control without opening its menu")
	}
	m, _ = update(m, special(tea.KeySpace))
	if !m.menu.IsOpen() {
		t.Fatal("visible language menu did not open")
	}
	m, _ = update(m, special(tea.KeyEscape), special(tea.KeyTab), special(tea.KeyEnd), shiftTab())
	if m.focus != "settings.language" || !m.targetVisible(m.focus) {
		t.Fatalf("Shift+Tab lost the logical previous stop: %s", m.focus)
	}
}

func TestNoticeMustBeClearedBeforeActingOnCoveredControl(t *testing.T) {
	for _, id := range []string{"core.toggle", "restart", "profiles.refresh.0"} {
		t.Run(id, func(t *testing.T) {
			s := settingsTestSnapshot()
			s.Service.State, s.Service.Active, s.Service.PID = "active", true, 123
			var m Model
			if id == "profiles.refresh.0" {
				m = profileNavigationModel(40, 16)
			} else {
				m = ready(&fakeBackend{snapshot: s})
				m.width, m.height = 40, 16
				if id == "restart" {
					// Maintenance is last. Use a short viewport and the pending
					// restart note to bring its button under the notification.
					m.width, m.height = 30, 8
					m.snapshot.GeoRestartPending = true
					m.navigate("settings")
				} else {
					m.navigate("overview")
				}
			}
			t.Cleanup(m.cancel)
			m.focus = id
			m.layout()
			for _, hit := range m.contentTargets() {
				if hit.ID == id {
					m.scroll = hit.Y
					break
				}
			}
			m.layout()
			findTarget(t, m, id)
			m.notification.Items = []notice.Item{{ID: 1, Page: m.page, Kind: "error",
				Message: "Refresh failed due to network interruption. Check your network connection.",
				Details: "Resolve the networking issue, then try again."}}
			m.layout()
			if m.targetVisible(id) || notice.Covering(m.notification.Overlays, id) == "" {
				t.Fatalf("expected the notice to cover %s", id)
			}
			m, _ = update(m, special(tea.KeyEnter))
			if m.focus != "notification.close.1" || len(m.notification.Items) != 1 || m.busy || m.form != "" {
				t.Fatalf("expected to focus the notice without dismissing it or activating %s, focus %q", id, m.focus)
			}
			m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
			if len(m.notification.Items) == 0 {
				t.Fatal("held Enter dismissed the notice")
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.focus != id || !m.targetVisible(id) || m.busy {
				t.Fatalf("dismissing the notice should restore %s without activation, focus %q", id, m.focus)
			}
		})
	}
}

func TestOffscreenListActivationRestoresScrolledRow(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{special(tea.KeyEnter), key("x")} {
		t.Run(k.String(), func(t *testing.T) {
			m := connectionsModel(t, &fakeBackend{})
			for i := range 30 {
				c := fixtureConnection(fmt.Sprintf("extra%d", i), "example.invalid", -i-1)
				m.runtime.snapshot.Connections.Connections = append(m.runtime.snapshot.Connections.Connections, c)
			}
			m.reconcileConnections()
			m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
			row := findTarget(t, m, "connection.first")
			m, _ = update(m, tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: row.X, Y: row.Y})
			if m.targetVisible("connection.first") {
				t.Fatal("fixture did not scroll away from the first row")
			}
			m, _ = update(m, k)
			if m.connections.Detail != nil || !m.targetVisible("connection.first") {
				t.Fatal("first key must locate the row without opening it")
			}
			m, _ = update(m, k)
			if m.connections.Detail == nil || m.connections.Detail.ID != "first" {
				t.Fatal("second key did not open the intended row")
			}
		})
	}
}

func TestOffscreenProxyGroupAndSubscriptionActions(t *testing.T) {
	t.Run("group", func(t *testing.T) {
		m, _ := proxiesModel(t, 40, 16)
		setProxyTestGroup(&m, "")
		m.focus = "group.0"
		m.layout()
		findTarget(t, m, m.focus)
		m.scroll = m.total
		m.layout()
		if m.targetVisible(m.focus) {
			t.Fatal("group is still visible")
		}
		m, _ = update(m, special(tea.KeyEnter))
		if m.proxies.ActiveGroup != "" || m.focus != "group.0" || !m.targetVisible(m.focus) {
			t.Fatal("offscreen group was opened or not restored")
		}
		m, _ = update(m, special(tea.KeyEnter))
		if m.proxies.ActiveGroup == "" {
			t.Fatal("visible group did not open")
		}
	})
	t.Run("profile", func(t *testing.T) {
		names := []string{"work", "travel", "office", "four", "five", "six"}
		s := settingsTestSnapshot()
		s.Profiles, s.ProfileDetails = names, profileFixtures(names...)
		m := profileInteractionsModel(&fakeBackend{snapshot: s}, 40, 16)
		t.Cleanup(m.cancel)
		m.focus = "profiles.refresh.0"
		m.layout()
		findTarget(t, m, m.focus)
		m.scroll = m.total
		m.layout()
		if m.targetVisible(m.focus) {
			t.Fatal("refresh action is still visible")
		}
		m, _ = update(m, special(tea.KeySpace))
		if m.busy || m.focus != "profiles.refresh.0" || !m.targetVisible(m.focus) {
			t.Fatal("offscreen subscription action ran or was not restored")
		}
	})
}
