package tui

import (
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func TestFirstInstallPageHintsFollowAvailableActions(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{40, 120} {
			m := ready(&fakeBackend{})
			m.width, m.height, m.locale = width, 24, i18n.New(language)
			for _, tc := range []struct {
				page, focus, present, absent string
			}{
				{"proxies", "content", "Esc", "Tab"},
				{"profiles", "profiles.install", "Enter", "Tab"},
				{"rules", "content", "/", "↑↓"},
				{"connections", "content", "v", "p"},
				{"logs", "logs.list", "l", "v"},
			} {
				m.page, m.focus = tc.page, tc.focus
				hint := m.contextHelp()
				if !hintHasKey(hint, tc.present) || hintHasKey(hint, tc.absent) {
					t.Errorf("%s %d %s: unexpected footer %q", language, width, tc.page, hint)
				}
			}
			m.page, m.focus = "settings", "settings.language"
			if hint := m.contextHelp(); !hintHasKey(hint, "Enter") || hintHasKey(hint, "←→") != (width == 120) {
				t.Errorf("%s %d settings: unexpected footer %q", language, width, hint)
			}
			m.page, m.focus = "overview", "setup.install"
			m.wizard.UpdateCheck.LatestVersion = ""
			if hint := m.contextHelp(); hintHasKey(hint, "Enter") {
				t.Errorf("offered installation before a version was known: %s", hint)
			}
			m.wizard.UpdateCheck.LatestVersion = "v1.19.33"
			if hint := m.contextHelp(); !hintHasKey(hint, "Enter") {
				t.Errorf("missing ready installation action: %s", hint)
			}
		}
	}
}

func TestLogWrapHintFollowsVisibleEntries(t *testing.T) {
	m := logsModel()
	m.logs.Append(controller.LogEntry{Message: "visible entry"})
	for _, query := range []string{"", "missing", "entry"} {
		setLogQuery(&m, query)
		want := strings.Contains("visible entry", query)
		hint := m.contextHelp()
		if hintHasKey(hint, "v") != want || hintHasKey(hint, "↑↓") != want {
			t.Fatalf("query %q gave %q", query, hint)
		}
	}
}
