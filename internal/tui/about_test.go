package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func TestAboutRestoresFocusAndDrawer(t *testing.T) {
	for _, width := range []int{48, 80, 120, 160} {
		m := clientUpdateTestModel(t, width, 24)
		m.theme, m.colorProfile, m.noColor = prefs.ThemeDark, colorprofile.TrueColor, false
		m.layout()
		if !dashboardGeometry(m.dashboardOptions()).Sidebar {
			m.openDrawer()
			m.layout()
		}
		if strings.Count(settingsPaintedTarget(t, m.View().Content, m.targets, "logo"), "lazyClash") != 1 {
			t.Fatalf("%d: expected lazyClash in the logo region", width)
		}
		before, scroll, drawer := m.focus, m.scroll, m.sidebarOpen
		m, _ = clickTarget(t, m, "logo")
		if m.about == nil || !strings.Contains(m.View().Content, "github.com/tailscale-lan/lazyclash") || m.clientUpdate.request != nil || m.busy {
			t.Fatalf("%d: logo did not open local About", width)
		}
		m, _ = update(m, key("7"), key("s"), key("Z"))
		if !strings.Contains(m.View().Content, "夜晚") || m.theme != prefs.ThemeDark {
			t.Fatal("scene changed preferences")
		}
		m, _ = update(m, key("q"))
		if m.about != nil || m.quitting || m.page != "settings" || m.focus != before || m.scroll != scroll || m.sidebarOpen != drawer {
			t.Fatalf("%d: lost focus %q -> %q or drawer", width, before, m.focus)
		}
		m.focus = "nav.settings"
		m, _ = update(m, key("a"))
		if m.about == nil {
			t.Fatal("navigation shortcut did not open About")
		}
		m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 30})
		if m.width != 120 || m.height != 30 || strings.Count(m.View().Content, "\n") != 29 {
			t.Fatal("resize did not reach both layers")
		}
		m, _ = update(m, special(tea.KeyEscape))
		if m.about != nil || m.focus != "nav.settings" {
			t.Fatal("lost sidebar focus")
		}
	}
}

func TestAboutFromGeneralSettings(t *testing.T) {
	for _, width := range []int{40, 120} {
		m := clientUpdateTestModel(t, width, 10)
		m.focus = settings.AdvancedID
		m.revealContentFocus()
		m.layout()
		m, _ = update(m, special(tea.KeyDown))
		if m.focus != settings.AboutID || !strings.Contains(m.contextHelp(), m.tr("about.title")) {
			t.Fatalf("%d: About is missing after the advanced settings", width)
		}
		scroll := m.scroll
		m, _ = update(m, special(tea.KeyEnter))
		if m.about == nil || m.clientUpdate.request != nil {
			t.Fatalf("%d: Enter should open About without checking for updates", width)
		}
		m, _ = update(m, special(tea.KeyEscape))
		if m.about != nil || m.page != "settings" || m.focus != settings.AboutID || m.scroll != scroll {
			t.Fatalf("%d: lost settings position on return", width)
		}
		m, _ = update(m, special(tea.KeyUp))
		m, _ = clickTarget(t, m, settings.AboutID)
		if m.about == nil || m.clientUpdate.request != nil {
			t.Fatalf("%d: click should open About without checking for updates", width)
		}
		m, _ = update(m, key("q"))
		if m.about != nil || m.focus != settings.AboutID || m.quitting {
			t.Fatalf("%d: click did not restore focus to About", width)
		}
	}
}

func TestAboutFromOverviewWithoutChecking(t *testing.T) {
	m := ready(&fakeBackend{})
	m.locale = i18n.New(i18n.English)
	m.width, m.height, m.focus = 120, 32, "nav.overview"
	m.layout()
	m, _ = update(m, key("A"))
	if m.about == nil || m.clientUpdate.request != nil || !strings.Contains(m.View().Content, "Check for updates") {
		t.Fatal("missing manual update")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.focus != "nav.overview" || m.page != "overview" {
		t.Fatal("changed page or focus")
	}
}
