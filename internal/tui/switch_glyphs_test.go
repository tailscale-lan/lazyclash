package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestSwitchGlyphEnvironment(t *testing.T) {
	for _, tc := range []struct {
		name           string
		env            tea.EnvMsg
		capsule, probe bool
	}{
		{"Termius", tea.EnvMsg{"TERM=xterm-256color", "TERM_PROGRAM=Termius"}, true, true},
		{"unlisted", tea.EnvMsg{"TERM=xterm-256color", "TERM_PROGRAM=FutureTerm"}, true, true},
		{"SSH without program", tea.EnvMsg{"TERM=xterm-256color", "SSH_TTY=/dev/pts/5"}, true, true},
		{"specific TERM", tea.EnvMsg{"TERM=xterm-kitty"}, true, true},
		{"automatic", tea.EnvMsg{"TERM=custom-256color", "LAZYCLASH_SWITCH_STYLE=auto"}, true, true},
		{"Windows Terminal", tea.EnvMsg{"TERM=xterm-256color", "WT_SESSION="}, true, true},
		{"console", tea.EnvMsg{"TERM=linux"}, false, false},
		{"dumb", tea.EnvMsg{"TERM=dumb"}, false, false},
		{"no terminal", nil, false, false},
		{"tmux", tea.EnvMsg{"TERM=tmux-256color"}, true, false},
		{"inherited name", tea.EnvMsg{"TERM=xterm-kitty", "TMUX=/tmp/example"}, true, false},
		{"screen", tea.EnvMsg{"TERM=screen-256color"}, true, false},
		{"STY", tea.EnvMsg{"TERM=xterm-256color", "STY=example"}, true, false},
		{"Zellij", tea.EnvMsg{"TERM=xterm-ghostty", "ZELLIJ=0"}, true, false},
		{"opt out", tea.EnvMsg{"TERM=xterm-kitty", "LAZYCLASH_SWITCH_STYLE=pixel"}, false, false},
		{"opt in", tea.EnvMsg{"TERM=xterm-256color", "LAZYCLASH_SWITCH_STYLE=capsule"}, true, false},
		{"no color", tea.EnvMsg{"TERM=xterm-ghostty", "LAZYCLASH_SWITCH_STYLE=capsule", "NO_COLOR=0"}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, cmd := detectSwitchGlyphs(tc.env)
			if (cmd != nil) != tc.probe || g.capsule() != tc.capsule {
				t.Fatalf("state %+v, queried=%v, want capsule=%v, query=%v", g, cmd != nil, tc.capsule, tc.probe)
			}
			if cmd != nil {
				const probe = "\x1b]7771;?;57526;57524\x1b\\\x1b_25a1;s\x1b\\\x1b[c"
				if got := cmd(); got != (tea.RawMsg{Msg: probe}) {
					t.Fatalf("initial probe = %#v", got)
				}
			}
			// A missing half must override any built-in or inferred renderer.
			g.update(uv.UnknownOscEvent("\x1b]7771;!;57526;\x07"))
			if g.capsule() != (tc.capsule && !tc.probe) {
				t.Fatalf("unexpected response to missing glyph: %+v", g)
			}
		})
	}
}

func TestSwitchGlyphQueries(t *testing.T) {
	const support = uv.UnknownApcEvent("\x1b_25a1;s;fmt=vg;cap=grapheme\x1b\\")
	da1 := uv.PrimaryDeviceAttributesEvent{62}
	const left = uv.UnknownApcEvent("\x1b_25a1;q;cp=e0b6;status=system\x1b\\")
	const right = uv.UnknownApcEvent("\x1b_25a1;q;cp=e0b4;status=system\x1b\\")
	const absent = uv.UnknownApcEvent("\x1b_25a1;q;cp=e0b4;status=\x1b\\")
	const full = uv.UnknownOscEvent("\x1b]7771;!;57526;57524\x07")
	const partial = uv.UnknownOscEvent("\x1b]7771;!;57526\x07")
	for _, tc := range []struct {
		name    string
		replies []tea.Msg
		want    bool
	}{
		{"no reply", nil, true},
		{"unknown protocols", []tea.Msg{da1, support, partial}, true},
		{"unrelated events", []tea.Msg{uv.UnknownOscEvent("\x1b]7771;!;65\x07"), absent}, true},
		{"OSC omitted", []tea.Msg{partial, full}, false},
		{"OSC empty slots", []tea.Msg{uv.UnknownOscEvent("\x1b]7771;!;;\x1b\\")}, false},
		{"OSC missing left", []tea.Msg{uv.UnknownOscEvent("\x1b]7771;!;;57524\x07")}, false},
		{"OSC BEL", []tea.Msg{full, partial}, true},
		{"OSC ST", []tea.Msg{uv.UnknownOscEvent("\x1b]7771;!;57526;57524\x1b\\"), partial}, true},
		{"APC duplicate", []tea.Msg{support, left, left}, false},
		{"APC missing", []tea.Msg{support, left, absent, right}, false},
		{"APC both", []tea.Msg{support, da1, right, left}, true},
		{"APC extension", []tea.Msg{support, uv.UnknownApcEvent("\x1b_25a1;q;cp=e0b4;status=future,system\x1b\\"), left}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, _ := detectSwitchGlyphs(tea.EnvMsg{"TERM=xterm-256color", "TERM_PROGRAM=FutureTerm"})
			for i, msg := range tc.replies {
				next := g.update(msg)
				if msg == support && i == 0 {
					if next == nil || next() != (tea.RawMsg{Msg: "\x1b_25a1;q;cp=e0b6\x1b\\\x1b_25a1;q;cp=e0b4\x1b\\"}) {
						t.Fatal("expected coverage query for both semicircles")
					}
				} else if next != nil {
					t.Fatalf("unexpected follow-up query after %#v", tc.replies[:i+1])
				}
			}
			if g.capsule() != tc.want {
				t.Fatalf("after %#v: %+v, want capsule=%v", tc.replies, g, tc.want)
			}
		})
	}
}

