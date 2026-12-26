package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func settingsNavigation(t *testing.T, width, height int, focus string) Model {
	t.Helper()
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.page, m.focus, m.width, m.height = "settings", focus, width, height
	m.revealContentFocus()
	m.layout()
	return m
}
func moveSettingsFocus(t *testing.T, m Model, msg tea.KeyPressMsg, want string) Model {
	t.Helper()
	next, _ := update(m, msg)
	if next.focus != want || next.page != "settings" || next.menu.IsOpen() || next.form != "" || next.network.Open || next.busy {
		t.Fatalf("%s from %q: focus=%q page=%q menu=%t form=%q ports=%t busy=%t, want %q", msg, m.focus, next.focus, next.page, next.menu.IsOpen(), next.form, next.network.Open, next.busy, want)
	}
	return next
}

func TestSettingsColumnNavigation(t *testing.T) {
	advanced := settings.AdvancedID
	t.Run("wide left column", func(t *testing.T) {
		m := settingsNavigation(t, 160, 45, "key-hints.toggle")
		m, _ = clickTarget(t, m, "editor.configure")
		m, _ = update(m, special(tea.KeyEscape))
		m = moveSettingsFocus(t, m, special(tea.KeyUp), "key-hints.toggle")
		m = moveSettingsFocus(t, m, key("j"), "editor.configure")
		if row := settingsPaintedTarget(t, m.screen, m.targets, m.focus); !strings.HasPrefix(row, "›") {
			t.Fatalf("keyboard navigation did not restore the editor row's focus arrow: %q", row)
		}
		ids := []string{"network", advanced, settings.AboutID, "network.terminalDetails", "network.systemDetails", "network.tunDetails", "network.bypassDetails"}
		for _, id := range ids {
			m = moveSettingsFocus(t, m, special(tea.KeyDown), id)
		}
		backward := []string{"tun.toggle"}
		for _, id := range slices.Backward(ids[:len(ids)-2]) {
			backward = append(backward, id)
		}
		for _, id := range backward {
			m = moveSettingsFocus(t, m, key("k"), id)
		}
		moveSettingsFocus(t, m, key("k"), "editor.configure")
	})
	t.Run("wide top boundaries and global Tab", func(t *testing.T) {
		m := settingsNavigation(t, 160, 45, "settings.language")
		m = moveSettingsFocus(t, m, key("k"), "settings.language")
		m = moveSettingsFocus(t, m, special(tea.KeyTab), "settings.startPage")
		m = moveSettingsFocus(t, m, shiftTab(), "settings.language")
		m.focus = advanced
		m = moveSettingsFocus(t, m, special(tea.KeyTab), settings.AboutID)
		tab := settings.Access.ID()
		m = moveSettingsFocus(t, m, special(tea.KeyTab), tab)
		m = moveSettingsFocus(t, m, special(tea.KeyUp), tab)
		moveSettingsFocus(t, m, shiftTab(), settings.AboutID)
	})
	t.Run("wide Tab follows card reading order", func(t *testing.T) {
		order := []string{"settings.externalControl", settings.ExternalControlToggleID, "network.terminalDetails", "network.systemDetails", "network.tunDetails", "tun.toggle", "network.bypassDetails",
			"install", settings.AutostartID, "start"}
		m := settingsNavigation(t, 160, 45, order[0])
		for _, id := range order[1:] {
			m = moveSettingsFocus(t, m, special(tea.KeyTab), id)
		}
		for _, id := range slices.Backward(order[:len(order)-1]) {
			m = moveSettingsFocus(t, m, shiftTab(), id)
		}
	})
	t.Run("wide right column keeps TCP details and DNS together", func(t *testing.T) {
		m := settingsNavigation(t, 160, 45, settings.Access.ID())
		m.settings.Tab, m.focus = settings.Network, "settings.tcpKeepAlive"
		m.snapshot.CoreSettings.DisableKeepAlive = "on"
		m.layout()
		m = moveSettingsFocus(t, m, key("j"), "settings.unifiedDelay")
		m = moveSettingsFocus(t, m, key("j"), "settings.dnsOverride")
		m = moveSettingsFocus(t, m, key("j"), "settings.storeFakeIP")
		m = moveSettingsFocus(t, m, key("k"), "settings.dnsOverride")
		m = moveSettingsFocus(t, m, key("k"), "settings.unifiedDelay")
		moveSettingsFocus(t, m, key("k"), "settings.tcpKeepAlive")
	})
	t.Run("wide right column stops at its boundary", func(t *testing.T) {
		m := settingsNavigation(t, 160, 45, "settings.externalControl")
		for _, id := range []string{"install", settings.AutostartID, "start", "start"} {
			m = moveSettingsFocus(t, m, special(tea.KeyDown), id)
		}
	})
	t.Run("narrow crosses cards and reveals focus", func(t *testing.T) {
		m := settingsNavigation(t, 40, 10, advanced)
		before := m.scroll
		m = moveSettingsFocus(t, m, special(tea.KeyDown), settings.AboutID)
		m = moveSettingsFocus(t, m, special(tea.KeyDown), settings.Access.ID())
		m = moveSettingsFocus(t, m, key("j"), "runtime-settings")
		findTarget(t, m, "runtime-settings")
		if m.scroll <= before {
			t.Fatalf("focus moved into the next card without scrolling in the short viewport: %d → %d", before, m.scroll)
		}
		m = moveSettingsFocus(t, m, key("k"), settings.Access.ID())
		m = moveSettingsFocus(t, m, special(tea.KeyUp), settings.AboutID)
		moveSettingsFocus(t, m, special(tea.KeyUp), advanced)
	})
	t.Run("open controls own their keys", func(t *testing.T) {
		m := settingsNavigation(t, 160, 45, "settings.language")
		m, _ = update(m, special(tea.KeyEnter), special(tea.KeyEnd))
		before := m.menu.SelectedIndex()
		m, _ = update(m, special(tea.KeyUp))
		if !m.menu.IsOpen() || m.menu.SelectedIndex() == before || m.focus != "settings.language" {
			t.Fatal("Up should move the dropdown cursor and keep focus on the trigger")
		}
		m, _ = update(m, special(tea.KeyEscape))
		m, _ = clickTarget(t, m, "editor.configure")
		for _, letter := range "hjkl" {
			m, _ = update(m, key(string(letter)))
		}
		if m.form != "editor-preference" || m.input.Value() != "hjkl" || m.focus != "editor.configure" {
			t.Fatal("navigation letters should enter text when editing a command")
		}
	})
}

