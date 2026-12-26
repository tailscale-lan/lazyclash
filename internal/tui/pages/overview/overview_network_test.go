package overview

import (
	"slices"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestOverviewNetworkOnlyTitleIsBold(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		o := View{Locale: i18n.New(language), Snapshot: hostTUNSnapshot(), Focus: "terminal.toggle"}
		o.Snapshot.Service = service.Status{Active: true, State: "active"}
		o.Snapshot.TerminalProxy.State = "on"
		o.Snapshot.TUNActual = new(false)
		for _, width := range []int{40, 70} {
			card := overviewNetworkCard(o, width)
			screen := uv.NewScreenBuffer(width, len(card.Lines))
			uv.NewStyledString(strings.Join(card.Lines, "\n")).Draw(screen, screen.Bounds())
			for i, key := range []string{"dashboard.overview.network", "terminal.title", "dashboard.field.systemProxy", "dashboard.network.tun"} {
				label := o.Locale.T(key)
				y := findAuxiliaryLine(card.Lines, label)
				if y < 0 {
					t.Fatalf("%s at %d: missing %q", language, width, label)
				}
				x := labelColumn(t, ansi.Strip(card.Lines[y]), label)
				if bold := screen.CellAt(x, y).Style.Attrs&uv.AttrBold != 0; bold != (i == 0) {
					t.Fatalf("%s at %d: %q bold = %t", language, width, label, bold)
				}
			}
		}
	}
}

func TestOverviewNetworkShowsThreeRowsAndGatesActions(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{16, 40, 100} {
			for _, state := range []string{"", "unsupported", "off", "incomplete", "error"} {
				for _, tun := range []bool{false, true} {
					o := View{Locale: i18n.New(language), Snapshot: hostTUNSnapshot()}
					o.Snapshot.TerminalProxy.State = state
					o.Snapshot.Capabilities.TUN.Supported = tun
					o.Snapshot.MixedPort = 17890
					o.Snapshot.Controller = "http://private-user:private-password@127.0.0.1:19090/private-path?token=private-token"
					card := overviewNetworkCard(o, width)
					view := ansi.Strip(strings.Join(card.Lines, "\n"))
					assertCanvas(t, view, width, len(card.Lines))
					assertRegions(t, card.Targets, width, len(card.Lines))
					if !hasAction(card.Targets, "network.configure") {
						t.Fatalf("incorrect settings entry for shell=%q TUN=%t:\n%s", state, tun, view)
					}
					if width >= 40 && (!strings.Contains(view, o.Locale.T("terminal.title")) || !strings.Contains(view, o.Locale.T("dashboard.field.systemProxy")) || hasAction(card.Targets, "system.bypass") ||
						!strings.Contains(view, o.Locale.T("dashboard.network.tun"))) {
						t.Fatalf("incorrect capability rows for shell=%q TUN=%t:\n%s", state, tun, view)
					}
					for _, hidden := range []string{"17890", "127.0.0.1", "private-user", "private-password", "private-path", "private-token"} {
						if strings.Contains(view, hidden) {
							t.Fatalf("network summary exposed %q:\n%s", hidden, view)
						}
					}
					o.StateUnavailable = true
					if c := overviewNetworkCard(o, width); len(c.Targets) != 0 {
						t.Fatal("unreadable snapshot exposed actions")
					}
				}
			}
		}
	}
}

func TestOverviewNetworkHostTUNGuardsSwitchIntent(t *testing.T) {
	actual := false
	o := View{Snapshot: hostTUNSnapshot()}
	o.Snapshot.Service = service.Status{Active: true, State: "active"}
	o.Snapshot.TUN, o.Snapshot.TUNActual = true, &actual
	for _, kind := range []string{"service error", "transition", "busy", "applying", "unreadable snapshot"} {
		candidate := o
		switch kind {
		case "service error":
			candidate.Snapshot.ServiceError = "Manager unavailable"
		case "transition":
			candidate.Snapshot.Service.State = "activating"
		case "busy":
			candidate.Busy = true
		case "applying":
			candidate.PendingOperation = "tun"
		case "unreadable snapshot":
			candidate.StateUnavailable = true
		}
		card := overviewNetworkCard(candidate, 100)
		control, found := candidate.Switch("tun.toggle")
		if _, actionable := control.Intent(); !found || actionable || hasAction(card.Targets, "tun.toggle") {
			t.Fatalf("%s retained an actionable TUN operation", kind)
		}
	}
}

