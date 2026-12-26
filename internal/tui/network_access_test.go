package tui

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func openNetworkAccessForm(t *testing.T, id string, current app.RuntimeSettings, addresses ...app.BindAddressOption) Model {
	t.Helper()
	b := &fakeBackend{snapshot: settingsTestSnapshot(), bindAddresses: addresses}
	b.snapshot.RuntimeSettings = current
	b.getSettings = func(context.Context) (app.RuntimeSettings, error) { return current, nil }
	m := focusedPortsEntry(b, 160, 45)
	m.locale = i18n.New(i18n.Chinese)
	m.layout()
	m, cmd := clickTarget(t, m, id)
	m, _ = update(m, actionCmd(t, cmd)())
	return m
}

func TestAccessRulesSaveChangedNetworksAfterResize(t *testing.T) {
	s := app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}
	s.LANAllowedIPs, s.SkipAuthPrefixes = mihomo.DefaultLANAllowedIPs, "::1/128"
	m := openNetworkAccessForm(t, "settings.accessRules", s)
	if m.network.Step != "edit" || m.network.Focus != network.AllowedNetworksID || slices.Contains(m.network.Controls, "ports.save") {
		t.Fatalf("unexpected initial rule form: %s %s %v", m.network.Step, m.network.Focus, m.network.Controls)
	}
	m, _ = update(m, special(tea.KeyTab))
	if m.network.Focus != network.DeniedNetworksID {
		t.Fatal("Tab did not move to the deny list")
	}
	m, _ = update(m, paste("192.168.1.7\ninvalid"))
	if slices.Contains(m.network.Controls, "ports.save") || !strings.Contains(ansi.Strip(m.screen), m.tr("diagnostic.settings.invalidPrefix", 2)) {
		t.Fatal("invalid pasted list did not report its line and disable review")
	}
	m, _ = clickTarget(t, m, "ports.rulesReset")
	if m.network.Textarea(network.DeniedNetworksID).Value() != "" || m.network.Textarea(network.AllowedNetworksID).Value() != mihomo.DefaultLANAllowedIPs {
		t.Fatal("restore defaults did not reset both drafts")
	}
	m, _ = update(m, special(tea.KeyTab), paste("192.168.1.7"), special(tea.KeyEnter), paste("fd00::1"))
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
	assertCanvas(t, m.screen, 40, 16)
	findTarget(t, m, network.DeniedNetworksID)
	m, cmd := clickTarget(t, m, "ports.save")
	m = finishDirectSave(t, m, cmd)
	want := s
	want.LANDisallowedIPs = "192.168.1.7/32\nfd00::1/128"
	if m.network.Result.Settings != want {
		t.Fatal("saving the normalized deny list modified another setting")
	}
}

func TestAccessRulesFooterActionsFollowReadingOrder(t *testing.T) {
	var current app.RuntimeSettings
	current.LANAllowedIPs = mihomo.DefaultLANAllowedIPs
	m := openNetworkAccessForm(t, "settings.accessRules", current)
	m.network.Textarea(network.DeniedNetworksID).SetValue("192.168.1.7")
	for _, width := range []int{160, 40} {
		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 16})
		previous := findTarget(t, m, "ports.cancel")
		m.network.Focus = "ports.cancel"
		for _, id := range []string{"ports.rulesReset", "ports.save"} {
			button := findTarget(t, m, id)
			if button.Y < previous.Y || button.Y == previous.Y && button.X < previous.X+previous.W {
				t.Fatalf("at width %d, %s does not follow %s", width, id, previous.ID)
			}
			m, _ = update(m, special(tea.KeyTab))
			if m.network.Focus != id {
				t.Fatalf("at width %d, Tab focused %s, want %s", width, m.network.Focus, id)
			}
			previous = button
		}
		m, _ = update(m, shiftTab())
		if m.network.Focus != "ports.rulesReset" {
			t.Fatal("Shift+Tab from Review did not select Restore defaults")
		}
	}
}

