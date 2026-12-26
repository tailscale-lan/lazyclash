package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
)

func TestOverviewRuntimeControlsWaitForObservedState(t *testing.T) {
	for _, tc := range []struct{ name, id, action string }{
		{"toggle starts", "core.toggle", "start"},
		{"toggle stops", "core.toggle", "stop"},
		{"rule", "mode.rule", ""}, {"global", "mode.global", ""}, {"direct", "mode.direct", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &fakeBackend{snapshot: app.Snapshot{
				Installed: true, ConfigReady: true, HasRun: true,
				Service:        service.Status{Active: tc.action != "start", State: "active"},
				Mode:           app.ModeStatus{Desired: "rule", Actual: "rule", Running: true},
				RunningVersion: "v1.19.33", Capabilities: app.Capabilities{Scope: "user", Runtime: app.Capability{Supported: true}},
			}}
			if tc.action == "start" {
				b.snapshot.Service.State = "inactive"
			}
			if tc.id == "mode.rule" {
				b.snapshot.Mode.Desired, b.snapshot.Mode.Actual = "direct", "direct"
			}
			calls := 0
			b.control = func(_ context.Context, action string) error {
				calls++
				if action != tc.action {
					t.Fatalf("unexpected lifecycle action %q for %s", action, tc.name)
				}
				b.snapshot.Service.Active = action != "stop"
				b.snapshot.Service.State = "inactive"
				if b.snapshot.Service.Active {
					b.snapshot.Service.State = "active"
				}
				b.snapshot.RunningVersion = "v1.20.0"
				return nil
			}
			b.mode = func(_ context.Context, mode string) error {
				calls++
				if "mode."+mode != tc.id {
					t.Fatalf("unexpected routing mode %q for %s", mode, tc.id)
				}
				b.snapshot.Mode.Desired, b.snapshot.Mode.Actual = mode, mode
				return nil
			}
			m := ready(b)
			defer m.stopRuntime()
			m.width, m.height = 160, 60
			m.layout()
			beforeService, beforeMode, beforeVersion := m.snapshot.Service, m.snapshot.Mode, m.snapshot.RunningVersion
			m, cmd := clickTarget(t, m, tc.id)
			if calls != 0 || !m.busy || m.snapshot.Service != beforeService || m.snapshot.Mode != beforeMode || m.snapshot.RunningVersion != beforeVersion {
				t.Fatal("overview control ran inline or changed observed state optimistically")
			}
			result := actionCmd(t, cmd)()
			if calls != 1 || m.snapshot.Service != beforeService || m.snapshot.Mode != beforeMode || m.snapshot.RunningVersion != beforeVersion {
				t.Fatal("backend result changed the UI before its refreshed snapshot was received")
			}
			m, _ = update(m, result)
			if m.busy || m.snapshot.Service != b.snapshot.Service || m.snapshot.Mode != b.snapshot.Mode || m.snapshot.RunningVersion != b.snapshot.RunningVersion {
				t.Fatal("overview control did not use the refreshed application snapshot")
			}
		})
	}
}

func TestOverviewModeMarksActualStateUnknownWhenRefreshFails(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Service: service.Status{Active: true, State: "active"}, Mode: app.ModeStatus{Desired: "rule", Actual: "rule", Running: true}}}
	b.mode = func(_ context.Context, mode string) error {
		b.snapshot.Mode.Desired, b.snapshot.Mode.Actual = mode, mode
		b.snapshotErr = errors.New("status refresh unavailable")
		return nil
	}
	m := ready(b)
	defer m.stopRuntime()
	if cmd := m.activate("mode.invalid"); cmd != nil {
		t.Fatal("invalid routing mode started an application operation")
	}
	cmd := m.activate("mode.global")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.busy || m.snapshot.Mode.Desired != "rule" || m.snapshot.Mode.Actual != "" || m.snapshot.ServiceError == "" || !strings.Contains(m.failure, "status refresh unavailable") {
		t.Fatal("failed observation did not mark actual state unknown")
	}
}