func TestNetworkRowsAlignLabelsDetailsAndSwitches(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		o := View{Locale: i18n.New(language), Snapshot: hostTUNSnapshot(), Tooltips: true}
		o.Snapshot.Service = service.Status{Active: true, State: "active"}
		o.Snapshot.TerminalProxy.State, o.Snapshot.TerminalProxy.Shell = "off", "zsh"
		o.Snapshot.Capabilities.SystemProxy.Supported = true
		o.Snapshot.SystemProxy = app.SystemProxyStatus{State: "on", CanDisable: true, Desktop: "GNOME"}
		o.Snapshot.TUNActual = new(false)
		for _, width := range []int{36, 44, 46, 66, 100} {
			for _, style := range []widget.Shape{widget.ShapeCapsule, widget.ShapeFor(false)} {
				o.Shape = style
				card := overviewNetworkCard(o, width)
				view := ansi.Strip(strings.Join(card.Lines, "\n"))
				if strings.Contains(view, "zsh") || strings.Contains(view, "GNOME") || len(card.Lines) != 9 {
					t.Fatalf("width %d: unexpected metadata or card height:\n%s", width, view)
				}
				tr := o.Locale.T
				for i, tc := range []struct {
					id, detail, label string
				}{
					{"terminal.toggle", "network.terminalDetails", tr("terminal.title")},
					{"system.toggle", "network.systemDetails", tr("dashboard.field.systemProxy")},
					{"tun.toggle", "network.tunDetails", tr("dashboard.network.tun")},
				} {
					hit := findTarget(t, card.Targets, tc.id)
					line := ansi.Strip(card.Lines[hit.Y])
					detail := findTarget(t, card.Targets, tc.detail)
					if hit.Y != 3+2*i || !hit.Switch || hit.X+hit.W != width-2 || !strings.Contains(line, tc.label) || detail.Y != hit.Y || detail.W == 0 {
						t.Fatalf("%s/%d: misplaced %s: %+v\n%s", language, width, tc.id, hit, view)
					}
					face := ansi.Cut(line, hit.X, hit.X+hit.W)
					if hit.W != ansi.StringWidth((widget.Switch{}).View(o.switchOptions(tc.id, ""))) || strings.ContainsAny(line, "○●") || !strings.ContainsAny(face, "░\ue0b6") {
						t.Fatalf("duplicate marker or missing switch: %q", line)
					}
					if tc.id == "system.toggle" && hit.Tooltip.MessageKey != "system.disable" {
						t.Fatal("no restore hint on desktop switch")
					}
				}
			}
		}
	}
}

func TestOverviewNetworkShortTerminalLabels(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		for _, tc := range []struct {
			state, shell, key string
			auth, waiting     bool
		}{
			{"uninstalled", "bash", "notSetUp", false, false},
			{"outdated", "fish", "outdated", false, false},
			{"customized", "zsh", "customized", false, false},
			{"waiting", "bash", "waiting", false, true},
			{"waiting", "bash", "error", true, false},
			{"unsupported", "dash", "manual", false, false},
			{"unsupported", "other", "manual", false, false},
		} {
			o := View{Locale: i18n.New(lang), Snapshot: hostTUNSnapshot()}
			s := &o.Snapshot
			s.Service = service.Status{Active: true, State: "active"}
			s.TerminalProxy.State, s.TerminalProxy.Shell = tc.state, tc.shell
			s.TerminalProxy.Desired = tc.state == "waiting"
			s.TerminalPort, s.TerminalAuthRequired = 7890, tc.auth
			card := overviewNetworkCard(o, 36)
			row := ansi.Strip(card.Lines[3])
			status := o.Locale.T("dashboard.network." + tc.key)
			if (tc.waiting && !strings.Contains(row, status)) || (!tc.waiting && strings.Contains(row, status)) || strings.Contains(row, "◌") || !strings.Contains(row, o.Locale.T("terminal.title")) || len(card.Lines) != 9 {
				t.Fatalf("%s/%s: status text remained in the compact row: %q", lang, tc.state, row)
			}
		}
	}
}

