package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/pages/logs"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/pages/rules"
)

func TestDataPagesLocalizeControlsAndKeepObservedValues(t *testing.T) {
	for _, language := range []struct{ code, profiles, connections, rules, logs string }{
		{i18n.English, "New", "Connection details", "Entries: 0", "Search logs"},
		{i18n.Chinese, "新建", "连接详情", "条目：0", "搜索日志"},
	} {
		t.Run(language.code, func(t *testing.T) {
			library := ready(&fakeBackend{snapshot: app.Snapshot{
				Installed: true, Profiles: []string{"work"},
				ProfileDetails: []app.ProfileInfo{
					{ID: "default", Name: "default", Validated: true},
					{ID: "work", Name: "Ready", Origin: "https://Active.example", Validated: true},
				},
			}})
			library.page, library.focus = "profiles", "profile.0"
			connections := connectionsModel(t, &fakeBackend{})
			connection := fixtureConnection("Active", "Rule", 0)
			connection.Metadata.Process = "Ready"
			connections.runtime.snapshot.Connections.Connections = []controller.Connection{connection}
			connections.connections.Selected, connections.connections.Detail = connection.ID, &connection
			list := rulesModel(t, &fakeBackend{})
			rule := controller.Rule{Index: 0, Type: "Domain", Payload: "Active", Proxy: "Ready", Size: 0}
			list.rules.Snapshot.Rules, list.rules.Expanded, list.rules.Selected = []controller.Rule{rule}, rules.Identity(rule), rules.Identity(rule)
			logs := logsModel()
			logs.logs.Append(controller.LogEntry{Level: "info", Message: "Active Ready Rule"})
			for _, item := range []struct {
				model        Model
				title, value string
			}{
				{library, language.profiles, "Ready"},
				{connections, language.connections, "Rule:443"},
				{list, language.rules, "Active"},
				{logs, language.logs, "Active Ready Rule"},
			} {
				m := item.model
				m.locale = i18n.New(language.code)
				for _, size := range [][2]int{{160, 45}, {100, 28}, {80, 24}, {60, 20}, {40, 16}} {
					m.width, m.height = size[0], size[1]
					width := dashboardBodyWidth(dashboardOptions{Width: m.width, Height: m.height, Page: m.page})
					body, _ := m.pageBody(width)
					if m.page == "logs" {
						bar := m.logs.Toolbar(width, m.filterToolbarRows(width), m.logControls())
						body = strings.Join(bar.Lines, "\n") + "\n" + body
					}
					if m.page == "connections" {
						m.layout()
						body = m.screen
					}
					plain := ansi.Strip(body)
					title := item.title
					if m.page == "logs" && m.width == 40 {
						title = m.tr("navigation.logs.search")
					}
					if !strings.Contains(plain, title) || !strings.Contains(plain, item.value) {
						t.Fatalf("%s/%s at %v lost translated title or original data:\n%s", language.code, m.page, size, plain)
					}
					m.layout()
					assertScreen(t, m, m.width, m.height)
				}
			}
		})
	}
}

func TestLogRecoveryStatusLocalizesWithoutChangingCoreMessages(t *testing.T) {
	m := logsModel()
	m.snapshot.Installed, m.snapshot.Service.Active = true, true
	m.snapshot.Service.State = "active"
	m.width, m.height = 120, 45
	raw := "Connection restored; original core message"
	m.logs.Append(controller.LogEntry{Level: "info", Message: raw})
	m.runtime.active = true
	m.logs.StartReconnect(nil)
	m.logs.Connected(time.Now())
	for _, language := range []string{i18n.Chinese, i18n.English} {
		m.locale = i18n.New(language)
		body, _ := m.logsBody(112)
		if got := ansi.Strip(body); !strings.Contains(got, m.tr("logs.recovered")) || strings.Count(got, raw) != 1 {
			t.Fatalf("recovery notice or original core message changed:\n%s", got)
		}
		setLogQuery(&m, "nonexistent")
		body, _ = m.logsBody(112)
		if got := ansi.Strip(body); !strings.Contains(got, m.tr("logs.recovered")) || strings.Contains(got, raw) || !strings.HasPrefix(m.logs.Count(m.locale), "0") {
			t.Fatal("recovery status entered the filtered log list or changed its count")
		}
		setLogQuery(&m, "")
	}
	if m.logs.Reading().Retained != 1 || m.logs.Entries()[0].Message != raw {
		t.Fatal("recovery or language changes inserted a synthetic log entry")
	}
}

func TestProfileUpdateFormattingAndInputsUseSelectedLanguage(t *testing.T) {
	now := time.Date(2026, 10, 31, 8, 0, 0, 0, time.UTC)
	if got := profileview.Age(now.Add(-2*time.Hour), now, i18n.New(i18n.Chinese)); got != "2 小时前" {
		t.Fatalf("unexpected Chinese relative time: %s", got)
	}
	if got := profileview.Age(now.Add(-2*time.Hour), now, i18n.New(i18n.English)); got != "2h ago" {
		t.Fatalf("English formatter changed: %s", got)
	}
	if got := profiles.New(i18n.New(i18n.Chinese)).URL.Placeholder; got != "订阅链接或配置文件路径" {
		t.Fatalf("unexpected subscription placeholder: %s", got)
	}
	if got := localizedLogInput(i18n.New(i18n.Chinese)); got != "搜索日志" {
		t.Fatalf("unexpected log placeholder: %s", got)
	}
}

func localizedLogInput(locale i18n.Localizer) string {
	model := logs.New(locale)
	return model.Input().Placeholder
}
