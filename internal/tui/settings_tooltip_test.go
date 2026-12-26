package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func settingsTooltipModel() Model {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	m.locale = i18n.New(i18n.Chinese)
	m.page, m.settings.Tab, m.focus = "settings", settings.Network, "settings.tcpConcurrent"
	m.width, m.height = 160, 45
	m.layout()
	return m
}

func TestCoreSettingsTooltipsKeepYAMLKeysIntact(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		for _, tc := range []struct {
			tab      settings.Tab
			id, keys string
		}{
			{settings.Access, "settings.allowLAN", "allow-lan"},
			{settings.Access, "settings.accessRules", "lan-allowed-ips lan-disallowed-ips"},
			{settings.Access, "settings.externalControl", "external-controller external-controller-tls"},
			{settings.Network, "settings.ipv6", "ipv6"},
			{settings.Network, "settings.tcpKeepAlive", "disable-keep-alive keep-alive-idle keep-alive-interval"},
			{settings.Network, "settings.dnsOverride", "dns"},
		} {
			m := settingsTooltipModel()
			m.locale, m.settings.Tab, m.focus = i18n.New(lang), tc.tab, tc.id
			m.width, m.height = 40, 24
			m.theme, m.colorProfile, m.noColor = prefs.ThemeDark, colorprofile.TrueColor, false
			m.revealContentFocus()
			m.layout()
			m, _ = update(m, special(tea.KeyF1))
			box := m.tooltip.bounds
			if m.tooltip.open != layout.TooltipPrefix+tc.id || box.H < 2 {
				t.Fatalf("%s/%s: missing help", lang, tc.id)
			}
			rows := strings.Split(m.screen, "\n")
			cells := themeViewCells(m)
			first, _, _ := strings.Cut(tc.keys, " ")
			var keys []string
			for y := box.Y; y < box.Y+box.H; y++ {
				line := ansi.Strip(ansi.Cut(rows[y], box.X, box.X+box.W))
				if strings.HasPrefix(strings.TrimSpace(line), first) || len(keys) > 0 {
					keys = append(keys, strings.Fields(line)...)
					expectThemeColor(t, "configuration keys", cells.CellAt(box.X+1, y).Style.Fg, theme.Muted)
				}
			}
			if strings.Join(keys, " ") != tc.keys {
				t.Fatalf("%s/%s: expected intact keys %q, got %q", lang, tc.id, tc.keys, keys)
			}
		}
	}
}

func TestSettingsTooltipKeepsConfigKeySecondaryInsideItsColumn(t *testing.T) {
	for _, tc := range []struct {
		width             int
		mode, body, muted string
	}{
		{160, prefs.ThemeDark, theme.Foreground, theme.Muted},
		{120, prefs.ThemeLight, theme.MistBody, theme.MistMuted},
	} {
		m := settingsTooltipModel()
		m.width, m.theme, m.colorProfile, m.noColor = tc.width, tc.mode, colorprofile.TrueColor, false
		m.layout()
		m, _ = update(m, special(tea.KeyF1))
		box := m.tooltip.bounds
		g := dashboardGeometry(m.dashboardOptions())
		if box.H < 2 || box.X < g.X+g.Width/2 || box.X+box.W > g.X+g.Width {
			t.Fatalf("width %d: expected complete help within the right column, got %+v", tc.width, box)
		}
		last := box.Y + box.H - 1
		if !strings.Contains(ansi.Strip(strings.Split(m.screen, "\n")[last]), "tcp-concurrent") {
			t.Fatal("missing configuration key")
		}
		cells := themeViewCells(m)
		expectThemeColor(t, "explanation", cells.CellAt(box.X+1, box.Y).Style.Fg, tc.body)
		expectThemeColor(t, "configuration key", cells.CellAt(box.X+1, last).Style.Fg, tc.muted)
	}
}

