package settings

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func networkTarget(card Card, id string) (layout.Region, bool) {
	for _, target := range card.Targets {
		if target.ID == id {
			return target, true
		}
	}
	return layout.Region{}, false
}

func TestNetworkCardUsesScopeSpecificTUNLabel(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		o := Options{Locale: i18n.New(language)}
		o.Snapshot.Installed, o.Snapshot.Capabilities.TUN.Supported = true, true
		for _, tc := range []struct{ scope, name string }{
			{"uid", "dashboard.network.virtualNIC"},
			{"host", "dashboard.network.tun"},
		} {
			o.Snapshot.Capabilities.TUNScope = tc.scope
			card := NetworkCard(o, 80)
			line := ansi.Strip(strings.Join(card.Lines, "\n"))
			if !strings.Contains(line, o.Locale.T(tc.name)) || strings.Contains(line, " · ") {
				t.Fatalf("unexpected %s label or summary:\n%s", tc.scope, line)
			}
		}
	}
}

func TestNetworkCardShowsQuickSwitchesAndConfigGears(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := Options{Locale: i18n.New(lang)}
		s := &o.Snapshot
		s.Installed, s.Service.Active = true, true
		s.TerminalProxy = shellproxy.Status{Desired: true, Shell: "zsh"}
		s.Capabilities.SystemProxy.Supported = true
		s.SystemProxy = app.SystemProxyStatus{State: "on", Desktop: "GNOME", CanDisable: true}
		s.Capabilities.TUN.Supported = true
		s.TUN, s.TUNActual = true, new(true)
		s.TerminalBypass.Custom = "alpha.test,beta.test"
		s.SystemProxy.Bypass.Custom = "office.test"
		s.BypassRules.CommonBypass, s.BypassRules.TerminalBypass, s.BypassRules.SystemBypass = "alpha.test", "beta.test", "office.test"
		s.RuntimeSettings.MixedPort = 17897
		rows := []struct{ detail, toggle string }{
			{"network.terminalDetails", "terminal.toggle"},
			{"network.systemDetails", "system.toggle"},
			{"network.tunDetails", "tun.toggle"},
		}
		for _, transition := range []struct{ state, statusKey string }{
			{state: "enabling", statusKey: "dashboard.network.enabling"},
			{state: "disabling", statusKey: "dashboard.network.disabling"},
		} {
			s.TerminalProxy.State = transition.state
			for _, width := range []int{36, 80} {
				c := NetworkCard(o, width)
				if len(c.Targets) != len(rows)*2+1 {
					t.Fatalf("width %d: missing gear or switch targets: %+v", width, c.Targets)
				}
				for _, line := range c.Lines {
					if ansi.StringWidth(line) != width {
						t.Fatalf("width %d: network row overflow %q", width, line)
					}
				}
				for _, row := range rows {
					gear, ok := networkTarget(c, row.detail)
					if !ok || gear.Switch {
						t.Fatalf("width %d: missing config gear %s: %+v", width, row.detail, c.Targets)
					}
					toggle, ok := networkTarget(c, row.toggle)
					if !ok || !toggle.Switch || toggle.Y != gear.Y {
						t.Fatalf("width %d: missing quick switch %s beside %s: %+v", width, row.toggle, row.detail, c.Targets)
					}
					value := ansi.Strip(c.Lines[gear.Y])
					if strings.Contains(value, ".test") || strings.Contains(value, "GNOME") || strings.Contains(value, "zsh") || strings.Contains(value, "17897") {
						t.Fatalf("network details leaked into the summary: %q", value)
					}
				}
				status := o.Locale.T(transition.statusKey)
				terminal, ok := networkTarget(c, "network.terminalDetails")
				if !ok || !strings.Contains(ansi.Strip(strings.Join(c.Lines, "\n")), status) {
					t.Fatalf("width %d: terminal transition status disappeared", width)
				}
				if width >= 80 {
					if !strings.Contains(ansi.Strip(c.Lines[terminal.Y]), status) {
						t.Fatalf("width %d: terminal transition status did not stay in the middle column", width)
					}
					gear, _ := networkTarget(c, "network.terminalDetails")
					toggle, _ := networkTarget(c, "terminal.toggle")
					middle := ansi.Strip(ansi.Cut(c.Lines[terminal.Y], gear.X+gear.W, toggle.X))
					if !strings.Contains(middle, status) {
						t.Fatalf("width %d: terminal transition status was outside the middle column: %q", width, middle)
					}
					for y, line := range c.Lines {
						if y != terminal.Y && strings.Contains(ansi.Strip(line), status) {
							t.Fatalf("width %d: terminal transition status moved below the row", width)
						}
					}
				}
				if _, ok := networkTarget(c, "network.bypassDetails"); !ok {
					t.Fatalf("%s width %d: bypass detail link missing", transition.state, width)
				}
			}
		}
	}
}

