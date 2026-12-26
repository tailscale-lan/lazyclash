package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type coreToggleTestBackend struct {
	*fakeBackend
	reads   int
	observe func(int) (app.Snapshot, error)
}

func (b *coreToggleTestBackend) Snapshot(context.Context) (app.Snapshot, error) {
	b.reads++
	if b.observe != nil {
		return b.observe(b.reads)
	}
	return b.snapshot, b.snapshotErr
}
func coreToggleTestModel(t *testing.T, active bool) (Model, *coreToggleTestBackend) {
	t.Helper()
	state := "inactive"
	if active {
		state = "active"
	}
	b := &coreToggleTestBackend{fakeBackend: &fakeBackend{snapshot: app.Snapshot{
		Installed: true, ConfigReady: true, HasRun: true, Version: "v1.19.33", RunningVersion: "v1.19.33",
		Service: service.Status{Active: active, State: state, PID: 42}, ServiceObservedAt: time.Now(),
		Capabilities: app.Capabilities{Scope: "user", Runtime: app.Capability{Supported: true}},
		Desired:      app.DesiredState{Known: true, Running: active},
	}}}
	m := ready(b.fakeBackend)
	m.backend = b
	m.page, m.focus, m.width, m.height = "overview", "core.toggle", 160, 45
	m.layout()
	return m, b
}
func coreSwitchPhase(o dashboardOptions) string {
	s, _ := corestatus.Control(o.Snapshot, o.Locale, o.CoreAction, o.Busy, o.StateUnavailable)
	switch {
	case s.Toggle.Pending:
		return "pending"
	case !s.Toggle.Enabled():
		return "disabled"
	case s.Toggle.On:
		return "on"
	default:
		return "off"
	}
}

func TestOverviewCoreIconActionHints(t *testing.T) {
	for _, tc := range []struct {
		active           bool
		icon, tip, color string
	}{
		{false, "\U000f040a", "dashboard.action.start", theme.Success},
		{true, "\U000f04db", "dashboard.action.stop", theme.ButtonDangerForeground},
	} {
		for _, keyboard := range []bool{false, true} {
			t.Run(fmt.Sprintf("active=%t/keyboard=%t", tc.active, keyboard), func(t *testing.T) {
				m, _ := coreToggleTestModel(t, tc.active)
				defer m.stopRuntime()
				m.colorProfile, m.noColor, m.theme = colorprofile.TrueColor, false, prefs.ThemeDark
				m.iconOverride, m.focus = prefs.IconsNerd, "core.manage"
				m.layout()
				hit := findTarget(t, m, "core.toggle")
				face := func() string {
					row := strings.Split(m.screen, "\n")[hit.Y]
					return strings.TrimSpace(ansi.Strip(ansi.Cut(row, hit.X, hit.X+hit.W)))
				}
				if hit.W < 3 || face() != tc.icon {
					t.Fatalf("expected a padded icon button, got %q at %+v", face(), hit)
				}
				iconX := hit.X + hit.W - 2
				expectThemeColor(t, "idle core action", themeViewCells(m).CellAt(iconX, hit.Y).Style.Fg, theme.Muted)
				if keyboard {
					m, _ = update(m, special(tea.KeyTab))
					m = finishFocusTooltip(t, m)
				} else {
					m, _ = update(m, tea.MouseMotionMsg{X: hit.X + hit.W - 1, Y: hit.Y})
					m, _ = update(m, m.tooltip.generation)
				}
				if m.tooltip.open != hit.ID || !strings.Contains(ansi.Strip(m.screen), m.tr(tc.tip)) || !strings.Contains(face(), tc.icon) {
					t.Fatalf("missing %q on %s, tooltip=%q", m.tr(tc.tip), face(), m.tooltip.open)
				}
				highlight := themeViewCells(m).CellAt(iconX, hit.Y).Style
				expectThemeColor(t, "highlighted core action", highlight.Fg, tc.color)
				expectThemeColor(t, "core action surface", highlight.Bg, theme.Panel)
				if keyboard {
					m, _ = update(m, special(tea.KeyEnter))
				} else {
					m, _ = click(m, hit)
				}
				if !m.busy || m.tooltip.open != "" || hasAction(m.targets, hit.ID) || face() != strings.TrimSpace(m.spinner.View()) {
					t.Fatalf("expected only a progress indicator after activation, got %q", face())
				}
			})
		}
	}
}