func TestFooterShortcutAppearsInSettingTooltipOnly(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m := settingsTooltipModel()
		m.locale, m.settings.Tab, m.focus = i18n.New(language), settings.Access, "key-hints.toggle"
		m.layout()
		icon := findTarget(t, m, layout.TooltipPrefix+m.focus)
		row := ansi.Strip(strings.Split(m.screen, "\n")[icon.Y])
		if !strings.Contains(row, m.tr("dashboard.interface.keyHints")+" "+widget.TooltipIcon) || strings.Contains(row, "Ctrl+T") {
			t.Fatalf("unexpected footer setting label: %q", row)
		}
		m, _ = update(m, key("?"))
		if m.tooltip.open != icon.ID || !strings.Contains(icon.Tooltip.Text, "Ctrl+T") {
			t.Fatal("the settings tooltip should explain the shortcut")
		}
		body := dashboardGeometry(m.dashboardOptions())
		if box := m.tooltip.bounds; box.X != body.X || box.Y+box.H != icon.Y {
			t.Fatalf("tooltip %+v should sit above the icon within the left edge of the settings body at %d", box, body.X)
		}
	}
}

func TestTooltipKeyboardNavigationAndOverlays(t *testing.T) {
	m := settingsTooltipModel()
	owner := m.focus
	info := m.tr("tooltip.shortcut")
	footer := func() string { return ansi.Strip(strings.Split(m.screen, "\n")[m.height-1]) }
	if !strings.Contains(footer(), info) || !strings.Contains(footer(), m.tr("dashboard.footer.hideHints")) {
		t.Fatalf("missing tooltip or footer shortcut: %s", footer())
	}
	for _, hidden := range []bool{true, false} {
		var save tea.Cmd
		m, save = update(m, ctrlT())
		m = finishKeyHintsSave(t, m, save)
		if m.focus != owner || m.tooltip.open != "" || m.keyHints.hidden != hidden {
			t.Fatal("Ctrl+T on an annotated setting changed tooltip or focus, or failed to toggle the footer")
		}
	}
	for _, target := range m.focusTargets() {
		if target.Tooltip.Text != "" {
			t.Fatalf("icon %s became a keyboard stop", target.ID)
		}
	}
	icon := findTarget(t, m, layout.TooltipPrefix+owner)
	m, _ = click(m, icon)
	if m.focus != owner || m.busy {
		t.Fatal("clicking the icon activated a control")
	}
	for _, open := range []tea.KeyPressMsg{key("?"), key("？"), special(tea.KeyF1)} {
		m, _ = update(m, open)
		if m.tooltip.bounds.W == 0 || m.keyHints.hidden || !strings.Contains(footer(), m.tr("tooltip.dismiss")) {
			t.Fatal("keyboard should show the focused explanation")
		}
		repeated := open
		repeated.IsRepeat = true
		m, _ = update(m, repeated)
		if m.tooltip.open == "" {
			t.Fatalf("holding %s closed the explanation", open)
		}
		m, _ = update(m, open)
		if m.tooltip.open != "" || m.focus != owner || m.keyHints.pending {
			t.Fatalf("%s did not dismiss just the tooltip", open)
		}
	}
	m, _ = update(m, key("?"), special(tea.KeyEscape))
	if m.tooltip.open != "" || m.focus != owner {
		t.Fatal("Escape should dismiss just the explanation")
	}
	m, _ = update(m, special(tea.KeyF1), special(tea.KeyTab))
	if m.focus != "settings.tcpKeepAlive" || m.tooltip.open != "" || !strings.Contains(footer(), info) {
		t.Fatal("Tab did not advance directly to the next control")
	}
	m, _ = update(m, key("？"))
	if m.tooltip.open != layout.TooltipPrefix+m.focus || m.keyHints.pending || m.keyHints.hidden {
		t.Fatal("the question mark should show TCP Keep Alive help")
	}
	m, _ = update(m, shiftTab(), special(tea.KeyF1))
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
	if m.tooltip.bounds.W == 0 || m.focus != owner {
		t.Fatal("resizing lost a visible keyboard tooltip")
	}
	assertCanvas(t, m.screen, 40, 16)
	m, _ = update(m, key("1"))
	if m.page == "settings" || m.tooltip.open != "" {
		t.Fatal("leaving the page kept its tooltip")
	}
}

func TestSettingWithoutHelpIgnoresQuestionMark(t *testing.T) {
	m := settingsTooltipModel()
	m.settings.Tab, m.focus = settings.Access, "runtime-settings"
	m.layout()
	m, _ = update(m, key("？"))
	if m.tooltip.open != "" || m.keyHints.pending || m.keyHints.hidden || m.focus != "runtime-settings" {
		t.Fatal("a control without an explanation should ignore the question mark")
	}
}

