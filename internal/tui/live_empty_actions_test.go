package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
)

func TestLivePageRecoveryNeedsExplicitActivation(t *testing.T) {
	for _, page := range []string{"connections", "rules", "logs", "proxies"} {
		for _, action := range []string{"card.install", "core.start", "snapshot.retry"} {
			t.Run(page+"/"+action, func(t *testing.T) {
				m := emptyStreamModel(t, "en", page)
				m.width, m.height = 40, 16
				m.message, m.notification.Items = "", nil
				m.snapshot.Installed = action != "card.install"
				m.snapshot.Service.State, m.snapshot.Service.Active = "inactive", false
				if action == "snapshot.retry" {
					m.snapshot.Service.State, m.snapshot.ServiceError = "unknown", "failed to read status"
				}
				m.runtime.snapshot.State, m.runtime.snapshot.Connections = "stopped", nil
				m.rules.Snapshot.State, m.rules.Received = "stopped", true
				m.enterContent()
				m.layout()
				m, _ = update(m, special(tea.KeyEnter))
				if m.busy || m.page != page || m.wizard.Inline {
					t.Fatalf("Enter on default focus triggered %s", action)
				}
				target := findTarget(t, m, action)
				for range len(m.focusTargets()) + 1 {
					if m.focus == action {
						break
					}
					m, _ = update(m, special(tea.KeyTab))
				}
				if m.focus != action {
					t.Fatalf("Tab missed %s, got %q with controls %+v", action, m.focus, m.focusTargets())
				}
				if !hintHasKey(m.contextHelp(), "Enter") {
					t.Fatalf("%s is focused, missing Enter hint: %q", action, m.contextHelp())
				}
				check := func(method string, after Model) {
					t.Helper()
					if action == "card.install" {
						if !after.wizard.Inline || after.page != "overview" {
							t.Fatalf("%s did not enter setup", method)
						}
						return
					}
					if !after.busy || action == "snapshot.retry" && after.job != "refresh" || action == "core.start" && after.job != "action" {
						t.Fatalf("%s did not trigger %s: busy=%t job=%q", method, action, after.busy, after.job)
					}
				}
				activated, _ := update(m, special(tea.KeyEnter))
				check("Enter", activated)
				activated, _ = click(m, target)
				check("click", activated)
				m.snapshot.Installed, m.snapshot.Service.Active, m.snapshot.Service.State, m.snapshot.ServiceError = true, true, "active", ""
				if cmd := m.activate(action); cmd != nil || m.busy || m.wizard.Inline {
					t.Fatalf("stale %s was executed after activation", action)
				}
			})
		}
	}
}

func TestLivePageRecoveryGuards(t *testing.T) {
	m := emptyStreamModel(t, "en", "connections")
	m.snapshot.Service.Active, m.snapshot.Service.State = false, "inactive"
	for _, installed := range []bool{false, true} {
		m.snapshot.Installed = installed
		m.snapshotStale = true
		if id, _ := m.corePageAction(); id != "" {
			t.Fatalf("stale snapshot enabled %s", id)
		}
		m.snapshotStale = false
		m.snapshot.Capabilities.Runtime = app.Capability{Reason: "platform unsupported"}
		state, ok := m.coreEmptyState()
		if !ok || state.ActionID != "" || state.Detail != "platform unsupported" {
			t.Fatalf("unexpected platform recovery: %+v", state)
		}
		if installed && corestatus.StopIssue(m.snapshot, m.locale) != state.Detail {
			t.Fatal("service controls and the empty state disagree about platform support")
		}
		m.snapshot.Capabilities.Runtime = app.Capability{Supported: true}
	}
	if corestatus.StopIssue(m.snapshot, m.locale) != "" {
		t.Fatal("supported platform disabled service controls")
	}
	m.snapshot.ServiceError = "status unreadable"
	m.statusCancel = func() {}
	state, ok := m.coreEmptyState()
	if !ok || !state.Disabled || state.ActionID != "snapshot.retry" || m.activate(state.ActionID) != nil {
		t.Fatalf("concurrent status read allowed a duplicate retry: %+v", state)
	}
}
