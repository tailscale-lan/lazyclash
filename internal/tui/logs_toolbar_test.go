package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/logs"
)

func logsToolbarFixture(language string, width int) Model {
	m := redesignedLogsModel(width, 24, 0)
	m.locale = i18n.New(language)
	for index := range 12 {
		message := "other"
		if index%2 == 0 {
			message = "match"
		}
		m.logs.Append(controller.LogEntry{Level: []string{"info", "warning", "error"}[index%3], Message: fmt.Sprintf("%s-%d", message, index)})
	}
	m.layout()
	return m
}

func visibleLogCountPosition(t *testing.T, m Model, count string) (int, int) {
	t.Helper()
	scope := findTarget(t, m, "logs.level")
	line := strings.Split(ansi.Strip(m.screen), "\n")[scope.Y]
	if index := strings.Index(line, count); index >= 0 {
		return ansi.StringWidth(line[:index]), scope.Y
	}
	t.Fatalf("count %q was not visible:\n%s", count, ansi.Strip(m.screen))
	return 0, 0
}

func TestLogsToolbarShowsTotalOrFilteredCount(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{160, 80, 60, 40, 32} {
			t.Run(fmt.Sprint(language, "/", width), func(t *testing.T) {
				m := logsToolbarFixture(language, width)
				defer m.stopRuntime()
				for _, test := range []struct {
					name, query string
					level       int
					regular     bool
					want        string
				}{
					{name: "default", want: "12"},
					{name: "blank with matching modes", query: "  ", regular: true, want: "12"},
					{name: "text", query: "match", want: "6 / 12"},
					{name: "level", level: 2, want: "4 / 12"},
					{name: "intersection", query: "match", level: 2, want: "2 / 12"},
					{name: "invalid expression", query: "[", regular: true, want: "0 / 12"},
				} {
					setLogQuery(&m, test.query)
					changeLogFilters(&m, func(f *logs.Filters) { f.Level, f.Regex = test.level, test.regular })
					m.layout()
					if got := m.logs.Count(m.locale); got != test.want {
						t.Fatalf("%s count: got %q; want %q", test.name, got, test.want)
					}
					x, y := visibleLogCountPosition(t, m, test.want)
					field := findTarget(t, m, "logs.search")
					scope := findTarget(t, m, "logs.level")
					if x < scope.X+scope.W || y >= field.Y && y < field.Y+field.H && x < field.X+field.W && x+ansi.StringWidth(test.want) > field.X {
						t.Fatalf("%s count at %dx%d overlaps controls %+v %+v", test.name, x, y, scope, field)
					}
					plain := ansi.Strip(m.screen)
					if strings.Contains(plain, "匹配 "+test.want) || strings.Contains(plain, "Matched "+test.want) {
						t.Fatalf("%s repeated a prefix before the count:\n%s", test.name, plain)
					}
					if strings.Contains(plain, "Mihomo logs") || strings.Contains(plain, "Mihomo 日志") {
						t.Fatalf("%s restored the removed persistent summary:\n%s", test.name, plain)
					}
					assertScreen(t, m, width, 24)
				}
				setLogQuery(&m, "")
				setLogLevel(&m, 0)
				m.logsActivate("logs.clear")
				m.layout()
				if got := m.logs.Count(m.locale); got != "0" {
					t.Fatalf("unfiltered empty count = %q, want 0", got)
				}
				visibleLogCountPosition(t, m, "0")
			})
		}
	}
}

func TestLogsToolbarCountAndCacheGrowthKeepControlGeometry(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{160, 80, 60, 40, 32} {
			t.Run(fmt.Sprint(language, "/", width), func(t *testing.T) {
				m := logsToolbarFixture(language, width)
				defer m.stopRuntime()
				ctx, generation := m.runtime.ctx, m.runtime.generation
				// Keep the editor open to compare the same layout across empty and non-empty queries.
				m.focus = "logs.search"
				m.layout()
				baseline := map[string]layout.Region{}
				for _, id := range []string{"logs.search", "logs.level"} {
					baseline[id] = findTarget(t, m, id)
				}
				assertStable := func() {
					t.Helper()
					m.layout()
					for id, want := range baseline {
						if got := findTarget(t, m, id); got != want {
							t.Fatalf("filter or cache growth moved %s: got %+v; want %+v", id, got, want)
						}
					}
					if m.runtime.generation != generation || ctx.Err() != nil || !m.runtime.active {
						t.Fatal("local count or display filtering replaced capture")
					}
				}
				setLogQuery(&m, "match")
				assertStable()
				for _, total := range []int{99, 100, logs.RetainedLimit} {
					for m.logs.Reading().Retained < total {
						m.logs.Append(controller.LogEntry{Level: "info", Message: "match incoming"})
					}
					assertStable()
				}
				setLogQuery(&m, "")
				assertStable()
				for level := range 4 {
					setLogLevel(&m, level)
					assertStable()
				}
			})
		}
	}
}