func TestTooltipRevealsFocusedSettingAfterScrolling(t *testing.T) {
	m := settingsTooltipModel()
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
	for m.scroll > 0 {
		m, _ = update(m, tea.MouseWheelMsg{X: 30, Y: 6, Button: tea.MouseWheelUp})
	}
	if m.tooltip.offscreen.Tooltip.Owner != m.focus {
		t.Fatal("expected to have scrolled the focused control out of view")
	}
	m, _ = update(m, special(tea.KeyF1))
	if m.keyHints.generation != 0 || m.tooltip.bounds.W == 0 || m.tooltip.offscreen.ID != "" {
		t.Fatal("F1 did not reveal the off-screen focused explanation")
	}
}

func TestTooltipReadOnlyIconDoesNotActivateTheSetting(t *testing.T) {
	m := settingsTooltipModel()
	m.snapshotStale, m.focus = true, settings.Network.ID()
	m.layout()
	icon := findTarget(t, m, layout.TooltipPrefix+"settings.unifiedDelay")
	before := strings.Split(m.screen, "\n")[icon.Y]
	m, _ = update(m, tea.MouseMotionMsg{X: icon.X, Y: icon.Y})
	if m.tooltip.open != "" || strings.Split(m.screen, "\n")[icon.Y] != before {
		t.Fatal("hover changed the read-only row before the tooltip delay elapsed")
	}
	m, _ = update(m, m.tooltip.generation)
	if m.tooltip.open != icon.ID || hasAction(m.focusTargets(), icon.ID) || hasAction(m.targets, icon.Tooltip.Owner) {
		t.Fatal("a retained read-only setting should still offer hover information")
	}
}

func TestProxyAuthHelpKeepsTheRowClickable(t *testing.T) {
	m := settingsTooltipModel()
	m.settings.Tab, m.focus = settings.Access, "settings.proxyAuth"
	m.layout()
	icon := findTarget(t, m, layout.TooltipPrefix+m.focus)
	m, _ = click(m, icon)
	if m.network.Open || m.busy {
		t.Fatal("the help icon opened the account editor")
	}
	m, _ = update(m, special(tea.KeyF1))
	if m.tooltip.open != icon.ID || !strings.Contains(ansi.Strip(m.screen), "authentication") {
		t.Fatal("missing user verification YAML key")
	}
	m, _ = update(m, special(tea.KeyEscape))
	m, cmd := clickTarget(t, m, "settings.proxyAuth")
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.network.Open || m.network.Kind != "auth" {
		t.Fatal("clicking the row did not open the account editor")
	}
}

func TestSettingsHelpStaysWithTheActivePane(t *testing.T) {
	for _, tc := range []struct {
		tab      settings.Tab
		id, hint string
	}{
		{settings.Network, "settings.storeFakeIP", "settings.fakeIPHint"},
		{settings.Resources, "settings.findProcessMode", "settings.processHint"},
		{settings.Resources, "settings.etagSupport", "settings.etagHint"},
		{settings.Resources, "settings.geoAutoUpdate", "settings.geoAutoUpdate.tooltip"},
		{settings.Resources, "settings.geodataLoader", "settings.geodataLoader.tooltip"},
	} {
		m := settingsTooltipModel()
		m.settings.Tab, m.focus = tc.tab, tc.id
		m.layout()
		icon := findTarget(t, m, layout.TooltipPrefix+tc.id)
		m, _ = update(m, key("?"))
		if m.tooltip.open != icon.ID || m.focus != tc.id || icon.Tooltip.Text != m.tr(tc.hint) {
			t.Fatalf("missing contextual help for %s: %+v", tc.id, icon)
		}
		m, _ = update(m, special(tea.KeyEscape))
		m, _ = click(m, findTarget(t, m, settings.Access.ID()))
		if m.tooltip.open != "" || hasAction(m.targets, icon.ID) || hasAction(m.targets, tc.id) {
			t.Fatalf("inactive %s control or explanation is still visible", tc.id)
		}
	}
}