func TestOverviewCoreToggleStartsAndStopsOnlyAfterObservedCompletion(t *testing.T) {
	for _, active := range []bool{false, true} {
		for _, activation := range []tea.KeyPressMsg{special(tea.KeyEnter), {Code: ' ', Text: " "}} {
			t.Run(fmt.Sprintf("active=%t/key=%s", active, activation.String()), func(t *testing.T) {
				m, b := coreToggleTestModel(t, active)
				defer m.stopRuntime()
				before := m.snapshot.Service
				action := "start"
				want := "on"
				if active {
					action, want = "stop", "off"
				}
				calls := 0
				b.control = func(_ context.Context, got string) error {
					calls++
					if b.reads < 1 || got != action {
						t.Fatalf("operation did not preflight real state: reads=%d action=%s", b.reads, got)
					}
					b.snapshot.Service.Active = !active
					b.snapshot.Service.State = "active"
					if active {
						b.snapshot.Service.State = "inactive"
						b.snapshot.Service.PID = 0
					}
					b.snapshot.Desired.Running = !active
					b.snapshot.ServiceObservedAt = time.Now()
					return nil
				}
				m, cmd := update(m, activation)
				if cmd == nil || calls != 0 || b.reads != 0 || !m.busy || m.snapshot.Service != before || coreSwitchPhase(m.navigationOptions()) != "pending" {
					t.Fatal("activation ran inline or optimistically confirmed state")
				}
				for _, repeat := range []tea.KeyPressMsg{special(tea.KeyEnter), {Code: ' ', Text: " "}} {
					operationID := m.id
					next, _ := update(m, repeat)
					m = next
					if m.id != operationID || calls != 0 || b.reads != 0 || !m.busy {
						t.Fatal("pending control accepted duplicate submission")
					}
				}
				result := actionCmd(t, cmd)()
				if calls != 1 || b.reads != 2 || m.snapshot.Service != before || coreSwitchPhase(m.navigationOptions()) != "pending" {
					t.Fatalf("observation bypassed async delivery: calls=%d reads=%d", calls, b.reads)
				}
				m, _ = update(m, result)
				if m.busy || coreSwitchPhase(m.navigationOptions()) != want || m.snapshot.Service != b.snapshot.Service {
					t.Fatal("toggle did not adopt confirmed actual state")
				}
				// A held activation key must not reverse a just-completed operation.
				repeat := activation
				repeat.IsRepeat = true
				operationID := m.id
				m, _ = update(m, repeat)
				if m.id != operationID || m.busy || calls != 1 {
					t.Fatal("key repeat reversed the confirmed state")
				}
			})
		}
	}
}

func TestOverviewCoreToggleRechecksExternalChangesBeforeControl(t *testing.T) {
	for _, tc := range []struct {
		name, state string
		active      bool
		want        string
	}{
		{"already started externally", "active", true, "on"},
		{"external transition", "activating", false, "pending"},
		{"unknown observation", "unknown", false, "disabled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b := coreToggleTestModel(t, false)
			defer m.stopRuntime()
			calls := 0
			b.control = func(context.Context, string) error { calls++; return nil }
			b.snapshot.Service = service.Status{State: tc.state, Active: tc.active, PID: 43}
			b.snapshot.ServiceObservedAt = time.Now()
			cmd := m.activate("core.toggle")
			if cmd == nil {
				t.Fatal("initial known stopped observation did not create command")
			}
			m, _ = update(m, actionCmd(t, cmd)())
			if calls != 0 || m.busy || coreSwitchPhase(m.navigationOptions()) != tc.want {
				t.Fatalf("preflight inverted or blindly changed external state: calls=%d state=%s", calls, coreSwitchPhase(m.navigationOptions()))
			}
		})
	}
}