func TestAccessRulesSummary(t *testing.T) {
	for _, tc := range []struct{ config, zh, en string }{
		{"{}", "默认 ❯", "Default ❯"},
		{"lan-allowed-ips: ['::/0', '0.0.0.0/0', '::/0']", "默认 ❯", "Default ❯"},
		{"skip-auth-prefixes: ['192.0.2.1']", "默认 ❯", "Default ❯"},
		{"lan-allowed-ips: []", "拒绝全部来源 ❯", "All sources denied ❯"},
		{"lan-allowed-ips: ['192.0.2.1']\nlan-disallowed-ips: ['192.0.2.0/24']", "拒绝全部来源 ❯", "All sources denied ❯"},
		{"lan-allowed-ips: ['0.0.0.0/0']", "允许 1 段 · 禁止 0 段 ❯", "1 allowed · 0 denied ❯"},
		{"lan-disallowed-ips: ['192.0.2.1', '192.0.2.1/32']", "允许 2 段 · 禁止 1 段 ❯", "2 allowed · 1 denied ❯"},
	} {
		_, rules, err := mihomo.ConfigProxyAccess([]byte(tc.config))
		testutil.NoError(t, err)
		for lang, value := range map[string]string{i18n.Chinese: tc.zh, i18n.English: tc.en} {
			o := dashboardOptions{Locale: i18n.New(lang), Snapshot: settingsTestSnapshot()}
			o.Snapshot.RuntimeSettings.AccessRules = rules
			want := o.Locale.T("settings.accessRules") + " ⓘ " + value
			for _, width := range []int{40, 160} {
				body, hits := bodyText(o.settingsView().Layout(width).Block)
				row := settingsPaintedTarget(t, body, hits, "settings.accessRules")
				if got := strings.Join(strings.Fields(row), " "); got != want {
					t.Errorf("%s/%d columns, %s: got %q, want %q", lang, width, tc.config, got, want)
				}
			}
		}
	}
}

func TestAccessRulesDistinguishDenyAllFromDefaultAndPreserveLongLists(t *testing.T) {
	s := app.RuntimeSettings{MixedPort: 7897}
	s.LANAllowedIPs = mihomo.DefaultLANAllowedIPs
	s.LANDisallowedIPs = "192.168.1.7/32"
	m := openNetworkAccessForm(t, "settings.accessRules", s)
	m.network.Textarea(network.AllowedNetworksID).SetValue("::/0\n0.0.0.0/0\n::/0")
	m.layout()
	if slices.Contains(m.network.Controls, "ports.save") {
		t.Fatal("merely reordering or repeating equivalent rules should preserve the inherited list")
	}
	m.network.Textarea(network.AllowedNetworksID).Reset()
	m.layout()
	if !strings.Contains(ansi.Strip(m.screen), m.tr("access.emptyAllowWarning")) {
		t.Fatal("removing all allowed networks must warn about local clients")
	}
	long := strings.Repeat("192.168.10.0/24\n", 40) + "fd00::/8"
	if got := widget.NewTextarea(long, "", 3).Value(); got != long {
		t.Fatal("multi-line editor silently truncated its saved value")
	}
	before := m.network.Textarea(network.AllowedNetworksID).Value()
	m, _ = update(m, tea.PasteMsg{Content: strings.Repeat("192.0.2.0/24\n", 10000)})
	if m.network.Textarea(network.AllowedNetworksID).Value() != before || m.network.Problem != m.tr("access.listTooLong") {
		t.Fatal("oversized paste must leave the whole draft intact")
	}
}