func TestOverviewRetriesFromSavedSegmentUntilConfirmed(t *testing.T) {
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	b.snapshot.Service.Active, b.snapshot.Service.State = true, "active"
	b.snapshot.Mode = app.ModeStatus{Desired: "global", Running: true, Error: "Mode read failed"}
	calls := 0
	b.reapplyMode = func(context.Context) error {
		calls++
		if calls == 1 {
			return errors.New("mode readback failed")
		}
		b.snapshot.Mode.Error, b.snapshot.Mode.Actual = "", b.snapshot.Mode.Desired
		return nil
	}
	m := ready(b)
	directionCleanup(t, &m)
	m.page = "settings"
	if m.activate(overview.ReapplyModeID) != nil || m.activate("mode.direct") != nil {
		t.Fatal("settings can still change routing mode")
	}
	m.page = "overview"
	m.width, m.height = 160, 45
	m.layout()
	if m.activate("mode.direct") != nil {
		t.Fatal("a disabled segment could override the saved mode during a read failure")
	}
	target := findTarget(t, m, overview.ReapplyModeID)
	if got := strings.TrimSpace(settingsPaintedTarget(t, m.screen, m.targets, target.ID)); !strings.Contains(got, "Global") {
		t.Fatalf("retry is not on the saved segment: %q", got)
	}
	m, cmd := click(m, target)
	if !m.busy || m.snapshot.Mode.Actual != "" || calls != 0 || m.activate(overview.ReapplyModeID) != nil {
		t.Fatal("reapply must be asynchronous and suppress duplicate requests")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if calls != 1 || m.focus != overview.ReapplyModeID || !hasAction(m.targets, overview.ReapplyModeID) ||
		!strings.Contains(m.failure, "mode readback failed") || !strings.Contains(m.contextHelp(), m.tr("dashboard.overview.reapplyMode")) {
		t.Fatal("failed reapply lost its notification, focus or contextual retry hint")
	}
	for _, key := range []rune{tea.KeyLeft, tea.KeyRight} {
		m, _ = update(m, special(key))
		if m.focus != overview.ReapplyModeID || calls != 1 || m.busy {
			t.Fatal("arrow key left the only enabled segment or retried implicitly")
		}
	}
	m, cmd = update(m, special(tea.KeySpace))
	m, _ = update(m, actionCmd(t, cmd)())
	if calls != 2 || m.snapshot.Mode.Actual != "global" || hasAction(m.targets, overview.ReapplyModeID) ||
		!hasAction(m.targets, "mode.global") || m.focus != "overview.card.dashboard.control.routingMode" || m.activate(overview.ReapplyModeID) != nil {
		t.Fatal("confirmed recovery did not restore the routing controls and card focus")
	}
}

func TestRuntimeControlGuardsPreserveRecoveryStop(t *testing.T) {
	for _, state := range []struct {
		name, serviceState, serviceError string
		busy, quitting, uninstalled      bool
		unsupported, recovery            bool
	}{
		{name: "busy", busy: true},
		{name: "quitting", quitting: true},
		{name: "uninstalled", uninstalled: true},
		{name: "unsupported service", serviceState: "unsupported"},
		{name: "unsupported capability", unsupported: true},
		{name: "service observation failed", serviceError: "user manager unavailable", recovery: true},
		{name: "starting", serviceState: "activating", recovery: true},
		{name: "stopping", serviceState: "deactivating", recovery: true},
		{name: "reloading", serviceState: "reloading", recovery: true},
	} {
		for _, id := range []string{"core.start", "core.stop", "core.restart", "mode.global", "mode.invalid"} {
			t.Run(state.name+"/"+id, func(t *testing.T) {
				calls := 0
				b := &fakeBackend{snapshot: app.Snapshot{Installed: !state.uninstalled, Service: service.Status{Active: true, State: state.serviceState}, ServiceError: state.serviceError}}
				b.snapshot.Capabilities = app.Capabilities{Scope: "user", Runtime: app.Capability{Supported: !state.unsupported}}
				b.control = func(context.Context, string) error { calls++; return nil }
				b.mode = func(context.Context, string) error { calls++; return nil }
				m := ready(b)
				defer m.stopRuntime()
				m.busy, m.quitting = state.busy, state.quitting
				if state.busy {
					m.opCtx, m.cancel = context.WithCancel(context.Background())
					defer m.cancel()
				}
				m.job, m.message = "existing operation", "Working"
				beforeID := m.id
				var cmd tea.Cmd
				if strings.HasPrefix(id, "core.") {
					// Recovery controls remain available in their existing Settings
					// and CLI paths; the Overview toggle has stricter observed-state guards.
					cmd = m.serviceAction(strings.TrimPrefix(id, "core."))
				} else {
					cmd = m.activate(id)
				}
				if state.recovery && id == "core.stop" {
					if cmd == nil {
						t.Fatal("recovery Stop was disabled by a service error or transition")
					}
					actionCmd(t, cmd)()
					if calls != 1 {
						t.Fatal("recovery Stop did not reach the application")
					}
					return
				}
				if cmd != nil || calls != 0 || m.id != beforeID {
					t.Fatal("blocked control started a new application operation")
				}
				if state.busy && (!m.busy || m.job != "existing operation" || m.message != "Working" || m.opCtx.Err() != nil) {
					t.Fatal("blocked control disturbed the current operation")
				}
			})
		}
	}
}