func TestOverviewCoreToggleFailureRereadsActualState(t *testing.T) {
	for _, active := range []bool{false, true} {
		t.Run(fmt.Sprintf("active=%t", active), func(t *testing.T) {
			m, b := coreToggleTestModel(t, active)
			defer m.stopRuntime()
			calls := 0
			b.control = func(context.Context, string) error {
				calls++
				if !active {
					b.snapshot.Service.State = "failed"
					b.snapshot.Service.Result = "exit-code"
					b.snapshot.Service.ExitCode = 1
					b.snapshot.Service.PID = 0
				}
				b.snapshot.ServiceObservedAt = time.Now()
				return errors.New("fixture lifecycle failure")
			}
			cmd := m.activate("core.toggle")
			m, _ = update(m, actionCmd(t, cmd)())
			want := "off"
			if active {
				want = "on"
			}
			if calls != 1 || b.reads != 2 || m.busy || m.failure == "" || coreSwitchPhase(m.navigationOptions()) != want {
				t.Fatalf("failure did not report refreshed real state: calls=%d reads=%d state=%s failure=%q", calls, b.reads, coreSwitchPhase(m.navigationOptions()), m.failure)
			}
		})
	}
}

func TestOverviewCoreToggleFailedObservationNeverClaimsSuccess(t *testing.T) {
	m, b := coreToggleTestModel(t, false)
	defer m.stopRuntime()
	b.control = func(context.Context, string) error {
		b.snapshotErr = errors.New("status unavailable after start")
		return nil
	}
	cmd := m.activate("core.toggle")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.busy || m.failure == "" || coreSwitchPhase(m.navigationOptions()) == "on" || coreSwitchPhase(m.navigationOptions()) == "off" {
		t.Fatal("failed postread was presented as confirmed state")
	}
	if next := m.activate("core.toggle"); next != nil {
		t.Fatal("unknown state allowed blind toggle")
	}
}

func TestOverviewCoreToggleReadFailureRejectsControl(t *testing.T) {
	m, b := coreToggleTestModel(t, false)
	defer m.stopRuntime()
	calls := 0
	b.control = func(context.Context, string) error { calls++; return nil }
	b.snapshotErr = errors.New("fixture preflight unavailable")
	cmd := m.activate("core.toggle")
	m, _ = update(m, actionCmd(t, cmd)())
	if calls != 0 || m.failure == "" || m.busy {
		t.Fatal("failed preflight still changed the service")
	}
}

func TestOverviewCoreToggleExternalStatusAndLateSnapshotsKeepOrdering(t *testing.T) {
	m, _ := coreToggleTestModel(t, false)
	defer m.stopRuntime()
	base := time.Now().Add(-time.Minute)
	m.snapshot.ServiceObservedAt = base
	generation := m.statusGeneration
	cmd := m.activate("core.toggle")
	if cmd == nil || coreSwitchPhase(m.navigationOptions()) != "pending" {
		t.Fatal("start did not become pending")
	}
	actionID := m.id
	stale := m.snapshot
	stale.Service = service.Status{Active: true, State: "active", PID: 100}
	stale.ServiceObservedAt = base.Add(time.Second)
	m, _ = update(m, resultMsg{id: actionID - 1, snapshot: stale, hasSnapshot: true})
	m, _ = update(m, coreStatusMsg{generation: generation, snapshot: stale})
	if !m.busy || m.snapshot.Service.Active || coreSwitchPhase(m.navigationOptions()) != "pending" {
		t.Fatal("old job/status result overwrote pending toggle")
	}
	observed := base.Add(20 * time.Second)
	current := service.Status{State: "active", Active: true, PID: 101, StartedAt: observed.Add(-10 * time.Second)}
	m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeStatus, Instance: 1, ObservedAt: observed, Snapshot: app.RuntimeSnapshot{State: "ready", Service: current, RunningVersion: "v1.19.33"}})
	if coreSwitchPhase(m.navigationOptions()) != "pending" {
		t.Fatal("heartbeat bypassed pending operation confirmation")
	}
	old := m.snapshot
	old.Service = service.Status{State: "inactive"}
	old.ServiceObservedAt = base.Add(10 * time.Second)
	m, _ = update(m, resultMsg{id: actionID, snapshot: old, hasSnapshot: true, actionSucceeded: true})
	if m.busy || m.snapshot.Service != current || coreSwitchPhase(m.navigationOptions()) != "on" {
		t.Fatal("late postread overwrote newer external service observation")
	}
	m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeStatus, Instance: 2, ObservedAt: observed.Add(time.Second), Snapshot: app.RuntimeSnapshot{State: "stopped", Service: service.Status{State: "inactive"}}})
	if coreSwitchPhase(m.navigationOptions()) != "off" {
		t.Fatal("external stop did not synchronize toggle")
	}
	m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeStatus, Instance: 1, ObservedAt: observed.Add(2 * time.Second), Snapshot: app.RuntimeSnapshot{State: "ready", Service: current}})
	if coreSwitchPhase(m.navigationOptions()) != "off" {
		t.Fatal("old instance restarted current toggle")
	}
}