func TestSwitchGlyphThumbContrast(t *testing.T) {
	for _, name := range []string{prefs.ThemeDark, prefs.ThemeLight} {
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
			for _, surface := range []string{theme.Panel, theme.SettingsRowHighlight, theme.ModalBackground} {
				for _, on := range []bool{false, true} {
					m := Model{theme: name, colorProfile: profile, width: widget.SwitchTravel + 4, height: 1}
					m.screen = (widget.Switch{On: on}).View(widget.SwitchOptions{Capsule: true, Surface: surface})
					cells := themeViewCells(m)
					start := 2
					if on {
						start += widget.SwitchTravel
					}
					for _, x := range []int{start, start + 1} {
						c := cells.CellAt(x, 0).Style
						if c.Fg == nil || c.Bg == nil || terminalContrast(c.Fg, c.Bg) < 3 {
							t.Fatalf("%s %s on=%v surface=%s thumb cell %d: %+v", name, profile, on, surface, x, c)
						}
					}
				}
			}
		}
	}
}

func TestSwitchGlyphLayoutAndLateReply(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.page, m.focus, m.settings.Tab = "settings", "settings.ipv6", settings.Network
	m.width, m.height = 160, 45
	m.snapshot.CoreSettings.IPv6 = "on"
	m.layout()
	first := findTarget(t, m, m.focus)
	const on = "\ue0b6 \ue0b6\ue0b4"
	check := func(want string) {
		t.Helper()
		got := settingsPaintedTarget(t, m.screen, m.targets, "settings.ipv6")
		if !strings.HasSuffix(got, want) || first != findTarget(t, m, "settings.ipv6") {
			t.Fatalf("settings switch %q, want %q with unchanged hit area", got, want)
		}
		d := modal.Document{Width: 40}
		m.networkEditor().ControlSwitch(&d, network.AllowLANID, "LAN", true)
		if !strings.Contains(ansi.Strip(strings.Join(d.Lines, "\n")), want) {
			t.Fatal("access dialog did not follow settings style")
		}
		// A remote source makes the proxy update switch available.
		profile := m
		profile.form = "profile-settings"
		profile.profileDialogs.fields = newProfileCreateState()
		profile.profileDialogs.fields.proxyUpdates = true
		profile.profileDialogs.fields.source.SetValue("https://example.invalid/feed")
		row := strings.Join(profile.renderProfileProxyUpdates(45).Lines, "\n")
		if !strings.Contains(ansi.Strip(row), want) {
			t.Fatalf("profile updates switch = %q, want %q", ansi.Strip(row), want)
		}
	}
	m, _ = update(m, tea.EnvMsg{"TERM=xterm-256color", "TERM_PROGRAM=Termius"})
	check(on)
	m, _ = update(m, uv.UnknownOscEvent("\x1b]7771;!;;57524\x07"))
	check("░░██")
	m, _ = update(m, tea.EnvMsg{"TERM=xterm-256color"})
	check(on)
	for _, p := range []colorprofile.Profile{colorprofile.ANSI, colorprofile.ASCII, colorprofile.ANSI256} {
		m, _ = update(m, tea.ColorProfileMsg{Profile: p})
		if p == colorprofile.ANSI256 {
			check(on)
		} else {
			check("░░██")
		}
	}
	m, _ = update(m, tea.EnvMsg{"TERM=xterm-ghostty", "LAZYCLASH_SWITCH_STYLE=pixel"})
	check("░░██")
}