func TestNetworkCardBasicModeHidesIdleStateText(t *testing.T) {
	o := Options{Locale: i18n.New(i18n.English)}
	s := &o.Snapshot
	s.Installed, s.Service.Active = true, true
	s.TerminalProxy = shellproxy.Status{State: "off", Shell: "zsh"}
	s.Capabilities.SystemProxy.Supported = true
	s.SystemProxy = app.SystemProxyStatus{State: "off", CanEnable: true}
	s.Capabilities.TUN.Supported = true
	s.TUNActual = new(false)

	card := NetworkCard(o, 80)
	for _, id := range []string{"network.terminalDetails", "network.systemDetails", "network.tunDetails"} {
		target, ok := networkTarget(card, id)
		if !ok {
			t.Fatalf("missing network config target %s", id)
		}
		line := ansi.Strip(card.Lines[target.Y])
		for _, key := range []string{"dashboard.network.on", "dashboard.network.off", "dashboard.network.updating"} {
			if strings.Contains(line, o.Locale.T(key)) {
				t.Fatalf("idle basic row %s exposed %q: %q", id, key, line)
			}
		}
	}
}

func TestBusyNetworkCardKeepsConfigGearsAndDisablesTargets(t *testing.T) {
	o := Options{Locale: i18n.New(i18n.English), Icons: widget.NerdIcons, Busy: true}
	s := &o.Snapshot
	s.Installed, s.Service.Active = true, true
	s.TerminalProxy = shellproxy.Status{State: "off", Shell: "zsh"}
	s.Capabilities.SystemProxy.Supported = true
	s.SystemProxy = app.SystemProxyStatus{State: "off", CanEnable: true}
	s.Capabilities.TUN.Supported = true
	s.TUNActual = new(false)

	card := NetworkCard(o, 80)
	gear := o.Icons.Glyph(widget.IconAdjust)
	if got := strings.Count(ansi.Strip(strings.Join(card.Lines, "\n")), gear); got != 3 {
		t.Fatalf("busy settings network card rendered %d config gears, want 3:\n%s", got, ansi.Strip(strings.Join(card.Lines, "\n")))
	}
	for _, id := range []string{"network.terminalDetails", "network.systemDetails", "network.tunDetails"} {
		if _, ok := networkTarget(card, id); ok {
			t.Fatalf("busy settings network card left %s clickable: %+v", id, card.Targets)
		}
	}
	for _, line := range card.Lines {
		if ansi.StringWidth(line) != 80 {
			t.Fatalf("busy settings network row changed width: %d != 80 in %q", ansi.StringWidth(line), line)
		}
	}
}

func TestNetworkCardPrioritizesAuthMismatch(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := Options{Locale: i18n.New(lang)}
		s := &o.Snapshot
		s.Installed, s.Service.Active, s.TerminalAuthRequired, s.TerminalPort = true, true, true, 7890
		for _, state := range []string{"off", "waiting", "unsupported"} {
			s.TerminalProxy.State = state
			for _, width := range []int{36, 80} {
				card := NetworkCard(o, width)
				target, ok := networkTarget(card, "network.terminalDetails")
				if !ok {
					t.Fatalf("missing terminal config target")
				}
				_ = target
				text := ansi.Strip(strings.Join(card.Lines, "\n"))
				if !strings.Contains(text, o.Locale.T("settings.network.authMismatch")) || strings.Contains(text, " · ") {
					t.Fatalf("%s/%s/%d: missing or obscured cause %q", lang, state, width, text)
				}
			}
		}
	}
}