func TestOverviewCoreSwitchRejectsHeartbeatSampledBeforeConfirmedSnapshot(t *testing.T) {
	m, _ := coreToggleTestModel(t, true)
	defer m.stopRuntime()
	confirmed := m.snapshot
	confirmed.ServiceObservedAt = time.Now().Add(-time.Minute)
	m.adoptSnapshot(confirmed)

	stopped := app.RuntimeEvent{Source: app.RuntimeStatus, Instance: 1, ObservedAt: confirmed.ServiceObservedAt.Add(-time.Second),
		Snapshot: app.RuntimeSnapshot{State: "stopped", Service: service.Status{State: "inactive"}}}
	deliver := func(event app.RuntimeEvent) tea.Cmd {
		return m.acceptRuntime(runtimeResultMsg{generation: m.runtime.generation, events: []app.RuntimeEvent{event}})
	}
	if deliver(stopped) == nil || m.snapshot.Service != confirmed.Service || coreSwitchPhase(m.navigationOptions()) != "on" {
		t.Fatal("late heartbeat displaced the confirmed running state or interrupted the listener")
	}
	stopped.ObservedAt = confirmed.ServiceObservedAt.Add(time.Second)
	if deliver(stopped) == nil || coreSwitchPhase(m.navigationOptions()) != "off" {
		t.Fatal("listener did not accept the subsequent observed stop")
	}
}

func TestOverviewCoreToggleCardHasStableCompactLayoutAcrossLifecycle(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{4, 10, 20, 40, 72, 100} {
			t.Run(fmt.Sprintf("%s/%d", language, width), func(t *testing.T) {
				o := dashboardOptions{Locale: i18n.New(language), Now: time.Now(), Snapshot: app.Snapshot{Installed: true, Version: "v1.19.33", RunningVersion: "v1.19.33", Service: service.Status{State: "active", Active: true, PID: 10, StartedAt: time.Now().Add(-time.Hour)}}}
				height := -1
				for _, tc := range []struct {
					state, action string
					active        bool
				}{
					{"active", "", true}, {"inactive", "", false}, {"activating", "", false}, {"deactivating", "", true}, {"reloading", "", true}, {"active", "restart", true},
				} {
					o.Snapshot.Service.State, o.Snapshot.Service.Active = tc.state, tc.active
					o.CoreAction = tc.action
					o.Busy = tc.action != ""
					card := overviewFrame(o).Card("overview.card.dashboard.control.core", width)
					assertCanvas(t, strings.Join(card.Lines, "\n"), width, len(card.Lines))
					assertRegions(t, card.Targets, width, len(card.Lines))
					for _, removed := range []string{"core.start", "core.stop", "core.restart", "card.logs"} {
						if hasAction(card.Targets, removed) {
							t.Fatal("old action survived", removed)
						}
					}
					if width >= 40 {
						if height < 0 {
							height = len(card.Lines)
						}
						if len(card.Lines) != height {
							t.Fatalf("lifecycle changed card height: %s/%s h=%d want %d", tc.state, tc.action, len(card.Lines), height)
						}
					}
				}
			})
		}
	}
}