func TestLANEditorSavesSwitchAndAddressTogether(t *testing.T) {
	s := app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}
	s.BindAddress = "10.0.0.8"
	m := openNetworkAccessForm(t, "settings.allowLAN", s, app.BindAddressOption{Address: "[fd00::20]", Interface: "eth0"})
	if m.network.Focus != network.AllowLANID || !slices.Equal(m.network.Controls, []string{network.AllowLANID, "ports.cancel"}) {
		t.Fatalf("unexpected controls with LAN disabled: %v", m.network.Controls)
	}
	if body := ansi.Strip(m.network.Viewport.View()); !strings.Contains(body, s.BindAddress) || !strings.Contains(strings.Join(strings.Fields(body), ""), strings.Join(strings.Fields(m.tr("access.bindReadOnly")), "")) {
		t.Fatalf("read-only address or its explanation is missing: %s", body)
	}
	m, _ = update(m, special(tea.KeyTab))
	if m.network.Focus != "ports.cancel" {
		t.Fatal("Tab should skip the read-only bind address")
	}
	m, _ = update(m, shiftTab(), special(tea.KeySpace))
	if got := m.network.Field(network.BindAddressID).Value(); got != s.BindAddress {
		t.Fatalf("enabled draft lost saved bind address: %q", got)
	}
	m, _ = update(m, tea.KeyPressMsg{Code: tea.KeySpace, IsRepeat: true})
	m, _ = clickTarget(t, m, network.BindAddressID)
	m.network.Field(network.BindAddressID).SetValue("bad host")
	m.layout()
	if slices.Contains(m.network.Controls, "ports.save") || m.network.Field(network.BindAddressID).Err == nil {
		t.Fatal("invalid host must disable review")
	}
	m, _ = clickTarget(t, m, network.BindOptionPrefix+"[fd00::20]")
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
	assertCanvas(t, m.screen, 40, 16)
	m, cmd := clickTarget(t, m, "ports.save")
	m = finishDirectSave(t, m, cmd)
	want := s
	want.AllowLAN, want.BindAddress = true, "[fd00::20]"
	if m.network.Result.Settings != want {
		t.Fatal("saving LAN and its address separately changed other settings")
	}
}

func TestLANEditorDisabledDraftPreservesSavedAddress(t *testing.T) {
	s := app.RuntimeSettings{MixedPort: 7897}
	s.AllowLAN, s.BindAddress = true, "192.0.2.7"
	m := openNetworkAccessForm(t, "settings.allowLAN", s)
	m, _ = clickTarget(t, m, network.BindAddressID)
	m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m, _ = update(m, paste("invalid"))
	m, _ = clickTarget(t, m, network.AllowLANID)
	if hasAction(m.targets, network.BindAddressID) || hasAction(m.targets, network.BindAllID) || hasAction(m.targets, network.BindAddressID+".clear") {
		t.Fatal("disabled bind address still had an editing action")
	}
	want := s
	want.AllowLAN = false
	got, issues := m.network.AccessRules()
	if got != want || len(issues) != 0 {
		t.Fatal("disabling LAN should preserve the saved address even with an unfinished edit")
	}
	m, _ = update(m, special(tea.KeySpace))
	if m.network.Field(network.BindAddressID).Value() != "invalid" {
		t.Fatal("re-enabling before applying lost the address draft")
	}
	m, _ = update(m, special(tea.KeySpace))
	m, cmd := clickTarget(t, m, "ports.save")
	m = finishDirectSave(t, m, cmd)
	if m.network.Result.Settings != want {
		t.Fatal("an invalid inactive draft prevented disabling LAN or changed the saved address")
	}
}

