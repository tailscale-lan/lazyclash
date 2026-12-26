package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestCoreManagementCardShowsMaintenanceActions(t *testing.T) {
	const inset = 2
	for _, language := range []string{i18n.English, i18n.Chinese} {
		o := dashboardOptions{Locale: i18n.New(language), Height: 45, Snapshot: settingsTestSnapshot(), PlainButtons: true}
		o.Snapshot.Capabilities.Scope = "user"
		o.Snapshot.Service.State, o.Snapshot.Service.Active = "active", true
		tr := o.Locale.T
		for _, width := range []int{44, 56, 68} {
			card := settings.Core(o.settingsView(), width)
			var rows []string
			for _, line := range card.Lines {
				if fields := strings.Fields(ansi.Strip(line)); len(fields) > 0 {
					rows = append(rows, strings.Join(fields, " "))
				}
			}
			want := []string{tr("settings.core")}
			want = append(want,
				tr("settings.coreVersion")+" Mihomo "+o.Snapshot.Version+" ❯",
				tr("settings.coreManager")+" "+tr("dashboard.setup.userManager", "systemd"),
				tr("settings.autostart")+" ██░░",
				tr("settings.coreStatus")+" ● "+tr("dashboard.status.running")+" ["+tr("dashboard.action.restart")+"]",
			)
			if !slices.Equal(rows, want) {
				t.Fatalf("%s/%d: unexpected maintenance rows: %q", language, width, rows)
			}
			link := findTarget(t, Model{targets: card.Targets}, "install")
			if link.X != 0 || link.W != width || link.H != 1 {
				t.Fatalf("%s/%d: version link is not a full row: %+v", language, width, link)
			}
			restart := findTarget(t, Model{targets: card.Targets}, "restart")
			face := ansi.Strip(ansi.Cut(card.Lines[restart.Y], restart.X, restart.X+restart.W))
			if restart.X+restart.W != width-inset || !strings.Contains(face, tr("dashboard.action.restart")) {
				t.Fatalf("%s/%d: restart target misses its trailing button: %q", language, width, face)
			}
		}

		o.Snapshot.Service.Linger = false
		o.Snapshot.Service.Enabled, o.Snapshot.Service.EnableState = true, "enabled"
		o.Snapshot.GeoRestartPending = true
		for _, known := range []bool{true, false} {
			o.Snapshot.Service.LingerKnown = known
			card := settings.Core(o.settingsView(), 120)
			toggle := findTarget(t, Model{targets: card.Targets}, settings.AutostartID)
			hint := "dashboard.settings.lingerLogin"
			if !known {
				hint = "dashboard.settings.lingerUnknown"
			}
			if !strings.Contains(ansi.Strip(card.Lines[toggle.Y+1]), tr(hint)) {
				t.Fatalf("%s: missing %s under autostart", language, hint)
			}
		}
		o.Snapshot.Capabilities.Scope = "system"
		o.Snapshot.Service.Enabled, o.Snapshot.Service.EnableState = false, "disabled"
		o.Snapshot.Desired.Known, o.Snapshot.Desired.Autostart = true, true
		card := settings.Core(o.settingsView(), 120)
		toggle := findTarget(t, Model{targets: card.Targets}, settings.AutostartID)
		if !strings.Contains(ansi.Strip(card.Lines[toggle.Y+1]), tr("diagnostic.snapshot.autostartDrift")) {
			t.Fatalf("%s: missing drift guidance under autostart", language)
		}
		o.Snapshot.Service.EnableState = "unknown"
		if strings.Contains(ansi.Strip(strings.Join(settings.Core(o.settingsView(), 120).Lines, "\n")), tr("diagnostic.snapshot.autostartDrift")) {
			t.Fatalf("%s: reported autostart drift without an observed enable state", language)
		}
		restart := findTarget(t, Model{targets: card.Targets}, "restart")
		if !strings.Contains(ansi.Strip(strings.Join(card.Lines, "\n")), tr("dashboard.setup.systemManager", "systemd")) ||
			!strings.Contains(ansi.Strip(card.Lines[restart.Y+1]), tr("settings.geoRestart")) ||
			strings.Contains(ansi.Strip(strings.Join(card.Lines, "\n")), tr("dashboard.settings.lingerUnknown")) {
			t.Fatalf("%s: unexpected system service controls or guidance", language)
		}
	}
}