func TestNetworkWritesShowTransitionStatusInBasicMode(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		o := View{Locale: i18n.New(language), Snapshot: hostTUNSnapshot()}
		o.Snapshot.Service = service.Status{Active: true, State: "active"}
		o.Snapshot.TerminalProxy.State = "off"
		o.Snapshot.Capabilities.SystemProxy.Supported = true
		o.Snapshot.SystemProxy = app.SystemProxyStatus{State: "off", CanEnable: true}
		o.Snapshot.TUNActual = new(false)
		idle := overviewNetworkCard(o, 80)
		for _, id := range []string{"terminal.toggle", "system.toggle", "tun.toggle"} {
			line := ansi.Strip(idle.Lines[findTarget(t, idle.Targets, id).Y])
			if strings.Contains(line, o.Locale.T("dashboard.network.off")) || strings.Contains(line, o.Locale.T("dashboard.network.on")) {
				t.Fatalf("idle basic row exposed settled status %q", line)
			}
		}
		for _, width := range []int{36, 46, 66} {
			before := overviewNetworkCard(o, width)
			for rowIndex, tc := range []struct {
				op string
			}{
				{"terminal-proxy"},
				{"system-proxy:enable"},
				{"tun"},
			} {
				pending := o
				pending.Busy, pending.PendingOperation = true, tc.op
				card := overviewNetworkCard(pending, width)
				if len(card.Lines) != len(before.Lines) || len(card.Targets) != 0 {
					t.Fatalf("%s/%d: %s resized the card or left live controls", language, width, tc.op)
				}
				for _, y := range []int{3, 5, 7} {
					line := ansi.Strip(card.Lines[y])
					if strings.Contains(line, o.Locale.T("dashboard.network.off")) {
						t.Fatalf("%s/%d: %s exposed settled status: %q", language, width, tc.op, line)
					}
					if y == 3+2*rowIndex && !strings.Contains(line, o.Locale.T("dashboard.network.updating")) {
						t.Fatalf("%s/%d: %s omitted its transition status: %q", language, width, tc.op, line)
					}
				}
			}
		}
	}
}

func TestBusyNetworkKeepsConfigGearsAndRowGeometry(t *testing.T) {
	o := View{Locale: i18n.New(i18n.English), Icons: widget.NerdIcons, Snapshot: hostTUNSnapshot()}
	o.Snapshot.Service = service.Status{Active: true, State: "active"}
	o.Snapshot.TerminalProxy.State = "off"
	o.Snapshot.Capabilities.SystemProxy.Supported = true
	o.Snapshot.SystemProxy = app.SystemProxyStatus{State: "off", CanEnable: true}
	o.Snapshot.TUNActual = new(false)

	const width = 66
	idle := overviewNetworkCard(o, width)
	busy := o
	busy.Busy = true
	locked := overviewNetworkCard(busy, width)
	if len(locked.Lines) != len(idle.Lines) {
		t.Fatalf("busy network card changed height: idle=%d busy=%d", len(idle.Lines), len(locked.Lines))
	}

	gear := o.Icons.Glyph(widget.IconAdjust)
	if got := strings.Count(ansi.Strip(strings.Join(locked.Lines, "\n")), gear); got != 3 {
		t.Fatalf("busy network card rendered %d config gears, want 3:\n%s", got, ansi.Strip(strings.Join(locked.Lines, "\n")))
	}
	for _, row := range []struct {
		detail, toggle string
	}{
		{"network.terminalDetails", "terminal.toggle"},
		{"network.systemDetails", "system.toggle"},
		{"network.tunDetails", "tun.toggle"},
	} {
		idleDetail := findTarget(t, idle.Targets, row.detail)
		if hasAction(locked.Targets, row.detail) || hasAction(locked.Targets, row.toggle) {
			t.Fatalf("busy network card left %s or %s clickable: %+v", row.detail, row.toggle, locked.Targets)
		}
		line := ansi.Strip(locked.Lines[idleDetail.Y])
		if got := labelColumn(t, line, gear); got != idleDetail.X {
			t.Fatalf("busy %s gear moved from x=%d to x=%d: %q", row.detail, idleDetail.X, got, line)
		}
	}
}

func TestNarrowNetworkCardKeepsTUNSummaryReadable(t *testing.T) {
	actual := false
	for _, tc := range []struct{ lang, notApplied, onNextStart string }{
		{i18n.English, "Not applied", "On at start"},
		{i18n.Chinese, "未生效", "启动时开启"},
	} {
		o := View{Locale: i18n.New(tc.lang), Snapshot: hostTUNSnapshot()}
		o.Snapshot.TerminalProxy.State = "pending"
		o.Snapshot.TUN = true
		for _, state := range []struct {
			service, apiError, label string
			actual                   *bool
		}{
			{"active", "", tc.notApplied, &actual},
			{"active", "proxies unavailable", tc.notApplied, &actual},
			{"active", "", o.Locale.T("dashboard.status.unknown"), nil},
			{"inactive", "", tc.onNextStart, nil},
		} {
			o.Snapshot.Service = service.Status{Active: state.service == "active", State: state.service}
			o.Snapshot.APIError, o.Snapshot.TUNActual = state.apiError, state.actual
			// The 40-column PTY gives this card 36 cells, shared with the terminal proxy.
			card := overviewNetworkCard(o, 36)
			shown := ansi.Strip(strings.Join(card.Lines, "\n"))
			if !strings.Contains(shown, o.Locale.T("dashboard.network.tun")) || strings.Contains(shown, state.label) {
				t.Fatalf("TUN status text remained on a narrow %s terminal:\n%s", tc.lang, shown)
			}
		}
	}
}