func TestBindAddressPickerUsesDraftAndKeepsManualEntry(t *testing.T) {
	s := app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}
	s.AllowLAN, s.BindAddress = true, "*"
	m := openNetworkAccessForm(t, "settings.allowLAN", s, app.BindAddressOption{Address: "192.0.2.9", Interface: "eth0"})
	m, _ = clickTarget(t, m, network.BindAddressID)
	m, _ = update(m, special(tea.KeyDown), special(tea.KeyEnter))
	if m.network.Field(network.BindAddressID).Value() != "192.0.2.9" || m.network.Step != "edit" || m.network.Access.BindMenu.Open {
		t.Fatal("selecting a candidate must only fill the draft")
	}
	m, _ = clickTarget(t, m, network.BindMenuID)
	m, _ = update(m, special(tea.KeyEscape))
	if !m.network.Open || m.network.Access.BindMenu.Open {
		t.Fatal("Escape must dismiss the open list before the dialog")
	}
	m = openNetworkAccessForm(t, "settings.allowLAN", s)
	m, _ = update(m, special(tea.KeyTab))
	if slices.Contains(m.network.Controls, network.BindMenuID) {
		t.Fatal("unknown host must not offer interface candidates")
	}
	m, _ = update(m, paste("fd00::7"))
	want, issues := m.network.AccessRules()
	if len(issues) != 0 || want.BindAddress != "[fd00::7]" {
		t.Fatalf("manual IPv6 address rejected: %#v %v", want, issues)
	}
	m, _ = clickTarget(t, m, network.BindAllID)
	if m.network.Field(network.BindAddressID).Value() != "*" || slices.Contains(m.network.Controls, "ports.save") {
		t.Fatal("restoring all interfaces should restore the original draft")
	}
}

func TestBindPickerWrapsCompleteIPv6Neighbors(t *testing.T) {
	const first = "[2001:db8:1234:5678:abcd:1234:5678:1979]"
	const second = "[2001:db8:1234:5678:abcd:1234:5678:1980]"
	m := openNetworkAccessForm(t, "settings.allowLAN", app.RuntimeSettings{MixedPort: 7897, ListenerOptions: mihomo.ListenerOptions{AllowLAN: true}},
		app.BindAddressOption{Address: first, Interface: "eth0"}, app.BindAddressOption{Address: second, Interface: "eth0"})
	m, _ = clickTarget(t, m, network.BindAddressID)
	for _, address := range []string{first, second} {
		row := settingsPaintedTarget(t, m.screen, m.targets, network.BindOptionPrefix+address)
		if !strings.Contains(row, address) || !strings.Contains(row, "eth0") {
			t.Fatalf("wide option must show the address and interface together: %q", row)
		}
	}
	for _, tc := range []struct {
		address string
		height  int
	}{{first, 24}, {second, 12}} {
		address := tc.address
		m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: tc.height})
		m, _ = update(m, special(tea.KeyDown))
		assertCanvas(t, m.screen, 40, tc.height)
		lines := strings.Split(m.screen, "\n")
		var painted strings.Builder
		for _, hit := range m.targets {
			if hit.ID == network.BindOptionPrefix+address {
				for y := hit.Y; y < hit.Y+hit.H; y++ {
					part := ansi.Strip(ansi.Cut(lines[y], hit.X, hit.X+hit.W))
					painted.WriteString(strings.Trim(part, " │›✓"))
				}
			}
		}
		label := painted.String()
		if !strings.Contains(label, address) || !strings.Contains(label, "eth0") || strings.Contains(label, "…") {
			t.Fatalf("narrow option must wrap the full address %q and interface, got %q", address, label)
		}
	}
	if got := m.network.Field(network.BindAddressID).Value(); got != "*" {
		t.Fatalf("resizing or browsing options changed the draft to %q", got)
	}
	hit := findTarget(t, m, network.BindOptionPrefix+second)
	m, _ = update(m, tea.MouseClickMsg{X: hit.X + hit.W/2, Y: hit.Y + 1, Button: tea.MouseLeft})
	if got := m.network.Field(network.BindAddressID).Value(); got != second || m.network.Access.BindMenu.Open {
		t.Fatalf("clicking the continuation line of the second option filled %q", got)
	}
}