func TestBuiltinSettingsShowReadOnlyAutostart(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		s := settingsTestSnapshot()
		s.Capabilities.Backend, s.Capabilities.Scope = service.BuiltinBackend, "user"
		s.Capabilities.Autostart = app.Capability{}
		s.Service.LingerKnown = false
		m := ready(&fakeBackend{snapshot: s})
		m.page, m.locale = "settings", i18n.New(language)
		card := settings.Core(m.navigationOptions().settingsView(), 80)
		body := ansi.Strip(strings.Join(card.Lines, "\n"))
		for _, field := range []string{m.tr("dashboard.setup.userManager", m.tr("runtime.backend.builtin")), m.tr("settings.autostart"), m.tr("dashboard.status.unsupported")} {
			if !strings.Contains(body, field) {
				t.Errorf("%s: missing %q in %s", language, field, body)
			}
		}
		if strings.Contains(body, "systemd") || strings.Contains(strings.ToLower(body), "linger") ||
			hasAction(card.Targets, settings.AutostartID) || m.activate(settings.AutostartID) != nil || m.busy {
			t.Fatalf("%s: builtin autostart exposed an action or systemd guidance: %s", language, body)
		}
	}
}

func TestCoreManagementCardUnavailableActions(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New(i18n.English), Snapshot: settingsTestSnapshot(), Busy: true}
	if len(settings.Core(o.settingsView(), 68).Targets) != 0 {
		t.Fatal("busy card exposes an actionable control")
	}
	o.Busy, o.Snapshot.Installed = false, false
	card := settings.Core(o.settingsView(), 36)
	if len(card.Targets) != 1 || card.Targets[0].ID != "install" {
		t.Fatal("only installation should be available in core management")
	}
	o.StateUnavailable = true
	if len(settings.Core(o.settingsView(), 36).Targets) != 0 || !hasAction(settings.Interface(o.settingsView(), 36).Targets, "network") {
		t.Fatal("unavailable core state must leave download settings available")
	}
}

func TestSettingsStartRechecksStateAndKeepsFocusInCoreManagement(t *testing.T) {
	for _, alreadyStarted := range []bool{false, true} {
		b := &fakeBackend{snapshot: settingsTestSnapshot()}
		m := ready(b)
		directionCleanup(t, &m)
		m.width, m.height = 40, 16
		m.navigate("settings")
		m.focusBodyControl("start")
		m.layout()
		var requests []string
		b.control = func(_ context.Context, action string) error {
			requests = append(requests, action)
			b.snapshot.Service.State, b.snapshot.Service.Active = "active", true
			return nil
		}
		m, cmd := clickTarget(t, m, "start")
		if alreadyStarted {
			b.snapshot.Service.State, b.snapshot.Service.Active = "active", true
		}
		m = finishProfileJob(t, m, cmd)
		if alreadyStarted && len(requests) != 0 || !alreadyStarted && !slices.Equal(requests, []string{"start"}) {
			t.Fatalf("already running=%v, service requests=%v", alreadyStarted, requests)
		}
		if m.focus != "install" || !m.targetVisible("install") || !m.targetVisible("restart") {
			t.Fatalf("focus=%s after start:\n%s", m.focus, ansi.Strip(m.screen))
		}
	}
}

func TestSettingsHighlightsRestartOnlyWhenGeoDataNeedsItAndRestartIsAvailable(t *testing.T) {
	const width = 80
	for _, tc := range []struct {
		name, state, dark, light string
		pending, busy, enabled   bool
	}{
		{"routine", "active", theme.ButtonSecondaryBackground, "#bbcddc", false, false, true},
		{"restart required", "active", theme.PrimaryButtonBackground, theme.MistBlue, true, false, true},
		{"busy", "active", theme.Raised, "#f8fafb", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := dashboardOptions{Locale: i18n.New(i18n.English), Snapshot: settingsTestSnapshot(), Busy: tc.busy}
			o.Snapshot.Service.State, o.Snapshot.GeoRestartPending = tc.state, tc.pending
			o.Snapshot.Service.Active = true
			card := settings.Core(o.settingsView(), width)
			body := strings.Join(card.Lines, "\n")
			if hasAction(card.Targets, "restart") != tc.enabled || strings.Contains(ansi.Strip(body), o.Locale.T("settings.geoRestart")) != tc.pending {
				t.Fatalf("restart action or pending hint changed: %s", ansi.Strip(body))
			}
			x, y := -1, -1
			for row, line := range card.Lines {
				plain := ansi.Strip(line)
				if start := strings.Index(plain, o.Locale.T("dashboard.action.restart")); start >= 0 {
					x, y = ansi.StringWidth(plain[:start]), row
					break
				}
			}
			if x < 0 {
				t.Fatal("restart button was not rendered")
			}
			for _, palette := range []struct {
				light bool
				want  string
			}{{false, tc.dark}, {true, tc.light}} {
				canvas := uv.NewScreenBuffer(width, len(card.Lines))
				uv.NewStyledString(theme.Adapt(body, colorprofile.TrueColor, palette.light)).Draw(canvas, canvas.Bounds())
				expectThemeColor(t, "restart face", canvas.CellAt(x, y).Style.Bg, palette.want)
			}
		})
	}
}