func TestNetworkStoppedKeepsSeparateObservationsAndNoFalseSwitches(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := View{Snapshot: hostTUNSnapshot(), Locale: i18n.New(lang)}
		o.Snapshot.Capabilities.SystemProxy.Supported = true
		o.Snapshot.SystemProxy = app.SystemProxyStatus{State: "off"}
		o.Snapshot.TerminalProxy.State = "off"
		o.Snapshot.TUN = true
		tr := o.Locale.T
		c := overviewNetworkCard(o, 70)
		text := ansi.Strip(strings.Join(c.Lines, "\n"))
		if strings.Count(text, tr("runtime.status.stopped")) != 1 || strings.Contains(text, tr("dashboard.network.off")) || strings.Contains(text, tr("tun.onNextStart")) || !hasAction(c.Targets, "terminal.toggle") || hasAction(c.Targets, "system.toggle") || !hasAction(c.Targets, "tun.toggle") {
			t.Fatalf("stopped core lost independent settings:\n%s", text)
		}
		o.Snapshot.SystemProxy = app.SystemProxyStatus{State: "on", CanDisable: true}
		if hit := findTarget(t, overviewNetworkCard(o, 70).Targets, "system.toggle"); !hit.Switch {
			t.Fatal("an owned desktop can still be restored after stop")
		}
		o.StateUnavailable = true
		c = overviewNetworkCard(o, 70)
		if len(c.Targets) > 0 || strings.Contains(ansi.Strip(strings.Join(c.Lines, "\n")), tr("runtime.status.stopped")) {
			t.Fatal("an unreadable snapshot retained stale status or controls")
		}
	}
}

func TestStandaloneNetworkCardFitsContentsAndKeepsVisualFocusOrder(t *testing.T) {
	actual := false
	for _, locale := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{16, 29, 46, 76} {
			o := View{Snapshot: hostTUNSnapshot(), Locale: i18n.New(locale)}
			o.Snapshot.Service = service.Status{Active: true, State: "active"}
			terminal := &o.Snapshot.TerminalProxy
			terminal.State = "off"
			o.Snapshot.TUNActual = &actual
			for _, state := range []string{"unsupported", "pending", "conflict", "error", "on", "disabling"} {
				terminal.State, terminal.Pending, terminal.ActivationCommand = state, true, "source shell-hook"
				for _, tun := range []bool{false, true} {
					o.Snapshot.Capabilities.TUN.Supported, o.Snapshot.TUN, o.Snapshot.TUNError = tun, !actual, strings.Repeat("verbose diagnostic ", 100)
					card := overviewNetworkCard(o, width)
					view := ansi.Strip(strings.Join(card.Lines, "\n"))
					assertCanvas(t, view, width, len(card.Lines))
					assertRegions(t, card.Targets, width, len(card.Lines))
					if strings.TrimSpace(ansi.Strip(card.Lines[len(card.Lines)-2])) == "" || strings.Contains(view, "verbose diagnostic") {
						t.Fatalf("unexpected padding or diagnostic in the standalone card: width=%d state=%s", width, state)
					}
					if hasAction(card.Targets, "terminal.activation") || strings.Contains(view, "shell-hook") {
						t.Fatal("activation command must stay inside settings")
					}
					for i, h := range card.Targets {
						if i > 0 && (h.Y < card.Targets[i-1].Y || h.Y == card.Targets[i-1].Y && h.X <= card.Targets[i-1].X) {
							t.Fatalf("tab order disagrees with the visible order at width %d: %+v", width, card.Targets)
						}
						o.Focus = h.ID
						if !slices.Equal(card.Targets, overviewNetworkCard(o, width).Targets) {
							t.Fatal("focus changed switch geometry")
						}
					}
				}
			}
		}
	}
}