func TestNetworkCardKeepsFailureReasonsOnNarrowScreens(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := Options{Locale: i18n.New(lang)}
		s := &o.Snapshot
		s.Installed, s.Service.Active, s.Capabilities.TUN.Supported = true, true, true
		s.TUNError = "route lookup failed"
		for _, tc := range []struct {
			state  string
			port   app.TerminalPortIssue
			reason string
		}{
			{"unsupported", app.TerminalPortDisabled, "settings.network.portDisabled"},
			{"unsupported", app.TerminalBindExcluded, "settings.network.bindExcluded"},
			{"unsupported", app.TerminalAccessDenied, "settings.network.accessDenied"},
			{"unsupported", app.TerminalProbeFailed, "settings.network.probeFailed"},
			{"error", 0, "settings.network.syncUnknown"},
			{"conflict", 0, "settings.network.integrationError"},
		} {
			s.TerminalProxy.State, s.TerminalPortIssue = tc.state, tc.port
			for _, width := range []int{36, 80} {
				card := NetworkCard(o, width)
				for id, key := range map[string]string{"network.terminalDetails": tc.reason, "network.tunDetails": "settings.network.routesUnknown"} {
					target, ok := networkTarget(card, id)
					if !ok {
						t.Fatalf("missing target %s", id)
					}
					_ = target
					text := ansi.Strip(strings.Join(card.Lines, "\n"))
					if !strings.Contains(text, o.Locale.T(key)) || strings.Contains(text, " · ") {
						t.Fatalf("%s/%d: expected %s without secondary hints in %q", lang, width, key, text)
					}
				}
			}
		}
	}
}

func TestNetworkCardSummarizesOnlyCurrentObservation(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := Options{Locale: i18n.New(lang)}
		s := &o.Snapshot
		s.Installed, s.TerminalDefault, s.Service.Active = true, true, true
		s.TerminalPort = 7890
		s.TerminalProxy = shellproxy.Status{State: "off", Shell: "bash"}
		s.SystemProxy = app.SystemProxyStatus{State: "on", Desktop: "StaleDesktop"}
		check := func() {
			t.Helper()
			c := NetworkCard(o, 80)
			for _, id := range []string{"network.terminalDetails", "network.systemDetails", "network.tunDetails"} {
				target, ok := networkTarget(c, id)
				if !ok {
					t.Fatalf("missing target %s", id)
				}
				if strings.Contains(ansi.Strip(c.Lines[target.Y]), "StaleDesktop") {
					t.Fatalf("network row leaked stale desktop details")
				}
			}
		}
		s.TerminalBypass.Inherited = "inherited.test"
		check()
		s.Capabilities.SystemProxy.Supported = true
		s.SystemProxy = app.SystemProxyStatus{State: "off", CanEnable: true}
		check()
		s.SystemProxy = app.SystemProxyStatus{State: "conflict"}
		check()
		s.Capabilities.SystemProxy.Supported = false
		s.TerminalDefault = false
		s.TerminalProxy.State = "on"
		check()
		// Undo leaves this shell on. New shells still default to off.
		s.TerminalProxy = shellproxy.Status{State: "enabling", Shell: "bash", Desired: true, Applied: true, RevisionOnly: true}
		check()
		for _, tc := range []struct{ state, key string }{
			{"uninstalled", "notSetUp"}, {"outdated", "outdated"},
			{"customized", "customized"}, {"waiting", "waiting"},
		} {
			s.TerminalProxy = shellproxy.Status{State: tc.state, Shell: "bash"}
			check()
		}
		s.TerminalProxy = shellproxy.Status{State: "unsupported", Shell: "dash"}
		check()
		s.TerminalProxy = shellproxy.Status{State: "unsupported", Shell: "other"}
		check()
		s.TerminalProxy = shellproxy.Status{State: "disabling", Shell: "zsh", Applied: true}
		s.Capabilities.TUN.Supported, s.TUN, s.TUNActual = true, true, new(false)
		check()
		s.TUNActual = nil
		s.TerminalProxy.State = "pending"
		check()
		o.StateUnavailable = true
		c := NetworkCard(o, 80)
		text := ansi.Strip(strings.Join(c.Lines, "\n"))
		if len(c.Targets) != 0 || strings.Contains(text, "zsh") {
			t.Fatalf("stale snapshot exposed live network state: %s", text)
		}
	}
}
