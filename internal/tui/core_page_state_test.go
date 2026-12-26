package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/pages/logs"
)

func TestIdleCorePagesShowTheirOwnEmptyLists(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for page, title := range map[string]string{
			"logs": "logs.core_idle", "rules": "rules.core_idle",
			"connections": "connections.core_idle", "proxies": "proxies.core_idle",
		} {
			t.Run(language+"/"+page, func(t *testing.T) {
				m := themeSample("overview-running")
				m.locale = i18n.New(language)
				m.width, m.height, m.page = 80, 24, page
				m.snapshot.Service.Active, m.snapshot.Service.State = false, "inactive"
				m.runtime.snapshot = app.RuntimeSnapshot{State: "stopped", Service: m.snapshot.Service}
				m.rules.Received, m.rules.Snapshot = true, app.RuleSnapshot{State: "stopped"}
				m.logs = logs.New(m.locale)
				m.logs.StartReconnect(nil)
				for _, installed := range []bool{true, false} {
					m.snapshot.Installed = installed
					m.layout()
					plain := ansi.Strip(m.screen)
					if !strings.Contains(plain, m.tr(title)) {
						t.Fatalf("installed=%t: missing list status %q:\n%s", installed, m.tr(title), plain)
					}
					for _, id := range []string{"core.start", "card.install", "rules.retry", "logs.retry", "logs.follow"} {
						want := installed && id == "core.start" || !installed && id == "card.install"
						if hasAction(m.targets, id) != want {
							t.Errorf("installed=%t: %s availability should be %t", installed, id, want)
						}
					}
					for _, key := range []string{"logs.reconnecting", "logs.opening", "header.connecting"} {
						if strings.Contains(plain, m.tr(key)) {
							t.Errorf("installed=%t: idle list advertises %q", installed, m.tr(key))
						}
					}
				}
			})
		}
	}
}

func TestIdleListRequiresAConfirmedCoreState(t *testing.T) {
	m := themeSample("overview-running")
	m.snapshot.Service.Active, m.snapshot.Service.State = false, "failed"
	if m.coreListIdle() {
		t.Fatal("a failed service was treated as a normal stop")
	}
	m.snapshot.Installed = false
	m.snapshot.ServiceError = "fixture service inspection failed"
	state, ok := m.coreEmptyState()
	if m.coreListIdle() || !ok || !state.Error || !strings.Contains(state.Detail, m.snapshot.ServiceError) {
		t.Fatalf("service inspection failure was hidden: %+v", state)
	}
	m.snapshot.Service.State = "unsupported"
	if !m.coreListIdle() {
		t.Fatal("an absent core on a platform without a service manager should have empty lists")
	}
}

func TestStoppedLogsRetainHistoryAndResumeLiveState(t *testing.T) {
	m := themeSample("overview-running")
	m.page, m.width, m.height = "logs", 80, 24
	m.logs = logs.New(m.locale)
	m.logs.Append(controller.LogEntry{Level: "info", Message: "retained diagnostic event"})
	m.runtime.active = true
	m.logs.StartReconnect(nil)
	m.snapshot.Service.Active, m.snapshot.Service.State = false, "inactive"
	m.layout()
	if plain := ansi.Strip(m.screen); !strings.Contains(plain, "retained diagnostic event") || !strings.Contains(plain, m.tr("logs.ended")) {
		t.Fatalf("stopping lost retained history or its stale-data label:\n%s", plain)
	}
	m.snapshot.Service.Active, m.snapshot.Service.State = true, "active"
	m.logs.ObserveCore(true, false, true)
	m.logs.Connected(time.Now())
	m.layout()
	if plain := ansi.Strip(m.screen); strings.Contains(plain, m.tr("runtime.status.stopped")) || !strings.Contains(plain, m.tr("logs.capturing")) {
		t.Fatalf("running log stream retained the stopped state:\n%s", plain)
	}
}
