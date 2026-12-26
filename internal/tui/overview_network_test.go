package tui

import (
	"context"
	"errors"
	"image"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestOverviewNetworkHoverOnlyChangesSwitchTrack(t *testing.T) {
	// Freeze the uptime tooltip so only pointer motion can change the frame.
	synctest.Test(t, checkOverviewNetworkHover)
}

func checkOverviewNetworkHover(t *testing.T) {
	t.Helper()
	m := ready(newOverviewPTYBackend("desktop").fakeBackend)
	directionCleanup(t, &m)
	m.focus, m.width, m.height = "network.configure", 124, 34
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.layout()
	header := findTarget(t, m, m.focus)
	before, _, ok := strings.Cut(ansi.Strip(strings.Split(m.screen, "\n")[header.Y]), m.tr("dashboard.overview.network"))
	if !ok {
		t.Fatal("missing network title")
	}
	left := ansi.StringWidth(before)
	targets := slices.Clone(m.targets)
	idle := themeViewCells(m)
	for _, id := range []string{"terminal.toggle", "system.toggle", "tun.toggle"} {
		hit := findTarget(t, m, id)
		check := func(x int, hover string) {
			t.Helper()
			m, _ = update(m, tea.MouseMotionMsg{X: x, Y: hit.Y})
			if m.hover != hover || m.focus != header.ID || !slices.Equal(m.targets, targets) {
				t.Fatalf("%s at x=%d: hover=%q, want %q, focus=%q", id, x, m.hover, hover, m.focus)
			}
			cells := themeViewCells(m)
			for _, col := range []int{left - 2, left, hit.X - 1, hit.X + hit.W} {
				cell := cells.CellAt(col, hit.Y)
				if !cell.Equal(idle.CellAt(col, hit.Y)) {
					t.Fatalf("%s at x=%d: hover changed row cell (%d, %d)", id, x, col, hit.Y)
				}
				expectThemeColor(t, id+" row", cell.Style.Bg, theme.Panel)
			}
			rail := hit.X + hit.W - 3
			if changed := !cells.CellAt(rail, hit.Y).Equal(idle.CellAt(rail, hit.Y)); changed != (hover == id) {
				t.Fatalf("%s at x=%d: rail changed=%t, hover=%q", id, x, changed, hover)
			}
		}
		// The four visible cells include both ends of the track and the thumb.
		for x := hit.X + hit.W - 4; x < hit.X+hit.W; x++ {
			check(x, id)
		}
		for _, x := range []int{hit.X + 1, hit.X, hit.X - 1, left, (left + hit.X) / 2, hit.X + hit.W} {
			check(x, "")
		}
	}
}

func TestOverviewTUNClickKeepsKeyboardFocusHiddenAfterConfirmation(t *testing.T) {
	b := hostTUNBackend()
	b.tun = func(_ context.Context, enabled bool) error {
		b.snapshot.TUN = enabled
		return nil
	}
	m := ready(b)
	directionCleanup(t, &m)
	m.focus, m.width, m.height = "network.configure", 120, 32
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.layout()
	hit := findTarget(t, m, "tun.toggle")
	m, _ = update(m, tea.MouseClickMsg{X: hit.X + hit.W - 3, Y: hit.Y, Button: tea.MouseLeft})
	m, cmd := clickTarget(t, m, "tun.confirm")
	m, _ = update(m, actionCmd(t, cmd)())
	m = finishSwitchMotion(t, m)
	if !m.snapshot.TUN || m.focus != hit.ID {
		t.Fatalf("after confirmation: TUN=%t, focus=%q", m.snapshot.TUN, m.focus)
	}
	hit = findTarget(t, m, hit.ID)
	for _, x := range []int{hit.X + hit.W - 3, hit.X - 1} {
		m, _ = update(m, tea.MouseMotionMsg{X: x, Y: hit.Y})
		cells := themeViewCells(m)
		expectThemeColor(t, "clicked TUN row", cells.CellAt(hit.X-1, hit.Y).Style.Bg, theme.Panel)
		if cells.CellAt(hit.X, hit.Y).Content == widget.IconFocus {
			t.Fatal("mouse activation left a keyboard marker on the switch")
		}
	}
	m, _ = update(m, shiftTab(), special(tea.KeyTab))
	cells := themeViewCells(m)
	if m.focus != hit.ID || cells.CellAt(hit.X, hit.Y).Content != widget.IconFocus {
		t.Fatal("keyboard traversal did not restore the TUN switch marker")
	}
	expectThemeColor(t, "keyboard-focused TUN row", cells.CellAt(hit.X-1, hit.Y).Style.Bg, theme.SettingsRowHighlight)
}

func TestOverviewNetworkRowHoverIsVisualOnly(t *testing.T) {
	b := hostTUNBackend()
	b.snapshot.Service = service.Status{State: "active", Active: true}
	b.snapshot.TerminalProxy.State = "off"
	b.snapshot.Capabilities.SystemProxy.Supported = true
	b.snapshot.SystemProxy = app.SystemProxyStatus{Desktop: "GNOME", State: "off", CanEnable: true}
	m := ready(b)
	directionCleanup(t, &m)
	m.focus, m.width, m.height = "terminal.toggle", 120, 32
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.layout()
	first, second := findTarget(t, m, m.focus), findTarget(t, m, "system.toggle")
	if second.Y != first.Y+2 {
		t.Fatal("expected adjacent switches with one spacer")
	}
	label, _, ok := strings.Cut(ansi.Strip(strings.Split(m.screen, "\n")[second.Y]), m.tr("dashboard.field.systemProxy"))
	if !ok {
		t.Fatal("missing system proxy label")
	}
	x := ansi.StringWidth(label)
	track := tea.MouseMotionMsg{X: second.X + second.W/2, Y: second.Y}
	m, _ = update(m, track)
	cells := themeViewCells(m)
	expectThemeColor(t, "focused switch row", cells.CellAt(x, first.Y).Style.Bg, theme.SettingsRowHighlight)
	edge := cells.CellAt(x, second.Y-1)
	if edge.Content != "▀" {
		t.Fatal("switch hover changed the focused row's half-line")
	}
	expectThemeColor(t, "upper half", edge.Style.Fg, theme.SettingsRowHighlight)
	expectThemeColor(t, "lower half", edge.Style.Bg, theme.Panel)
	expectThemeColor(t, "hovered switch row", cells.CellAt(x, second.Y).Style.Bg, theme.Panel)
	m, _ = update(m, tea.MouseMotionMsg{X: x, Y: second.Y})
	cells = themeViewCells(m)
	expectThemeColor(t, "label", cells.CellAt(x, second.Y).Style.Bg, theme.Panel)
	edge = cells.CellAt(x, second.Y-1)
	if edge.Content != "▀" || m.focus != first.ID {
		t.Fatal("leaving the switch changed the focused row's edge")
	}
	expectThemeColor(t, "focused edge", edge.Style.Fg, theme.SettingsRowHighlight)
	expectThemeColor(t, "cleared edge", edge.Style.Bg, theme.Panel)
	m, _ = update(m, tea.MouseClickMsg{X: x, Y: second.Y, Button: tea.MouseLeft})
	if m.busy || m.focus != first.ID || m.network.Open {
		t.Fatal("clicking the label activated a switch")
	}
	m, _ = update(m, track)
	m, _ = update(m, tea.MouseWheelMsg{X: x, Y: second.Y, Button: tea.MouseWheelDown})
	if m.hover != "" || m.scroll == 0 {
		t.Fatal("scrolling retained the old hover row")
	}
}

func TestNetworkCardTabVisitsHeaderAndSwitchesInReadingOrder(t *testing.T) {
	for _, size := range [][2]int{{220, 50}, {120, 32}, {40, 16}} {
		b := hostTUNBackend()
		b.snapshot.Service = service.Status{State: "active", Active: true}
		terminal := &b.snapshot.TerminalProxy
		terminal.State, terminal.Desired, terminal.Pending, terminal.ActivationCommand = "pending", true, true, "source shell-hook"
		b.snapshot.Capabilities.SystemProxy.Supported = true
		b.snapshot.SystemProxy = app.SystemProxyStatus{Desktop: "GNOME", State: "off", CanEnable: true}
		m := ready(b)
		m.width, m.height = size[0], size[1]
		m.focus = "overview.card.dashboard.overview.network"
		m.layout()
		tab := special(tea.KeyTab)
		back := shiftTab()
		m, _ = update(m, special(tea.KeyEnter))
		actions := []string{"network.configure", "network.terminalDetails", "terminal.toggle", "network.systemDetails", "system.toggle", "network.tunDetails", "tun.toggle"}
		if m.focus != actions[0] {
			t.Fatal("card entry skipped its configuration action")
		}
		for _, key := range []tea.KeyPressMsg{tab, back} {
			if key.Mod == tea.ModShift {
				slices.Reverse(actions)
			}
			for _, want := range actions[1:] {
				m, _ = update(m, key)
				if m.focus != want || m.network.Open || m.form != "" || m.busy {
					t.Fatalf("%dx%d %s focused %q, want %q", size[0], size[1], key.String(), m.focus, want)
				}
				findTarget(t, m, want)
			}
		}
		m.stopRuntime()
	}
}

func TestNetworkDisabledSwitchesKeepGrayThumbWithoutAcceptingInput(t *testing.T) {
	b := hostTUNBackend()
	b.snapshot.TerminalProxy.State = "unsupported"
	b.snapshot.Capabilities.TUN.Supported, b.snapshot.TUN = false, true
	m := ready(b)
	directionCleanup(t, &m)
	m.width, m.height, m.focus = 160, 45, "network.configure"
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.layout()
	m, _ = update(m, tea.EnvMsg{"TERM=xterm-ghostty"})
	m, _ = update(m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 12, CellHeight: 24})
	tracks := m.switchMotion.locked
	if len(tracks) != 3 {
		t.Fatalf("want three disabled switches, got %+v", tracks)
	}
	images := m.View().Images
	for i, id := range []string{"terminal.toggle", "system.toggle", "tun.toggle"} {
		hit := tracks[i]
		if hasAction(m.targets, id) || hit.ID != "" || hit.X != tracks[0].X {
			t.Fatalf("%s should be aligned but not interactive: %+v", id, hit)
		}
		pos := 0.0
		if id == "tun.toggle" {
			pos = 1 // Unsupported here, but the stored policy is on.
		}
		want := (widget.Switch{Disabled: true}).CapsuleImage(pos, image.Pt(12, 24), m.colorProfile, m.effectiveTheme() == prefs.ThemeLight, false)
		want.X, want.Y = hit.X+hit.W-want.Width, hit.Y
		if !slices.Contains(images, want) {
			t.Fatalf("%s lost its disabled thumb at position %.0f", id, pos)
		}
		m, _ = update(m, tea.MouseMotionMsg{X: hit.X + hit.W/2, Y: hit.Y})
		if m.hover != "" {
			t.Fatalf("disabled %s triggered hover %q", id, m.hover)
		}
		expectThemeColor(t, id+" disabled row", themeViewCells(m).CellAt(hit.X-1, hit.Y).Style.Bg, theme.Panel)
		m, _ = click(m, hit)
		if m.busy || m.network.Open || m.form != "" || m.focus == id {
			t.Fatalf("clicking %s changed the disabled control", id)
		}
	}
	m.focus = "network.configure"
	m, _ = update(m, special(tea.KeyTab))
	if m.focus == "terminal.toggle" || m.focus == "system.toggle" || m.focus == "tun.toggle" {
		t.Fatalf("Tab stopped on disabled switch %s", m.focus)
	}
}

