package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestLivePageRecoveryRechecksTheCurrentAction(t *testing.T) {
	for _, page := range []string{"proxies", "connections", "rules", "logs"} {
		t.Run(page, func(t *testing.T) {
			m := runtimeModel(t, &fakeBackend{})
			m.page = page
			m.focus = "core.start"
			m.snapshot.Service.State, m.snapshot.Service.Active = "inactive", false
			if hint := m.contextHelp(); !strings.Contains(hint, "Enter "+m.tr("dashboard.action.start")) {
				t.Fatalf("missing start hint %q", hint)
			}
			key := tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true}
			if m.activateControl(m.focus, &key) != nil || m.busy {
				t.Fatal("held key started the service")
			}
			m.snapshot.Service.State, m.snapshot.Service.Active = "active", true
			for _, id := range []string{"core.start", "card.install"} {
				if m.activate(id) != nil || m.busy || m.wizard.Open {
					t.Fatalf("stale %s remained actionable", id)
				}
			}
			m.snapshot.Service.State, m.snapshot.ServiceError = "unknown", "status read failed"
			if m.activate("snapshot.retry") == nil || !m.busy || m.job != "refresh" {
				t.Fatal("service read failure did not refresh shared status")
			}
		})
	}
}
