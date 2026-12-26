package tui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/pages/logs"
)

func TestLogsInvalidRegexRecoversWithoutReplacingCapture(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m := redesignedLogsModel(120, 32, 0)
			defer m.stopRuntime()
			m.locale = i18n.New(language)
			m.logs.Append(controller.LogEntry{Level: "info", Message: "Needle.example"}, controller.LogEntry{Level: "error", Message: "other"})
			ctx, generation := m.runtime.ctx, m.runtime.generation
			m, _ = update(m, key("/"))
			m = activateSearchOption(t, m, "logs.regex", special(tea.KeyEnter))
			m, _ = update(m, key("/"), paste("["))
			if !m.logs.Filters().Regex || strings.Contains(logReadingView(m), "Needle.example") || !strings.Contains(ansi.Strip(m.screen), m.tr("logs.invalid_regex")) {
				t.Fatal("invalid expression did not hide matches and report its error")
			}
			m, _ = update(m, special(tea.KeyBackspace), paste("^info needle\\."))
			if m.logs.Count(m.locale) != m.tr("logs.filtered_count", 1, 2) || strings.Contains(ansi.Strip(m.screen), m.tr("logs.invalid_regex")) {
				t.Fatal("correcting the expression did not restore matching events")
			}
			if !m.logs.Editing() || !m.logs.Input().Focused() || m.logs.Reading().Retained != 2 || m.runtime.generation != generation || ctx.Err() != nil {
				t.Fatal("editing a regular expression changed capture, entries or input ownership")
			}
		})
	}
}

func TestLogsSearchButtonsKeepPausedSnapshotAndInputOwnership(t *testing.T) {
	m := redesignedLogsModel(120, 32, 12)
	defer m.stopRuntime()
	pauseLogFixture(&m)
	m.logs.Append(make([]controller.LogEntry, 5)...)
	frozen := append([]controller.LogEntry(nil), m.logs.Displayed()...)
	ctx, generation := m.runtime.ctx, m.runtime.generation
	m, _ = update(m, key("/"), paste("event"))
	options := []string{"logs.case", "logs.word", "logs.regex"}
	for _, id := range options {
		m = activateSearchOption(t, m, id, special(tea.KeyEnter))
	}
	m, _ = update(m, key("/"))
	if !m.logs.Filters().CaseSensitive || !m.logs.Filters().WholeWord || !m.logs.Filters().Regex || !m.logs.Input().Focused() || m.logs.Filters().Query != "event" {
		t.Fatal("returning to the editor lost a matching mode, focus or query")
	}
	for _, value := range []string{"c", "w", "r"} {
		m, _ = update(m, key(value))
	}
	if m.logs.Filters().Query != "eventcwr" || m.page != "logs" || m.quitting {
		t.Fatal("ordinary matching-option letters were stolen from the input")
	}
	m, _ = update(m, special(tea.KeyEnter))
	for _, id := range options {
		m = activateSearchOption(t, m, id, key(" "))
	}
	if m.logs.Filters().CaseSensitive || m.logs.Filters().WholeWord || m.logs.Filters().Regex || m.logs.Editing() {
		t.Fatal("search buttons did not disable matching modes from the log list")
	}
	if !m.logs.Reading().Paused || !reflect.DeepEqual(m.logs.Displayed(), frozen) || m.runtime.generation != generation || ctx.Err() != nil || m.logs.Reading().Retained != 17 {
		t.Fatal("toggling matching modes replaced capture or the paused display snapshot")
	}
	m, _ = clickTarget(t, m, "logs.reset-search")
	if m.logs.Filters().Query != "" || m.logs.Reading().Unread != 5 || !strings.Contains(ansi.Strip(m.screen), m.tr("logs.new_count", 5)) {
		t.Fatal("editing the search, toggling matching modes or clearing the query discarded new events")
	}
	m.logs.Append(controller.LogEntry{Message: "still arriving"})
	m.logsActivate("logs.reset-filters")
	if m.logs.Reading().Unread != 6 {
		t.Fatal("resetting filters lost the paused event count")
	}
}

func TestLogsMatchingOptionsSupportMouseAndTabAtWideAndNarrowSizes(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {60, 20}, {40, 16}, {40, 9}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m := redesignedLogsModel(size[0], size[1], 12)
			defer m.stopRuntime()
			ctx, generation := m.runtime.ctx, m.runtime.generation
			m, _ = update(m, key("/"), paste("event"))
			order := logToolbarTabIDs(m)
			for len(order) > 0 && order[0] != "logs.search" {
				order = order[1:]
			}
			if len(order) == 0 {
				t.Fatal("search missing from logical Tab targets")
			}
			for _, id := range order[1:] {
				m, _ = update(m, special(tea.KeyTab))
				if m.focus != id || m.logs.Editing() || m.logs.Input().Focused() {
					t.Fatalf("Tab should visit %s; focus=%s editing=%t", id, m.focus, m.logs.Editing())
				}
			}
			m, _ = update(m, key("/"))
			field := listSearchTarget(t, m.focusTargets(), "logs.search")
			for _, id := range []string{"logs.case", "logs.word", "logs.regex"} {
				for remaining := len(m.focusTargets()); m.focus != id && remaining > 0; remaining-- {
					m, _ = update(m, special(tea.KeyTab))
				}
				assertFocus(t, m, id)
				m, _ = clickTarget(t, m, id)
			}
			if !m.logs.Filters().CaseSensitive || !m.logs.Filters().WholeWord || !m.logs.Filters().Regex || m.logs.Filters().Query != "event" || m.logs.Editing() {
				t.Fatal("matching-option click edited or cleared search instead of toggling its mode")
			}
			if got := listSearchTarget(t, m.focusTargets(), "logs.search"); got.X != field.X || got.Y != field.Y || got.W != field.W || m.runtime.generation != generation || ctx.Err() != nil {
				t.Fatal("toggling matching options moved the search field or reconnected capture")
			}
			assertScreen(t, m, size[0], size[1])
		})
	}
}

func TestLogsClearSearchKeepsMatchingModesAndResetFiltersClearsThem(t *testing.T) {
	m := redesignedLogsModel(120, 32, 12)
	defer m.stopRuntime()
	setLogQuery(&m, "event")
	changeLogFilters(&m, func(f *logs.Filters) { f.CaseSensitive, f.WholeWord, f.Regex, f.Level = true, true, true, 3 })
	ctx, generation := m.runtime.ctx, m.runtime.generation
	m.logsActivate("logs.reset-search")
	if m.logs.Filters().Query != "" || !m.logs.Filters().CaseSensitive || !m.logs.Filters().WholeWord || !m.logs.Filters().Regex || m.logs.Filters().Level != 3 || !m.logs.Editing() {
		t.Fatal("clearing search reset matching modes or failed to return to the editor")
	}
	setLogQuery(&m, "[")
	m.logsActivate("logs.reset-filters")
	if m.logs.Filters().Query != "" || m.logs.Filters().CaseSensitive || m.logs.Filters().WholeWord || m.logs.Filters().Regex || m.logs.Filters().Level != 0 || m.logs.Editing() || m.focus != "logs.list" {
		t.Fatal("reset filters did not clear text, level and matching modes")
	}
	if m.runtime.generation != generation || ctx.Err() != nil || m.logs.Reading().Retained != 12 || m.logs.Count(m.locale) != "12" {
		t.Fatal("clearing filters changed capture or lost retained entries")
	}
}