func TestNetworkToggleFocusFollowsNewObservation(t *testing.T) {
	snapshot := hostTUNBackend().snapshot
	snapshot.TerminalProxy.State = "on"
	snapshot.TerminalProxy.Desired = true
	m := Model{page: "overview", width: 120, height: 32, focus: "terminal.toggle"}
	m.adoptSnapshot(snapshot)
	assertFocus(t, m, "terminal.toggle")
	m.focus = "tun.toggle"
	snapshot.TUN = true
	m.adoptSnapshot(snapshot)
	assertFocus(t, m, "tun.toggle")
	snapshot.Capabilities.TUN.Supported = false
	m.adoptSnapshot(snapshot)
	assertFocus(t, m, "network.configure")
}

func TestOverviewDesktopSwitchOnlyMovesAfterReadback(t *testing.T) {
	b := &systemProxyBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.Capabilities.SystemProxy.Supported = true
	b.snapshot.SystemProxy = app.SystemProxyStatus{Desktop: "GNOME", State: "off", CanEnable: true}
	m := ready(b.fakeBackend)
	directionCleanup(t, &m)
	m.backend, m.focus, m.width, m.height = b, "system.toggle", 160, 45
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.layout()
	hit := findTarget(t, m, "system.toggle")
	row := ansi.Strip(strings.Split(m.screen, "\n")[hit.Y])
	for _, key := range []string{"dashboard.field.systemProxy"} {
		before, _, found := strings.Cut(row, m.tr(key))
		if !found {
			t.Fatalf("missing %s on desktop row %q", key, row)
		}
		m, _ = update(m, tea.MouseClickMsg{X: ansi.StringWidth(before), Y: hit.Y, Button: tea.MouseLeft})
		if m.busy || m.network.Open || len(b.requests) > 0 {
			t.Fatal("read-only text triggered a desktop action")
		}
	}
	m, cmd := click(m, hit)
	if !m.busy || len(b.requests) != 0 || m.switchMotion.position(hit.ID) != nil || hasAction(m.targets, hit.ID) {
		t.Fatal("an in-flight desktop switch moved or remained actionable")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	pos := m.switchMotion.position(hit.ID)
	if !slices.Equal(b.requests, []bool{true}) || pos == nil || *pos != 0 || m.switchMotion.due.IsZero() {
		t.Fatal("desktop switch did not start sliding after a confirmed change")
	}
	expectThemeColor(t, "clicked desktop row", themeViewCells(m).CellAt(hit.X-1, hit.Y).Style.Bg, theme.Panel)
	if !strings.Contains(ansi.Strip(m.screen), m.tr("system.disable")) {
		t.Fatal("the focused desktop switch must describe restoring prior settings")
	}
	b.snapshot.SystemProxy.State = "conflict"
	m.adoptSnapshot(b.snapshot)
	m.layout()
	m.syncSwitchMotion()
	if m.switchMotion.position(hit.ID) != nil || hasAction(m.targets, hit.ID) || !hasAction(m.targets, "network.systemDetails") || !hasAction(m.targets, "network.configure") {
		t.Fatal("external desktop changes must disable the switch and keep configuration available")
	}
}

func TestOverviewNetworkDetailsOpenSettings(t *testing.T) {
	b := hostTUNBackend()
	b.snapshot.Capabilities.TUN.Supported = false
	m := ready(b)
	directionCleanup(t, &m)
	m.width, m.height = 120, 32
	m.layout()
	for _, id := range []string{"system.bypass", "tun.help", "system.toggle", "tun.toggle"} {
		if hasAction(m.targets, id) || m.activate(id) != nil || m.network.Open || m.busy {
			t.Fatalf("disabled overview row offered %s", id)
		}
	}
	m, cmd := clickTarget(t, m, "network.terminalDetails")
	if !m.network.Open || m.network.Kind != "terminal" || cmd == nil {
		t.Fatalf("terminal settings icon did not open its dialog: open=%t kind=%q cmd=%t", m.network.Open, m.network.Kind, cmd != nil)
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if m.network.Step != "edit" || m.network.Focus != "terminal.ports" {
		t.Fatalf("terminal settings dialog did not finish loading: step=%q focus=%q", m.network.Step, m.network.Focus)
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.network.Open || m.focus != "network.terminalDetails" {
		t.Fatalf("closing terminal settings lost its originating icon: %q", m.focus)
	}
	m, _ = clickTarget(t, m, "network.configure")
	for _, tc := range []struct{ id, kind string }{{"network.systemDetails", "system"}, {"network.tunDetails", "tun"}} {
		m, _ = clickTarget(t, m, tc.id)
		if !m.network.Open || m.network.Kind != tc.kind || m.network.Focus != "ports.cancel" ||
			slices.Contains(m.network.Controls, "system.enable") || slices.Contains(m.network.Controls, "tun.policy") {
			t.Fatalf("%s offered a live change: %v", tc.id, m.network.Controls)
		}
		m, _ = update(m, special(tea.KeyEscape))
		if m.focus != tc.id || m.network.Open || m.busy {
			t.Fatalf("closing %s lost its original action: %s", tc.kind, m.focus)
		}
	}
	b.snapshot.Capabilities.SystemProxy.Supported, b.snapshot.Capabilities.TUN.Supported = true, true
	m.adoptSnapshot(b.snapshot)
	for _, id := range []string{"system.bypass", "tun.help"} {
		if m.activate(id) != nil || m.network.Open {
			t.Fatalf("stale action %s opened a live editor", id)
		}
	}
}

func TestOverviewNetworkDetailIconsOpenMatchingSettings(t *testing.T) {
	for _, tc := range []struct {
		id, kind, loadedFocus string
	}{
		{"network.terminalDetails", "terminal", "terminal.ports"},
		{"network.systemDetails", "system", "ports.cancel"},
		{"network.tunDetails", "tun", "ports.cancel"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			b := hostTUNBackend()
			b.snapshot.Capabilities.TUN.Supported = false
			m := ready(b)
			directionCleanup(t, &m)
			m.width, m.height = 120, 32
			m.layout()

			m, cmd := clickTarget(t, m, tc.id)
			if !m.network.Open || m.network.Kind != tc.kind {
				t.Fatalf("%s icon opened the wrong dialog: open=%t kind=%q", tc.id, m.network.Open, m.network.Kind)
			}
			if tc.kind == "terminal" {
				if cmd == nil {
					t.Fatal("terminal settings did not start loading")
				}
				m, _ = update(m, actionCmd(t, cmd)())
			}
			if m.network.Step != "edit" || m.network.Focus != tc.loadedFocus {
				t.Fatalf("%s dialog did not reach the expected editor: step=%q focus=%q", tc.id, m.network.Step, m.network.Focus)
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.network.Open || m.focus != tc.id {
				t.Fatalf("closing %s lost the originating icon: open=%t focus=%q", tc.id, m.network.Open, m.focus)
			}
		})
	}
}

func TestPortsDetailsShowFreshAddressesAndKeepControllerCredentialsPrivate(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m := Model{locale: i18n.New(language), network: network.New(), snapshot: app.Snapshot{
				Installed: true, MixedPort: 17890,
				Controller: "http://private-user:private-password@[::1]:19191/private-path?token=private-token#private-fragment",
			}}
			m.network.Kind, m.network.Step = "control", "edit"
			m.network.Current = app.RuntimeSettings{MixedPort: 18080, ControllerPort: 19090, ControllerHost: "::1"}
			m.networkEditor().InitAccess()
			doc, _, _ := m.networkDocument(80)
			plain := ansi.Strip(strings.Join(doc.Lines, "\n"))
			for _, want := range []string{"[::1]:19090", m.tr("access.secret")} {
				if !strings.Contains(plain, want) {
					t.Fatalf("freshly loaded endpoint %q missing from settings: %s", want, plain)
				}
			}
			for _, hidden := range []string{"127.0.0.1:17890", "127.0.0.1:18888", "[::1]:19191", "[::1]:19999", "private-user", "private-password", "private-path", "private-token", "private-fragment"} {
				if strings.Contains(plain, hidden) {
					t.Fatalf("settings showed stale/proposed endpoint or leaked %q: %s", hidden, plain)
				}
			}
		})
	}
}

