package tui

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/i18n"
)

func TestSettingsTabBetweenHeaderAndFirstControl(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		for _, size := range [][2]int{{40, 16}, {80, 24}, {96, 24}, {120, 32}} {
			t.Run(fmt.Sprint(lang, size), func(t *testing.T) {
				m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
				directionCleanup(t, &m)
				m.width, m.height, m.locale = size[0], size[1], i18n.New(lang)
				m.navigate("settings")
				m.layout()
				if m.focus != "settings.language" || hasAction(m.focusTargets(), "content") {
					t.Fatalf("settings should start at the first control, got %q", m.focus)
				}
				m, _ = update(m, special(tea.KeyPgDown))
				if m.total > dashboardGeometry(m.dashboardOptions()).Height && m.scroll == 0 {
					t.Fatal("page scrolling should remain available from a control")
				}
				m, _ = update(m, shiftTab())
				if size[0] < 84 {
					if m.focus != settingsSectionsID {
						t.Fatalf("Shift+Tab should reach the section menu, got %q", m.focus)
					}
					m, _ = update(m, special(tea.KeyEnter))
				} else {
					if m.focus != "nav.settings" && m.focus != "menu" {
						t.Fatalf("hidden section button retained a Tab stop: %s", m.focus)
					}
					m, _ = update(m, key("/"))
				}
				if !m.menu.IsOpen() {
					t.Fatal("Enter on the header did not open the section menu")
				}
				m, _ = update(m, special(tea.KeyEscape), special(tea.KeyTab))
				if m.focus != "settings.language" || !m.targetVisible(m.focus) {
					t.Fatalf("Tab should return to the visible language setting, got %q", m.focus)
				}
			})
		}
	}
}

func TestSettingsUnavailableControlsKeepScrollableBody(t *testing.T) {
	m := ready(&fakeBackend{})
	directionCleanup(t, &m)
	m.page, m.focus, m.width, m.height = "settings", "menu", 40, 16
	m.busy, m.keyHints.pending = true, true
	m.layout()
	if body := m.contentTargets(); len(body) != 0 {
		t.Fatalf("expected all controls to be unavailable, got %q", body[0].ID)
	}
	m, _ = update(m, special(tea.KeyTab))
	if m.focus == settingsSectionsID {
		m, _ = update(m, special(tea.KeyTab))
	}
	assertFocus(t, m, "content")
	m, _ = update(m, special(tea.KeyPgDown))
	if m.scroll == 0 {
		t.Fatal("empty settings controls prevented scrolling")
	}
	m.busy, m.keyHints.pending = false, false
	m.layout()
	assertFocus(t, m, "settings.language")
}
