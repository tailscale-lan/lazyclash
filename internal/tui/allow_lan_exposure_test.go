package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func openLANEditor(t *testing.T, m Model) Model {
	t.Helper()
	m, cmd := clickTarget(t, m, "settings.allowLAN")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.network.Step != "edit" || m.network.Focus != network.AllowLANID {
		t.Fatalf("LAN editor opened at %q, focus %q", m.network.Step, m.network.Focus)
	}
	return m
}

func saveLANToggle(t *testing.T, m Model) (Model, tea.Cmd) {
	t.Helper()
	m = openLANEditor(t, m)
	m, _ = clickTarget(t, m, network.AllowLANID)
	return clickTarget(t, m, "ports.save")
}

func reviewLANToggle(t *testing.T, m Model) Model {
	t.Helper()
	m, cmd := saveLANToggle(t, m)
	m, _ = update(m, actionCmd(t, cmd)())
	return m
}

func TestSettingsNetworkToggleOpensPreToggledEditor(t *testing.T) {
	for _, tc := range []struct {
		kind, button, focus string
		enabled             bool
	}{
		{"lan", settings.AllowLANToggleID, network.AllowLANID, true},
		{"control", settings.ExternalControlToggleID, network.ControlEnabledID, false},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			current := app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}
			b := &fakeBackend{snapshot: app.Snapshot{Installed: true, ConfigReady: true, RuntimeSettings: current}}
			b.getSettings = func(context.Context) (app.RuntimeSettings, error) { return current, nil }
			m := ready(b)
			directionCleanup(t, &m)
			m.page, m.focus, m.width, m.height = "settings", tc.button, 160, 45
			m.layout()
			hit := findTarget(t, m, tc.button)

			if !hit.Switch {
				t.Fatalf("%s is not rendered as a switch: %+v", tc.button, hit)
			}
			m, cmd := click(m, hit)
			m, _ = update(m, actionCmd(t, cmd)())
			n := &m.network
			enabled := n.Access.AllowLAN
			if tc.kind == "control" {
				enabled = n.Access.ControlEnabled
			}
			if !n.Open || n.Kind != tc.kind || n.Step != "edit" || n.Focus != tc.focus || enabled != tc.enabled {
				t.Fatalf("after %s: open=%t kind=%q step=%q focus=%q enabled=%t", tc.button, n.Open, n.Kind, n.Step, n.Focus, enabled)
			}
		})
	}
}

func TestAllowLANReviewsUnauthenticatedWildcardExposure(t *testing.T) {
	for _, tc := range []struct {
		name    string
		active  bool
		restart bool
	}{
		{name: "stopped"},
		{name: "hot apply", active: true},
		{name: "restart", active: true, restart: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The dashboard still shows a restricted listen address. Prepare
			// against the actual instance and review the effective settings.
			current := app.RuntimeSettings{MixedPort: 18797, ControllerPort: 19097}
			current.LANAllowedIPs = mihomo.DefaultLANAllowedIPs
			b := &fakeBackend{snapshot: app.Snapshot{Installed: true, ConfigReady: true, Service: service.Status{Active: tc.active}, RuntimeSettings: current}}
			b.snapshot.RuntimeSettings.BindAddress = "127.0.0.1"
			b.getSettings = func(context.Context) (app.RuntimeSettings, error) { return current, nil }
			next := current
			next.AllowLAN = true
			plan := app.RuntimeSettingsPlan{Current: current, Proposed: next, Active: tc.active, Changed: true, RestartRequired: tc.restart}
			b.prepareSettings = func(_ context.Context, proposed app.RuntimeSettings) (app.RuntimeSettingsPlan, error) {
				if proposed != next {
					t.Fatalf("preparation ignored freshly read settings: %+v", proposed)
				}
				return plan, nil
			}
			writes := 0
			b.applySettings = func(_ context.Context, reviewed app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
				writes++
				if reviewed.Current != current || reviewed.Proposed != next || reviewed.RestartRequired != tc.restart {
					t.Fatal("confirmation applied a different plan")
				}
				b.snapshot.RuntimeSettings = reviewed.Proposed
				return app.RuntimeSettingsResult{Settings: next, Changed: true, Restarted: tc.restart, HotApplied: tc.active && !tc.restart}, nil
			}
			m := focusedPortsEntry(b, 120, 60)
			openReview := func() {
				t.Helper()
				m = reviewLANToggle(t, m)
				if writes != 0 || m.busy || !m.network.Open || m.network.Kind != "lan" || m.network.Step != "review" || m.network.Focus != "ports.back" {
					t.Fatalf("unsafe change did not await confirmation: writes=%d kind=%q step=%q focus=%q", writes, m.network.Kind, m.network.Step, m.network.Focus)
				}
				screen := ansi.Strip(m.screen)
				for _, key := range []string{"access.lanTitle", "access.lanListenAddress", "access.lanSources", "access.lanAllSources", "access.lanAuth", "access.lanNoAccounts"} {
					if !strings.Contains(screen, m.tr(key)) {
						t.Fatalf("missing review detail %q:\n%s", m.tr(key), screen)
					}
				}
				if strings.Contains(screen, m.tr("ports.restart_warning")) != tc.restart {
					t.Fatal("the displayed restart consequence does not match the reviewed plan")
				}
				action := "ports.apply"
				if tc.restart {
					action = "ports.apply_restart"
				}
				findTarget(t, m, "ports.apply")
				if !strings.Contains(screen, m.tr(action)) {
					t.Fatalf("missing confirmation %q", m.tr(action))
				}
			}
			openReview()
			m, _ = update(m, special(tea.KeyEnter))
			if m.network.Step != "edit" || !m.network.Access.AllowLAN || m.snapshot.RuntimeSettings.AllowLAN || writes != 0 {
				t.Fatal("default confirmation saved LAN access or lost the original switch")
			}
			m, cmd := clickTarget(t, m, "ports.save")
			m, _ = update(m, actionCmd(t, cmd)())
			m, cmd = clickTarget(t, m, "ports.apply")
			m, _ = update(m, actionCmd(t, cmd)())
			if writes != 1 || !m.network.Applied || m.busy || m.snapshot.RuntimeSettings != next {
				t.Fatal("explicit confirmation did not enable LAN access once")
			}
		})
	}
}