func TestBindPickerWheelUsesVisibleListBounds(t *testing.T) {
	const ipv6 = "[2001:db8:1234:5678:abcd:1234:5678:1979]"
	m := openNetworkAccessForm(t, "settings.allowLAN", app.RuntimeSettings{MixedPort: 7897, ListenerOptions: mihomo.ListenerOptions{AllowLAN: true}},
		app.BindAddressOption{Address: ipv6, Interface: "eth0"}, app.BindAddressOption{Address: "192.0.2.9", Interface: "eth0"})
	m, _ = clickTarget(t, m, network.BindAddressID)
	wheel := func(x, y int, button tea.MouseButton) {
		t.Helper()
		m, _ = update(m, tea.MouseWheelMsg{X: x, Y: y, Button: button})
	}
	wheel(0, 0, tea.MouseWheelDown)
	m, _ = update(m, special(tea.KeyEnter))
	if got := m.network.Field(network.BindAddressID).Value(); got != "*" {
		t.Fatalf("scrolling outside the dialog changed the choice confirmed by Enter to %q", got)
	}

	m, _ = clickTarget(t, m, network.BindMenuID)
	first := findTarget(t, m, network.BindOptionPrefix+"*")
	wheel(first.X, first.Y-1, tea.MouseWheelDown) // The list's upper border.
	if m.network.Access.BindMenu.Selected != 1 {
		t.Fatal("wheel over the upper border did not select the IPv6 option")
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 12})
	hit := findTarget(t, m, network.BindOptionPrefix+ipv6)
	if hit.H < 2 {
		t.Fatalf("expected a wrapped option, got %+v", hit)
	}
	wheel(hit.X+hit.W-1, hit.Y+1, tea.MouseWheelDown)
	if m.network.Access.BindMenu.Selected != 2 {
		t.Fatal("wheel over the IPv6 continuation row did not move to the next address")
	}
	oldList := m.network.Access.BindMenu.Bounds
	offset := m.network.Viewport.YOffset()
	wheel(0, 0, tea.MouseWheelDown)
	if m.network.Viewport.YOffset() <= offset || m.network.Access.BindMenu.Selected != 2 {
		t.Fatalf("wheel outside the list should scroll the dialog without moving the option: offset %d -> %d, selected %d", offset, m.network.Viewport.YOffset(), m.network.Access.BindMenu.Selected)
	}
	wheel(oldList.X, oldList.Y+oldList.H-1, tea.MouseWheelUp)
	if m.network.Access.BindMenu.Selected != 2 {
		t.Fatal("the old, scrolled-away list position still moved the selection")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if got := m.network.Field(network.BindAddressID).Value(); got != "192.0.2.9" || m.network.Step != "edit" {
		t.Fatalf("Enter did not fill just the browsed address: got %q, step %q", got, m.network.Step)
	}
}

func TestBindPickerKeepsAddressUntilExplicitSelection(t *testing.T) {
	s := app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}
	s.AllowLAN, s.BindAddress = true, "*"
	m := openNetworkAccessForm(t, "settings.allowLAN", s, app.BindAddressOption{Address: "192.0.2.9", Interface: "eth0"})
	open := func() {
		t.Helper()
		m, _ = clickTarget(t, m, network.BindMenuID)
		if !m.network.Access.BindMenu.Open || m.inputCursor() != nil {
			t.Fatal("the candidate list did not take focus from the editor")
		}
	}
	for _, outside := range []string{"ports.cancel", network.AllowLANID, network.BindAddressID + ".clear", ""} {
		open()
		last := findTarget(t, m, network.BindOptionPrefix+"192.0.2.9")
		m, _ = update(m, tea.MouseMotionMsg{X: last.X, Y: last.Y})
		if m.network.Access.BindMenu.Selected != 0 {
			t.Fatal("hover moved the Enter target")
		}
		m, _ = update(m, special(tea.KeyEnd), special(tea.KeyDown))
		if m.network.Access.BindMenu.Selected != 1 {
			t.Fatal("Down wrapped to the first option")
		}
		if outside == "" {
			m, _ = update(m, tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft})
		} else {
			m, _ = clickTarget(t, m, outside)
		}
		if m.network.Access.BindMenu.Open || !m.network.Open || !m.network.Access.AllowLAN ||
			m.network.Focus != network.BindAddressID || m.network.Field(network.BindAddressID).Value() != "*" || m.inputCursor() == nil {
			t.Fatalf("outside click on %q leaked through the list or lost the editor", outside)
		}
	}
	open()
	m, _ = update(m, special(tea.KeyHome), special(tea.KeyUp), special(tea.KeyEnter))
	if m.network.Field(network.BindAddressID).Value() != "*" {
		t.Fatal("Up wrapped to the last option")
	}
	open()
	m, _ = update(m, paste("192.0.2.17"))
	if m.network.Access.BindMenu.Open || m.network.Field(network.BindAddressID).Value() != "192.0.2.17" {
		t.Fatal("pasting a manual address did not resume editing")
	}
	for _, key := range []rune{tea.KeyUp, tea.KeyDown} {
		open()
		if m.network.Access.BindMenu.Selected != -1 {
			t.Fatal("manual address should not preselect an unrelated candidate")
		}
		m, _ = update(m, special(key))
		if (key == tea.KeyUp) != (m.network.Access.BindMenu.Selected == 1) {
			t.Fatalf("wrong initial selection from manual address, key=%v", key)
		}
		m, _ = update(m, special(tea.KeyEscape))
	}
}