func TestOverviewCoreToggleUnknownUnavailableAndTransitionsStayInert(t *testing.T) {
	for _, tc := range []struct {
		name, state               string
		active, unsupported, busy bool
		problem                   string
	}{
		{name: "unknown", state: "unknown"},
		{name: "inconsistent active flag", state: "active"},
		{name: "unavailable", state: "active", active: true, problem: "fixture manager unreadable"},
		{name: "unsupported", state: "active", active: true, unsupported: true},
		{name: "starting", state: "activating"},
		{name: "stopping", state: "deactivating", active: true},
		{name: "restarting", state: "reloading", active: true},
		{name: "another action busy", state: "active", active: true, busy: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b := coreToggleTestModel(t, tc.active)
			defer m.stopRuntime()
			m.snapshot.Service.State, m.snapshot.Service.Active = tc.state, tc.active
			m.snapshot.ServiceError = tc.problem
			m.snapshot.Capabilities.Runtime.Supported = !tc.unsupported
			m.busy = tc.busy
			m.focus = "core.toggle"
			m.layout()
			if hasAction(m.targets, "core.toggle") {
				t.Fatal("nonactionable observation exposed a switch target")
			}
			calls := 0
			b.control = func(context.Context, string) error { calls++; return nil }
			id := m.id
			if cmd := m.activate("core.toggle"); cmd != nil {
				t.Fatal("inert mouse action created service operation")
			}
			for _, input := range []tea.KeyPressMsg{special(tea.KeyEnter), {Code: ' ', Text: " "}} {
				m, _ = update(m, input)
				if calls != 0 || b.reads != 0 || m.id != id {
					t.Fatal("inert state accepted service operation")
				}
			}
		})
	}
}

func TestOverviewCoreUptimeKeepsActionInPlace(t *testing.T) {
	now := time.Date(2026, time.November, 15, 12, 0, 0, 0, time.UTC)
	for _, language := range []string{i18n.English, i18n.Chinese} {
		// Include narrow cards where translated headings or the clock wrap.
		for _, width := range []int{5, 8, 10, 20, 22, 23, 24, 25, 30, 33, 34, 40} {
			t.Run(fmt.Sprintf("%s/%d", language, width), func(t *testing.T) {
				o := dashboardOptions{Locale: i18n.New(language), Now: now, Snapshot: app.Snapshot{
					Installed: true, Version: "v1.19.33", RunningVersion: "v1.19.33",
					Service: service.Status{State: "active", Active: true, PID: 10},
				}}
				height, row := -1, -1
				longest := time.Duration(1<<63 - 1)
				for _, elapsed := range []time.Duration{time.Second, 3 * time.Minute, 7 * time.Hour, 23*time.Hour + 59*time.Minute, 365 * 24 * time.Hour, longest} {
					for _, phase := range []string{"on", "pending", "off"} {
						o.Snapshot.Service.StartedAt = now.Add(-elapsed)
						o.Snapshot.Service.State, o.Snapshot.Service.Active = "active", true
						o.CoreAction, o.Busy = "", false
						switch phase {
						case "pending":
							o.CoreAction, o.Busy = "stop", true
						case "off":
							o.Snapshot.Service.State, o.Snapshot.Service.Active = "inactive", false
						}
						card := overviewFrame(o).Card("overview.card.dashboard.control.core", width)
						assertCanvas(t, strings.Join(card.Lines, "\n"), width, len(card.Lines))
						assertRegions(t, card.Targets, width, len(card.Lines))
						if height < 0 {
							height = len(card.Lines)
						}
						if width >= 30 && len(card.Lines) != height {
							t.Fatalf("%s/%s changed the card height: %d, want %d", elapsed, phase, len(card.Lines), height)
						}
						if phase != "pending" {
							if !hasAction(card.Targets, "core.toggle") {
								t.Fatal("confirmed service status lost its switch")
							}
							hit := findTarget(t, Model{targets: card.Targets}, "core.toggle")
							if row < 0 {
								row = hit.Y
							}
							if hit.X+hit.W != width-2 || width >= 24 && hit.Y != row {
								t.Fatalf("uptime moved the action: %+v, want right=%d y=%d", hit, width-2, row)
							}
						}
						if phase == "on" && width >= 30 && !strings.Contains(strings.Join(card.Lines, "\n"), corestatus.FormatUptime(elapsed)) {
							t.Fatalf("uptime was dropped or truncated: %s", elapsed)
						}
					}
				}
			})
		}
	}
}
