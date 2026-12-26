package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func (f *fakeBackend) StartWithPort(ctx context.Context, conflict *app.StartPortConflict, port int) error {
	if f.startWithPort == nil {
		return errors.New("unexpected start with port")
	}
	return f.startWithPort(ctx, conflict, port)
}

func testStartConflict(current, suggested int) *app.StartPortConflict {
	return &app.StartPortConflict{CurrentPort: current, SuggestedPort: suggested,
		Err: diag.New("diagnostic.settings.portUnavailable", "local %s port %s is unavailable; no other service was stopped", "tcp", fmt.Sprintf("127.0.0.1:%d", current))}
}

func TestStartPortConflictFromOverviewAndInstallResult(t *testing.T) {
	for _, manual := range []bool{false, true} {
		for _, inline := range []bool{false, true} {
			t.Run(fmt.Sprintf("manual=%v/inline=%v", manual, inline), func(t *testing.T) {
				m, b := coreToggleTestModel(t, false)
				defer m.stopRuntime()
				conflict := testStartConflict(7897, 7898)
				checks, changes := 0, 0
				b.control = func(_ context.Context, action string) error {
					checks++
					if action != "start" {
						t.Fatal(action)
					}
					return conflict
				}
				b.startWithPort = func(_ context.Context, decision *app.StartPortConflict, port int) error {
					changes++
					if decision != conflict || (!manual && port != 7898) || (manual && port != 8103) {
						t.Fatalf("submitted stale decision %p, port %d", decision, port)
					}
					b.snapshot.Service.Active, b.snapshot.Service.State = true, "active"
					b.snapshot.MixedPort, b.snapshot.ServiceObservedAt = port, time.Now()
					return nil
				}
				m.width, m.height = 60, 20
				origin := "core.toggle"
				if inline {
					origin = "setup.start"
					m.completedInstall = &core.Model{Step: core.Result, Result: app.InstallResult{InstalledVersion: "v1.19.33"}}
				}
				m.focus = origin
				m.layout()
				m, cmd := update(m, special(tea.KeyEnter))
				m, _ = update(m, actionCmd(t, cmd)())
				body := ansi.Strip(m.screen)
				if !m.network.Open || m.network.Focus != "ports.cancel" || m.network.StartConflict != conflict || !strings.Contains(body, "127.0.0.1:7897") || !strings.Contains(body, "7898") ||
					!slices.Equal(m.network.Controls, []string{"ports.cancel", "ports.manual", "ports.start"}) {
					t.Fatalf("missing conflict decision: %v\n%s", m.network.Controls, body)
				}
				m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
				if m.busy || changes != 0 {
					t.Fatal("held Enter accepted the new port")
				}
				m, _ = update(m, special(tea.KeyEscape))
				if m.network.Open || m.focus != origin || b.snapshot.Service.Active || changes != 0 {
					t.Fatalf("cancel did not return to the stopped control: %s", m.focus)
				}
				m, cmd = update(m, special(tea.KeyEnter))
				m, _ = update(m, actionCmd(t, cmd)())
				if !manual {
					m, _ = update(m, shiftTab())
				} else {
					m, _ = clickTarget(t, m, "ports.manual")
					if m.network.Step != "edit" || m.network.Focus != "ports.mixed" {
						t.Fatal("manual action did not focus the port input")
					}
					m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
					m, _ = update(m, paste("8103"))
				}
				m, cmd = update(m, special(tea.KeyEnter))
				m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
				if !m.busy || changes != 0 {
					t.Fatal("decision did not launch a single asynchronous start")
				}
				m, _ = update(m, actionCmd(t, cmd)())
				if m.network.Open || m.busy || m.completedInstall != nil || !m.snapshot.Service.Active || checks != 2 || changes != 1 {
					t.Fatalf("start incomplete: open=%v busy=%v inline=%v active=%v checks=%d changes=%d", m.network.Open, m.busy, m.completedInstall != nil, m.snapshot.Service.Active, checks, changes)
				}
			})
		}
	}
}

func TestStartPortConflictRechecksAndRequiresAnotherDecision(t *testing.T) {
	m, b := coreToggleTestModel(t, false)
	defer m.stopRuntime()
	m.width, m.height = 120, 36
	first, second := testStartConflict(7897, 7898), testStartConflict(7898, 7899)
	b.control = func(context.Context, string) error { return first }
	attempts := 0
	b.startWithPort = func(_ context.Context, conflict *app.StartPortConflict, port int) error {
		attempts++
		if conflict != first || port != 7898 {
			t.Fatal("unexpected additional start")
		}
		return second
	}
	m, cmd := update(m, special(tea.KeyEnter))
	m, _ = update(m, actionCmd(t, cmd)())
	m, cmd = clickTarget(t, m, "ports.start")
	m, _ = update(m, actionCmd(t, cmd)())
	if attempts != 1 || m.busy || m.network.StartConflict != second || m.snapshot.Service.Active || !strings.Contains(ansi.Strip(m.screen), "7899") {
		t.Fatalf("raced candidate did not await fresh consent: %s", ansi.Strip(m.screen))
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.network.Open || attempts != 1 || m.focus != "core.toggle" {
		t.Fatal("dismissing changed suggestion started the core")
	}
}

func TestStartPortConflictRequiresFreshStoppedObservation(t *testing.T) {
	for _, after := range []string{"cancel", "missing", "active", "background"} {
		t.Run(after, func(t *testing.T) {
			m, b := coreToggleTestModel(t, false)
			defer m.stopRuntime()
			b.control = func(context.Context, string) error {
				if after == "missing" {
					b.snapshotErr = errors.New("state read failed")
				}
				if after == "active" {
					b.snapshot.Service.State, b.snapshot.Service.Active = "active", true
				}
				return testStartConflict(7897, 7898)
			}
			m, cmd := update(m, special(tea.KeyEnter))
			msg := actionCmd(t, cmd)()
			if after == "cancel" {
				m.cancelTask(false)
			}
			if after == "background" {
				m, _ = update(m, key("3"))
			}
			m, _ = update(m, msg)
			if m.network.Open {
				t.Fatal("opened a conflict decision without a current start intent and a fresh, stopped observation")
			}
		})
	}

	m, b := coreToggleTestModel(t, false)
	defer m.stopRuntime()
	b.control = func(context.Context, string) error { return testStartConflict(7897, 7898) }
	m, cmd := update(m, special(tea.KeyEnter))
	result := actionCmd(t, cmd)()
	m, _ = update(m, result)
	m, _ = clickTarget(t, m, "ports.manual")
	m, _ = update(m, result)
	if !m.network.Open || m.network.Step != "edit" {
		t.Fatal("a duplicate start result discarded the manual port editor")
	}
	b.snapshot.Service.Active, b.snapshot.Service.State, b.snapshot.ServiceObservedAt = true, "active", time.Now()
	m, _ = update(m, m.refreshCoreStatus()())
	if m.network.Open || !m.snapshot.Service.Active {
		t.Fatal("an external start left a stale port editor open")
	}
}