func TestBindPickerScrollbarAndTabOrder(t *testing.T) {
	s := app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}
	s.AllowLAN, s.BindAddress = true, "*"
	var options []app.BindAddressOption
	for _, suffix := range strings.Fields("1 2 3 4 5 6 7 8 9") {
		options = append(options, app.BindAddressOption{Address: "192.0.2." + suffix, Interface: "eth0"})
	}
	for _, tab := range []tea.KeyPressMsg{special(tea.KeyTab), {Code: tea.KeyTab, Mod: tea.ModShift}} {
		m := openNetworkAccessForm(t, "settings.allowLAN", s, options...)
		m, _ = clickTarget(t, m, network.BindAddressID)
		m, _ = update(m, special(tea.KeyEnd))
		last := findTarget(t, m, network.BindOptionPrefix+"192.0.2.9")
		line := strings.Split(m.screen, "\n")[last.Y]
		x := last.X + last.W
		if ansi.Strip(ansi.Cut(line, x, x+1)) != "┃" {
			t.Fatal("overflowing list has no thumb on its final row")
		}
		m, _ = update(m, tea.MouseClickMsg{X: x, Y: last.Y, Button: tea.MouseLeft})
		m, _ = update(m, tea.MouseWheelMsg{X: x, Y: last.Y, Button: tea.MouseWheelDown})
		if !m.network.Access.BindMenu.Open || m.network.Access.BindMenu.Selected != len(options) {
			t.Fatal("clicking the rail committed an option or the wheel wrapped")
		}
		controls := m.network.Controls
		index := slices.Index(controls, network.BindAddressID)
		step := 1
		if tab.Mod == tea.ModShift {
			step = -1
		}
		want := controls[(index+step+len(controls))%len(controls)]
		m, _ = update(m, tab)
		if m.network.Access.BindMenu.Open || m.network.Focus != want || m.network.Field(network.BindAddressID).Value() != "*" {
			t.Fatalf("%s should leave the draft alone and focus %q, got %q", tab, want, m.network.Focus)
		}
	}
}

func TestAccessDialogReturnRevealsTheWholeWrappedSummary(t *testing.T) {
	const id = "settings.accessRules"
	s := app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}
	s.LANAllowedIPs = mihomo.DefaultLANAllowedIPs
	m := openNetworkAccessForm(t, id, s)
	m.locale = i18n.New(i18n.English)
	m.width, m.height = 40, 24
	m.snapshot.RuntimeSettings.LANDisallowedIPs = "192.0.2.90/32"
	// The short, pre-edit summary occupied the last row of the viewport.
	hit := findTarget(t, Model{targets: m.contentTargets()}, id)
	if hit.H != 2 {
		t.Fatal("test requires the new summary to wrap")
	}
	m.scroll = hit.Y + 1 - dashboardGeometry(m.navigationOptions()).Height
	m.layout()
	m, _ = update(m, special(tea.KeyEscape))
	if m.focus != id || !strings.Contains(ansi.Strip(m.screen), "2 allowed · 1 denied ❯") {
		t.Fatal("the footer hid the second line of the returned setting")
	}
}
