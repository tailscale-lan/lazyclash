package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func TestAllowLANHotApplyAndStoppedSave(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status service.Status
	}{{"hot", service.Status{Active: true, PID: 123}}, {"stopped", service.Status{}}} {
		t.Run(tc.name, func(t *testing.T) {
			b := &fakeBackend{snapshot: app.Snapshot{Installed: true, ConfigReady: true, Service: tc.status}}
			writes := 0
			b.applySettings = func(_ context.Context, p app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
				writes++
				if p.Active != tc.status.Active || p.RestartRequired || !p.Proposed.AllowLAN {
					t.Fatalf("unexpected LAN plan: active=%t restart=%t LAN=%t", p.Active, p.RestartRequired, p.Proposed.AllowLAN)
				}
				b.snapshot.RuntimeSettings = p.Proposed
				return app.RuntimeSettingsResult{Settings: p.Proposed, Changed: true, HotApplied: p.Active}, nil
			}
			m := focusedPortsEntry(b, 120, 60)
			m, cmd := saveLANToggle(t, m)
			m = finishDirectSave(t, m, cmd)
			if writes != 1 || m.busy || !m.network.Applied || !m.snapshot.RuntimeSettings.AllowLAN || m.snapshot.Service.PID != tc.status.PID || m.snapshot.Service.Active != tc.status.Active {
				t.Fatalf("LAN change did not finish with the observed service state: writes=%d service=%+v", writes, m.snapshot.Service)
			}
		})
	}
}

func restartLANBackend(t *testing.T) (*fakeBackend, *int) {
	t.Helper()
	current := app.RuntimeSettings{MixedPort: 18081, ControllerPort: 19090}
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, ConfigReady: true, RuntimeSettings: current, Service: service.Status{Active: true, PID: 123}}}
	// Another client changed this port after the TUI's last observation.
	b.snapshot.RuntimeSettings.MixedPort = 17890
	next := current
	next.AllowLAN = true
	reviewed := app.RuntimeSettingsPlan{Current: current, Proposed: next, Active: true, Changed: true, RestartRequired: true, AppliedProfile: "saved-profile"}
	b.getSettings = func(context.Context) (app.RuntimeSettings, error) { return current, nil }
	b.prepareSettings = func(_ context.Context, proposed app.RuntimeSettings) (app.RuntimeSettingsPlan, error) {
		if proposed != next {
			t.Fatalf("review proposed changing settings other than the LAN switch: %+v", proposed)
		}
		return reviewed, nil
	}
	writes := 0
	b.applySettings = func(_ context.Context, p app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
		writes++
		if p.Current != reviewed.Current || p.Proposed != reviewed.Proposed || !p.RestartRequired || p.AppliedProfile != reviewed.AppliedProfile {
			t.Fatal("confirmation did not submit the reviewed LAN plan")
		}
		b.snapshot.RuntimeSettings = p.Proposed
		b.snapshot.Service.PID = 456
		return app.RuntimeSettingsResult{Settings: p.Proposed, Changed: true, Restarted: true}, nil
	}
	return b, &writes
}

func TestAllowLANRestartRequiresExplicitConfirmation(t *testing.T) {
	b, writes := restartLANBackend(t)
	m := focusedPortsEntry(b, 140, 60)
	openReview := func() {
		t.Helper()
		m = reviewLANToggle(t, m)
		if *writes != 0 || !m.network.Open || m.network.Focus != "ports.back" || m.busy || m.snapshot.RuntimeSettings.AllowLAN {
			t.Fatalf("preflight should await confirmation with Cancel focused: writes=%d focus=%q", *writes, m.network.Focus)
		}
		screen := ansi.Strip(m.screen)
		for _, key := range []string{"ports.restart_warning", "ports.apply_restart"} {
			if !strings.Contains(screen, m.tr(key)) {
				t.Fatalf("LAN review did not present %q", m.tr(key))
			}
		}
	}
	openReview()
	m, _ = update(m, special(tea.KeyEnter))
	if !m.network.Open || m.network.Step != "edit" || !m.network.Access.AllowLAN || *writes != 0 || m.snapshot.RuntimeSettings.AllowLAN {
		t.Fatal("default action did not return to the unsaved LAN draft")
	}
	m, cmd := clickTarget(t, m, "ports.save")
	m, _ = update(m, actionCmd(t, cmd)())
	m, _ = update(m, special(tea.KeyTab))
	if m.network.Focus != "ports.apply" {
		t.Fatalf("Tab from Cancel selected %q", m.network.Focus)
	}
	m, cmd = update(m, special(tea.KeyEnter))
	m, _ = update(m, actionCmd(t, cmd)())
	if *writes != 1 || m.busy || !m.network.Applied || !m.snapshot.RuntimeSettings.AllowLAN || m.snapshot.RuntimeSettings.MixedPort != 18081 || m.snapshot.Service.PID != 456 {
		t.Fatal("confirmation did not apply once and refresh the LAN, port, and running process")
	}
}

func TestCancelledLANReviewIgnoresLatePlan(t *testing.T) {
	b, writes := restartLANBackend(t)
	m := openLANEditor(t, focusedPortsEntry(b, 140, 60))
	m, _ = clickTarget(t, m, network.AllowLANID)
	m, cmd := clickTarget(t, m, "ports.save")
	result := actionCmd(t, cmd)()
	m, _ = update(m, special(tea.KeyEscape))
	m, _ = update(m, result)
	if m.network.Open || m.busy || *writes != 0 || m.snapshot.RuntimeSettings.AllowLAN {
		t.Fatal("late restart plan reopened the cancelled editor or changed LAN access")
	}
}

func TestLANLoadFailureKeepsSettingsReadOnlyUntilRetry(t *testing.T) {
	b, writes := restartLANBackend(t)
	getSettings := b.getSettings
	b.getSettings = func(context.Context) (app.RuntimeSettings, error) {
		return app.RuntimeSettings{}, errors.New("settings unavailable")
	}
	m := focusedPortsEntry(b, 140, 60)
	m, cmd := clickTarget(t, m, "settings.allowLAN")
	m, _ = update(m, actionCmd(t, cmd)())
	if *writes != 0 || m.busy || m.network.Step != "load-error" || hasAction(m.targets, network.AllowLANID) || hasAction(m.targets, network.BindAddressID) {
		t.Fatal("failed load must not offer an editable LAN draft")
	}
	b.getSettings = getSettings
	m, cmd = clickTarget(t, m, "ports.retry")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.network.Step != "edit" || m.network.Focus != network.AllowLANID || *writes != 0 {
		t.Fatal("retry did not restore the LAN editor")
	}
}