func TestNetworkTerminalShowsExitTimingUntilShellAcknowledges(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		o := View{Snapshot: hostTUNSnapshot(), Locale: i18n.New(language)}
		o.Snapshot.Service.Active, o.Snapshot.Service.State, o.Snapshot.TerminalPort = true, "active", 7897
		for _, tc := range []struct {
			state            string
			desired, applied bool
			label            string
		}{
			{"enabling", true, false, "dashboard.network.enabling"},
			{"syncing", true, false, "dashboard.network.syncing"},
			{"on", true, true, "dashboard.network.on"},
			{"disabling", false, true, "dashboard.network.disabling"},
			{"off", false, false, "dashboard.network.off"},
		} {
			terminal := &o.Snapshot.TerminalProxy
			terminal.State, terminal.Desired, terminal.Applied = tc.state, tc.desired, tc.applied
			sw := o.network().TerminalStatus().Toggle
			card := overviewNetworkCard(o, 80)
			hit := findTarget(t, card.Targets, "terminal.toggle")
			line := ansi.Strip(card.Lines[hit.Y])
			if !hit.Switch || strings.Contains(ansi.Strip(card.Lines[hit.Y]), o.Locale.T("dashboard.network.undo")) {
				t.Errorf("wrong control for %s: %s", tc.state, card.Lines[hit.Y])
			}
			switching := tc.state == "enabling" || tc.state == "syncing" || tc.state == "disabling"
			if want, ok := sw.Intent(); !ok || want == tc.desired || switching != strings.Contains(line, o.Locale.T(tc.label)) {
				t.Errorf("%s: incorrect switch row %q for saved choice %t", tc.state, line, tc.desired)
			}
			if strings.Contains(line, "◌ ") {
				t.Errorf("%s: transient marker leaked into the row %q", tc.state, line)
			}
		}
	}
}

func TestNetworkActivationKeepsOneReversibleSwitch(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		o := View{Locale: i18n.New(lang), Snapshot: hostTUNSnapshot()}
		o.Snapshot.Service = service.Status{Active: true, State: "active"}
		terminal := &o.Snapshot.TerminalProxy
		terminal.State, terminal.Desired, terminal.Pending, terminal.ActivationCommand = "pending", true, true, "source /private/hook"
		for _, width := range []int{36, 44, 46, 66, 100} {
			c := overviewNetworkCard(o, width)
			hit := findTarget(t, c.Targets, "terminal.toggle")
			line := ansi.Strip(c.Lines[hit.Y])
			sw, _ := o.Switch(hit.ID)
			next, ok := sw.Intent()
			if !hit.Switch || !ok || next ||
				hasAction(c.Targets, "terminal.activation") || strings.Contains(line, "/private/") ||
				strings.Contains(line, o.Locale.T("dashboard.network.undo")) {
				t.Fatalf("%s/%d: pending request should have one reversible switch:\n%s", lang, width, line)
			}
		}
	}
}

func TestOverviewUndoRestoresTheOriginalShellRow(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		for _, tc := range []struct{ original, undo string }{{"on", "enabling"}, {"off", "disabling"}} {
			o := View{Snapshot: hostTUNSnapshot(), Locale: i18n.New(lang)}
			o.Snapshot.Service.Active = true
			term := &o.Snapshot.TerminalProxy
			term.State, term.Desired, term.Applied = tc.original, tc.original == "on", tc.original == "on"
			before := overviewNetworkCard(o, 36)
			hit := findTarget(t, before.Targets, "terminal.toggle")
			term.State, term.RevisionOnly = tc.undo, true
			after := overviewNetworkCard(o, 36)
			if next := findTarget(t, after.Targets, hit.ID); next != hit || after.Lines[next.Y] != before.Lines[hit.Y] || o.network().TerminalStatus().Waiting {
				t.Fatalf("%s: reversing a pending request should restore the %s label, style and switch", lang, tc.original)
			}
		}
	}
}

func TestNetworkSwitchCanReversePendingShellRequest(t *testing.T) {
	o := View{Snapshot: hostTUNSnapshot()}
	o.Snapshot.Service.Active = true
	terminal := &o.Snapshot.TerminalProxy
	terminal.State, terminal.Applied = "disabling", true
	card := overviewNetworkCard(o, 46)
	if !hasAction(card.Targets, "terminal.toggle") || o.network().TerminalStatus().Toggle.On {
		t.Fatal("a pending off request must allow the user to request on again")
	}
	terminal.State, terminal.Applied, terminal.Pending, terminal.ActivationCommand = "off", false, true, "source shell-hook"
	if hasAction(overviewNetworkCard(o, 46).Targets, "terminal.activation") {
		t.Fatal("an off request waiting in a shell ticket must not offer first-time activation")
	}
}