func TestLogsToolbarCountUsesPausedSnapshotWhileLiveCacheGrows(t *testing.T) {
	m := logsToolbarFixture(i18n.English, 80)
	defer m.stopRuntime()
	pauseLogFixture(&m)
	ctx, generation := m.runtime.ctx, m.runtime.generation
	for m.logs.Reading().Retained < logs.RetainedLimit {
		m.logs.Append(controller.LogEntry{Level: "info", Message: "match incoming"})
	}
	if got := m.logs.Count(m.locale); got != "12" || m.logs.Reading().Frozen != 12 || m.logs.Reading().Retained != logs.RetainedLimit {
		t.Fatalf("paused total followed the growing live cache: %q", got)
	}
	setLogQuery(&m, "match")
	if got := m.logs.Count(m.locale); got != "6 / 12" {
		t.Fatalf("paused search counted the live cache: %q", got)
	}
	setLogLevel(&m, 2)
	if m.logs.Count(m.locale) != "2 / 12" || m.runtime.generation != generation || ctx.Err() != nil || !m.logs.Reading().Paused {
		t.Fatal("filtering the paused snapshot changed capture or used live events")
	}
}

func TestLogsClearButtonKeepsScopeInFocusAndHoverHints(t *testing.T) {
	for _, tc := range []struct{ language, label, scope string }{
		{i18n.Chinese, "清空", "清空全部本地日志"},
		{i18n.English, "Clear", "Clear all local logs"},
	} {
		m := logsToolbarFixture(tc.language, 120)
		m.focus = "logs.clear"
		m.layout()
		lines := strings.Split(ansi.Strip(m.screen), "\n")
		hit := findTarget(t, m, m.focus)
		row := lines[hit.Y]
		if !strings.Contains(row, tc.label) || strings.Contains(row, tc.scope) || !strings.Contains(lines[len(lines)-1], tc.scope) {
			t.Errorf("%s: unexpected clear label or hint:\n%s", tc.language, ansi.Strip(m.screen))
		}
		m.focus = "logs.list"
		setLogQuery(&m, "match")
		m.layout()
		m, _ = update(m, tea.MouseMotionMsg{X: hit.X + hit.W/2, Y: hit.Y})
		m, _ = update(m, m.tooltip.generation)
		if m.tooltip.open != hit.ID || !strings.Contains(ansi.Strip(m.screen), tc.scope) {
			t.Errorf("%s: hovering Clear didn't explain its full scope:\n%s", tc.language, ansi.Strip(m.screen))
		}
		m.stopRuntime()
		m.layout()
		if tip := m.tooltip.focused(hit.ID).Tooltip.Text; !strings.Contains(tip, tc.scope) || strings.Contains(tip, "继续采集") || strings.Contains(tip, "Capture continues") {
			t.Errorf("%s: incorrect clear scope after capture stopped: %q", tc.language, tip)
		}
	}
}

func TestLogsPauseSummaryOnlyWhenFooterDoesNotFit(t *testing.T) {
	m := redesignedLogsModel(80, 24, 12)
	defer m.stopRuntime()
	pauseLogFixture(&m)
	for _, height := range []int{24, 7, 16} {
		m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: height})
		header := strings.Contains(headerText(m), m.tr("header.paused"))
		footer := strings.Contains(ansi.Strip(m.screen), m.tr("logs.display_paused"))
		if header != (height == 7) || footer == header {
			t.Fatalf("height %d: expected exactly one paused status:\n%s", height, ansi.Strip(m.screen))
		}
	}
}

func TestLogsCompactToolbarAndReadingStates(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m := redesignedLogsModel(40, 16, 25)
			defer m.stopRuntime()
			m.locale = i18n.New(language)
			m.layout()
			search := findTarget(t, m, "logs.search")
			level := findTarget(t, m, "logs.level")
			list := findTarget(t, m, "logs.list")
			if search.H != 1 || search.Y != level.Y || list.H < 10 || !strings.Contains(ansi.Strip(m.screen), m.tr("logs.recent_count", "25")) ||
				!strings.Contains(ansi.Strip(m.screen), m.tr("logs.clear")) {
				t.Fatalf("compact controls or available reading area regressed:\n%s", ansi.Strip(m.screen))
			}
			m, _ = update(m, special(tea.KeyHome))
			m.logs.Append(make([]controller.LogEntry, logs.RetainedLimit)...)
			m.layout()
			for _, label := range []string{m.tr("logs.browsing"), m.tr("logs.new_count", logs.RetainedLimit), m.tr("logs.recent_count", "200"), m.tr("logs.latest") + " ↓"} {
				if !strings.Contains(ansi.Strip(m.screen), label) {
					t.Fatalf("missing browsing label %q:\n%s", label, ansi.Strip(m.screen))
				}
			}
			if findTarget(t, m, "logs.search") != search {
				t.Fatal("a wider total moved compact search")
			}
			m, _ = clickTarget(t, m, "logs.follow")
			m.logs.Append(make([]controller.LogEntry, logs.RetainedLimit)...)
			m.layout()
			if !strings.Contains(ansi.Strip(m.screen), m.tr("logs.display_paused")+" · "+m.tr("logs.new_count", logs.RetainedLimit)) || strings.Contains(headerText(m), m.tr("header.paused")) {
				t.Fatalf("paused status disappeared, moved, or was duplicated:\n%s", ansi.Strip(m.screen))
			}
			m, _ = click(m, search)
			m, _ = update(m, paste("nothing"))
			if findTarget(t, m, "logs.search").H != 3 || !strings.Contains(ansi.Strip(m.screen), m.tr("logs.filtered_count", 0, logs.RetainedLimit)) {
				t.Fatalf("full search lost its matching count:\n%s", ansi.Strip(m.screen))
			}
		})
	}
}