// A saved shell request and the foreground command producing it are distinct.
// While the command runs the switch cannot be reversed, including by mouse.
func TestOverviewTerminalSwitchWaitsForReadbackAndRejectsRepeatedInput(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.Service = service.Status{State: "active", Active: true}
	b.snapshot.TerminalProxy.State = "off"
	m := ready(b.fakeBackend)
	m.backend = b
	defer m.stopRuntime()
	m.focus, m.width, m.height = "terminal.toggle", 160, 45
	m.layout()
	initial := findTarget(t, m, m.focus)
	m, cmd := update(m, tea.MouseClickMsg{X: initial.X, Y: initial.Y, Button: tea.MouseLeft})
	s := m.navigationOptions().networkView().TerminalStatus()
	if !m.busy || s.Toggle.Enabled() || !s.Toggle.Pending || s.Toggle.On || b.calls != 0 || hasAction(m.targets, "terminal.toggle") {
		t.Fatal("in-flight switch advertised an applied value or remained clickable")
	}
	repeat := special(tea.KeyEnter)
	repeat.IsRepeat = true
	id := m.id
	m, _ = update(m, repeat)
	if m.id != id || m.activate("terminal.toggle") != nil {
		t.Fatal("in-flight switch accepted another activation")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	s = m.navigationOptions().networkView().TerminalStatus()
	if b.calls != 1 || m.busy || !s.Toggle.Enabled() || !s.Toggle.On || s.Toggle.Pending || !s.Waiting || s.Label() != m.tr("dashboard.network.pending") {
		t.Fatal("observed shell activation requirement was lost or presented as applied")
	}
	m, _ = update(m, repeat)
	if m.busy || m.id != id {
		t.Fatal("held key reversed the saved request after completion")
	}
}

func TestNetworkSwitchesShowUnknownAfterActionReadbackFails(t *testing.T) {
	for _, id := range []string{"terminal.toggle", "tun.toggle"} {
		t.Run(id, func(t *testing.T) {
			b := &terminalBackend{fakeBackend: hostTUNBackend()}
			b.snapshot.Service = service.Status{State: "active", Active: true}
			b.snapshot.TerminalProxy.State = "off"
			b.snapshot.TUN = true
			m := ready(b.fakeBackend)
			defer m.stopRuntime()
			m.backend = b
			m.focus = id
			m.width, m.height = 120, 32
			m.layout()
			cmd := m.activate(id)
			if id == "tun.toggle" {
				cmd = m.tunConfirmationAction("tun.confirm")
			}
			b.snapshotErr = errors.New("fixture readback unavailable")
			m, _ = update(m, actionCmd(t, cmd)())
			s, _ := m.overviewFrame().Switch(id)
			network := m.navigationOptions().networkView()
			status := network.TerminalStatus()
			if id == "tun.toggle" {
				status = network.TUNStatus()
			}
			if s.Enabled() || status.Label() != m.tr("dashboard.status.unknown") || m.failure == "" || m.activate(id) != nil {
				t.Fatal("failed readback presented the earlier value as confirmed")
			}
			b.snapshotErr = nil
			m.adoptSnapshot(b.snapshot)
			s, _ = m.overviewFrame().Switch(id)
			if !s.Enabled() {
				t.Fatal("successful observation did not restore the switch")
			}
		})
	}
}