func TestDisablingLANReviewsBeforeApplying(t *testing.T) {
	for _, restart := range []bool{false, true} {
		current := app.RuntimeSettings{MixedPort: 7897}
		current.AllowLAN, current.LANAllowedIPs = true, mihomo.DefaultLANAllowedIPs
		b := &fakeBackend{snapshot: app.Snapshot{Installed: true, ConfigReady: true, Service: service.Status{Active: true}, RuntimeSettings: current}}
		b.getSettings = func(context.Context) (app.RuntimeSettings, error) { return current, nil }
		b.prepareSettings = func(_ context.Context, proposed app.RuntimeSettings) (app.RuntimeSettingsPlan, error) {
			return app.RuntimeSettingsPlan{Current: current, Proposed: proposed, Active: true, Changed: true, RestartRequired: restart}, nil
		}
		writes := 0
		b.applySettings = func(_ context.Context, p app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
			writes++
			if p.Proposed.AllowLAN || p.RestartRequired != restart {
				t.Fatal("wrong plan applied while disabling LAN access")
			}
			b.snapshot.RuntimeSettings = p.Proposed
			return app.RuntimeSettingsResult{Settings: p.Proposed, Changed: true, Restarted: restart, HotApplied: !restart}, nil
		}
		m := focusedPortsEntry(b, 120, 60)
		m, cmd := saveLANToggle(t, m)
		if restart {
			m, _ = update(m, actionCmd(t, cmd)())
			if m.network.Focus != "ports.back" || slices.Contains(m.network.SaveWarnings, "ports.openLAN") || writes != 0 {
				t.Fatal("closing LAN should warn only about the required restart")
			}
			m, cmd = clickTarget(t, m, "ports.apply")
			m, _ = update(m, actionCmd(t, cmd)())
		} else {
			m = finishDirectSave(t, m, cmd)
		}
		if writes != 1 || m.busy || !m.network.Applied || m.snapshot.RuntimeSettings.AllowLAN {
			t.Fatalf("disabling failed: restart=%v writes=%d", restart, writes)
		}
	}
}

func TestAllowLANReviewsCurrentRestrictions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		narrow func(*app.RuntimeSettings)
	}{
		{"accounts", func(s *app.RuntimeSettings) { s.ProxyUserCount = 1 }},
		{"bound address", func(s *app.RuntimeSettings) { s.BindAddress = "192.0.2.10" }},
		{"source allowlist", func(s *app.RuntimeSettings) { s.LANAllowedIPs = "192.0.2.0/24" }},
		{"source denylist", func(s *app.RuntimeSettings) { s.LANDisallowedIPs = "192.0.2.3/32" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listeners := app.RuntimeSettings{MixedPort: 7897}
			listeners.LANAllowedIPs = mihomo.DefaultLANAllowedIPs
			b := &fakeBackend{snapshot: app.Snapshot{Installed: true, ConfigReady: true, RuntimeSettings: listeners}}
			tc.narrow(&listeners)
			b.getSettings = func(context.Context) (app.RuntimeSettings, error) { return listeners, nil }
			m, cmd := saveLANToggle(t, focusedPortsEntry(b, 120, 60))
			m = finishDirectSave(t, m, cmd)
			if !m.network.Result.Settings.AllowLAN {
				t.Fatal("restricted LAN enable did not save directly")
			}
		})
	}
}