func TestSettingsHorizontalNavigation(t *testing.T) {
	t.Run("same row and mouse to keyboard", func(t *testing.T) {
		m := settingsNavigation(t, 148, 22, "settings.language")
		m, _ = clickTarget(t, m, "settings.theme")
		m, _ = update(m, special(tea.KeyEscape))
		if findTarget(t, m, "settings.theme").Y != findTarget(t, m, "runtime-settings").Y {
			t.Fatal("fixture needs two controls on the same screen row")
		}
		m = moveSettingsFocus(t, m, special(tea.KeyRight), "runtime-settings")
		if row := settingsPaintedTarget(t, m.screen, m.targets, m.focus); !strings.HasPrefix(row, "›") {
			t.Fatalf("crossing from a mouse-focused control did not show keyboard focus: %q", row)
		}
		m = moveSettingsFocus(t, m, key("l"), "runtime-settings")
		m = moveSettingsFocus(t, m, key("h"), "settings.theme")
		moveSettingsFocus(t, m, special(tea.KeyLeft), "nav.settings")
	})

	t.Run("nearest row and upper tie", func(t *testing.T) {
		m := settingsNavigation(t, 148, 22, "settings.theme")
		moveSettingsFocus(t, m, key("l"), "runtime-settings")

		// Start page sits halfway between the tab strip and the first action.
		m = settingsNavigation(t, 148, 22, "settings.startPage")
		tab := findTarget(t, m, settings.Access.ID())
		above := tab.Y + tab.H - 1
		below := findTarget(t, m, "runtime-settings").Y
		y := findTarget(t, m, m.focus).Y
		if y <= above || y-above != below-y {
			t.Fatalf("expected equidistant controls above and below %d, got %d and %d", y, above, below)
		}
		moveSettingsFocus(t, m, key("l"), settings.Access.ID())
	})

	t.Run("installation is visible and reachable in the right column", func(t *testing.T) {
		m := settingsNavigation(t, 96, 24, "settings.language")
		m.snapshot.Installed = false
		m.layout()
		install := findTarget(t, m, "install")
		if install.X <= findTarget(t, m, m.focus).X || m.scroll != 0 ||
			m.contextHelp() != m.tr("settings.columnsActionHelp", m.tr("settings.chooseLanguage")) {
			t.Fatalf("missing first-screen install or column hint: %v, scroll %d, %s", install, m.scroll, m.contextHelp())
		}
		m = moveSettingsFocus(t, m, special(tea.KeyRight), "install")
		m = moveSettingsFocus(t, m, special(tea.KeyDown), "install")
		m = moveSettingsFocus(t, m, shiftTab(), settings.AboutID)
		m = moveSettingsFocus(t, m, special(tea.KeyTab), "install")
		if m.scroll != 0 {
			t.Fatalf("reaching installation scrolled the viewport to %d", m.scroll)
		}
	})

	t.Run("single column keeps back navigation", func(t *testing.T) {
		m := settingsNavigation(t, 40, 24, "editor.configure")
		m = moveSettingsFocus(t, m, special(tea.KeyRight), "editor.configure")
		moveSettingsFocus(t, m, key("h"), "menu")
	})

	t.Run("focused LAN entry while busy", func(t *testing.T) {
		m := settingsNavigation(t, 160, 45, "settings.allowLAN")
		m.busy = true
		m.layout()
		if hasAction(m.targets, m.focus) {
			t.Fatal("a pending save should disable the focused LAN entry")
		}
		m, _ = update(m, key("h"))
		assertFocus(t, m, "key-hints.toggle")
	})

	t.Run("crossing into tab strip keeps tab navigation", func(t *testing.T) {
		m := settingsNavigation(t, 160, 45, "settings.language")
		m = moveSettingsFocus(t, m, key("l"), settings.Access.ID())
		m = moveSettingsFocus(t, m, key("l"), settings.Network.ID())
		if m.settings.Tab != settings.Network {
			t.Fatal("second l did not switch the active settings pane")
		}
		m = moveSettingsFocus(t, m, special(tea.KeyTab), "settings.ipv6")
		moveSettingsFocus(t, m, shiftTab(), settings.Network.ID())
	})

	t.Run("theme dropdown owns keys until dismissed", func(t *testing.T) {
		m := settingsNavigation(t, 148, 22, "settings.theme")
		m, _ = update(m, special(tea.KeyEnter))
		if !m.menu.IsOpen() {
			t.Fatal("Enter did not open the theme dropdown")
		}
		m, _ = update(m, special(tea.KeyHome))
		saved, initial := m.theme, m.menu.SelectedIndex()
		m, _ = update(m, key("j"))
		selected := m.menu.SelectedIndex()
		if selected == initial {
			t.Fatal("j did not move the menu cursor")
		}
		for _, msg := range []tea.KeyPressMsg{special(tea.KeyRight), key("h"), special(tea.KeyLeft), key("l")} {
			m, _ = update(m, msg)
			if !m.menu.IsOpen() || m.menu.SelectedIndex() != selected || m.focus != "settings.theme" || m.theme != saved || m.busy {
				t.Fatalf("%s moved focus or changed the theme while the dropdown was open", msg)
			}
		}
		m, _ = update(m, special(tea.KeyEscape))
		m = moveSettingsFocus(t, m, key("l"), "runtime-settings")
		m = moveSettingsFocus(t, m, key("h"), "settings.theme")
		moveSettingsFocus(t, m, key("h"), "nav.settings")
	})
}