func TestUserAutostartRequiresKnownLingerOnlyWhenEnabling(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := settings.Options{Locale: i18n.New(lang), Snapshot: settingsTestSnapshot(), Tooltips: true}
		o.Snapshot.Capabilities.Scope = "user"
		for _, linger := range []bool{true, false} {
			o.Snapshot.Service.Linger = linger
			for _, known := range []bool{true, false} {
				o.Snapshot.Service.LingerKnown = known
				card := settings.Core(o, 120)
				body := ansi.Strip(strings.Join(card.Lines, "\n"))
				control, _ := o.Switch(settings.AutostartID)
				if _, ok := control.Intent(); ok != known || hasAction(card.Targets, settings.AutostartID) != known ||
					strings.Contains(body, o.Locale.T("dashboard.settings.lingerUnknown")) == known ||
					settings.NeedsLinger(o.Snapshot) != (known && !linger) {
					t.Fatalf("%s: inaccurate boot activation with linger=%v known=%v: %s", lang, linger, known, body)
				}
				if known {
					hit := findTarget(t, Model{targets: card.Targets}, settings.AutostartID)
					if !strings.Contains(ansi.Strip(card.Lines[hit.Y]), o.Locale.T("settings.autostart")) ||
						slices.ContainsFunc(card.Targets, func(target layout.Region) bool { return target.Tooltip.Owner == hit.ID }) {
						t.Fatalf("%s: unexpected boot help: %s", lang, body)
					}
				}
			}
		}
	}
}

func TestCoreManagementMatchesObservedState(t *testing.T) {
	for _, tc := range []struct {
		state, operation, label, action string
		active                          bool
	}{
		{"active", "", "running", "restart", true},
		{"inactive", "", "stopped", "start", false},
		{"failed", "", "failed", "start", false},
		{"activating", "", "starting", "", false},
		{"reloading", "", "reloading", "", true},
		{"deactivating", "", "stopping", "", true},
		{"active", "restart", "restarting", "", true},
		{"inactive", "start", "starting", "", false},
		{"active", "", "unknown", "", false},
	} {
		for _, lang := range []string{i18n.Chinese, i18n.English} {
			o := dashboardOptions{Locale: i18n.New(lang), Snapshot: settingsTestSnapshot(), CoreAction: tc.operation, Busy: tc.operation != ""}
			o.Snapshot.Service.State, o.Snapshot.Service.Active = tc.state, tc.active
			for _, width := range []int{24, 36, 68} {
				card := settings.Core(o.settingsView(), width)
				body := ansi.Strip(strings.Join(card.Lines, "\n"))
				if !strings.Contains(body, o.Locale.T("dashboard.status."+tc.label)) ||
					hasAction(card.Targets, "start") != (tc.action == "start") || hasAction(card.Targets, "restart") != (tc.action == "restart") {
					t.Fatalf("%s/%d: %+v: %s", lang, width, tc, body)
				}
				for _, line := range card.Lines {
					if ansi.StringWidth(line) != width {
						t.Fatalf("%s/%d: overflow: %q", lang, width, ansi.Strip(line))
					}
				}
			}
		}
	}
}

func TestSessionLifetimeNoteOnlyForRunningUserServiceWithoutLinger(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := settings.Options{Locale: i18n.New(lang), Snapshot: settingsTestSnapshot()}
		for _, tc := range []struct {
			scope                        string
			running, known, linger, show bool
		}{
			{"user", false, true, false, false},
			{"user", true, true, false, true},
			{"user", true, false, false, false},
			{"user", true, true, true, false},
			{"system", true, true, false, false},
		} {
			o.Snapshot.Capabilities.Scope = tc.scope
			s := &o.Snapshot.Service
			s.Active, s.LingerKnown, s.Linger = tc.running, tc.known, tc.linger
			s.State = "inactive"
			action := "start"
			if tc.running {
				s.State, action = "active", "restart"
			}
			card := settings.Core(o, 90)
			body := ansi.Strip(strings.Join(card.Lines, "\n"))
			if !hasAction(card.Targets, action) || strings.Contains(body, o.Locale.T("settings.sessionLifetime")) != tc.show {
				t.Fatalf("%s %+v: %s", lang, tc, body)
			}
		}
	}
}
