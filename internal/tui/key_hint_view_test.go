package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
)

func TestKeyHintsPrioritizeContentBeforePinningToggle(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{20, 26, 40, 60, 80, 120} {
			for _, page := range prefs.StartPages() {
				t.Run(fmt.Sprintf("%s/%s/%d", language, page, width), func(t *testing.T) {
					m := ready(&fakeBackend{})
					m.locale, m.page, m.focus = i18n.New(language), page, "content"
					if page == "overview" {
						m.focus = "overview.card.core"
					}
					o := dashboardOptions{Locale: m.locale, Width: width, Height: 24, Page: page, Help: m.contextHelp()}
					screen, _, _ := renderDashboard(o)
					footer := strings.TrimSpace(ansi.Strip(strings.Split(screen, "\n")[23]))
					toggle := m.tr("dashboard.footer.hideHints")
					if width < 54 {
						if footer == "" || footer == toggle || strings.Contains(footer, "…") {
							t.Fatalf("missing compact page command: %q", footer)
						}
						assertCanvas(t, screen, width, 24)
						return
					}
					if strings.Count(footer, toggle) != 1 || strings.Contains(footer, "…") {
						t.Fatalf("toggle missing, duplicated, or hints cut mid-item: %q", footer)
					}
					tail := toggle
					if width >= 40 {
						tail += " · " + m.tr("dashboard.footer.quit")
					}
					if !strings.HasSuffix(footer, tail) {
						t.Fatalf("toggle is not pinned at the right: %q", footer)
					}
					assertCanvas(t, screen, width, 24)
				})
			}
		}
	}
}

func TestOverviewHoverHintFitsBeforeOptionalQuit(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		m := ready(newOverviewPTYBackend("running").fakeBackend)
		m.locale, m.focus, m.hover = i18n.New(lang), "nav.overview", "network.configure"
		want := m.tr("navigation.profiles.click") + " " + m.tr("dashboard.network.configure")
		for _, width := range []int{40, 53, 54, 56, 60, 80} {
			m.width = width
			o := m.dashboardOptions()
			o.Hints = m.contextHints()
			line, _ := dashboardKeyHints(o)
			if !strings.HasPrefix(ansi.Strip(line), want) {
				t.Errorf("%s width %d: %q missing %q", lang, width, ansi.Strip(line), want)
			}
		}
	}
}

func TestKeyHintsPreferActivationAndDropWholeSecondaryHints(t *testing.T) {
	o := dashboardOptions{Width: 40, Help: "s Sort · t Test · ↑↓ Move · Enter Select · / Search · Esc Back · Ctrl+T Hide bar"}
	line, _ := dashboardKeyHints(o)
	footer := ansi.Strip(line)
	if !strings.HasPrefix(footer, "Enter Select") || strings.Contains(footer, "Sort") || strings.Contains(footer, "Test") {
		t.Fatalf("secondary keys displaced the current action: %q", footer)
	}
	o.Width = 80
	line, _ = dashboardKeyHints(o)
	footer = ansi.Strip(line)
	if !strings.HasPrefix(footer, "Enter Select · / Search · ↑↓ Move · Esc Back") {
		t.Fatalf("wider footer did not restore primary hints in order: %q", footer)
	}
	for width := 20; width <= 180; width++ {
		o.Width = width
		line, _ = dashboardKeyHints(o)
		footer = ansi.Strip(line)
		if ansi.StringWidth(footer) != width-4 || strings.Contains(footer, "…") {
			t.Fatalf("width %d has clipped or overflowing hints: %q", width, footer)
		}
		left, _, _ := strings.Cut(footer, "Ctrl+T")
		for _, item := range strings.Split(strings.TrimSpace(left), " · ") {
			if item != "" && !strings.Contains(o.Help, item+" · ") {
				t.Fatalf("width %d retained a partial hint %q in %q", width, item, footer)
			}
		}
	}
}

func TestInstallLanguageHintFitsBetweenFormAndQuit(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m := ready(&fakeBackend{})
		m.locale = i18n.New(language)
		_, destination := m.alternateLanguage()
		o := dashboardOptions{
			Page: "overview", Locale: m.locale, installLanguageName: destination,
			Help: m.tr("dashboard.setup.installHint") + " · " + m.tr("navigation.hints.back"),
		}
		for width := 38; width <= 160; width++ {
			o.Width = width
			line, hit := dashboardKeyHints(o)
			plain := ansi.Strip(line)
			if ansi.StringWidth(plain) != width-4 || strings.Contains(plain, "…") ||
				!strings.Contains(plain, "Enter") || !strings.Contains(plain, "Esc") ||
				hit.ID != frame.InstallLanguageID || ansi.Cut(plain, hit.X, hit.X+hit.W) != "L "+destination ||
				width >= 54 && !strings.HasSuffix(plain, m.tr("dashboard.footer.quit")) ||
				width >= 80 && !strings.Contains(plain, "Tab") ||
				width >= 100 && !strings.Contains(plain, m.tr("dashboard.footer.hideHints")) {
				t.Fatalf("%s at width %d has missing or clipped shortcuts: %q (%+v)", language, width, plain, hit)
			}
		}
	}
}

func TestKeyHintsKeepProxyEntryAndEscapeVisibleInNarrowView(t *testing.T) {
	o := dashboardOptions{
		Page:  "proxies",
		Width: 80,
		Help:  "Enter Select · o Open group · / Search · ↑↓ Move · ←→ Columns · s Sort · Esc Back",
	}
	line, _ := dashboardKeyHints(o)
	if footer := ansi.Strip(line); !strings.HasPrefix(footer, "Enter Select · o Open group · / Search · Esc Back") {
		t.Fatalf("secondary hints displaced the group entry or return shortcuts: %q", footer)
	}
	o.Help = "/ Search · ↑↓ Move · f Locate · ←→ Columns · s Sort · t Test node · T Test group · Esc Back"
	line, _ = dashboardKeyHints(o)
	if footer := ansi.Strip(line); !strings.HasPrefix(footer, "/ Search · Esc Back · f Locate · t Test node") {
		t.Fatalf("secondary hints displaced the locate, node test, or return shortcuts: %q", footer)
	}
	o.Width = 90
	line, _ = dashboardKeyHints(o)
	if footer := ansi.Strip(line); !strings.HasPrefix(footer, "/ Search · Esc Back · f Locate · t Test node · T Test group") {
		t.Fatalf("secondary hints displaced the test or return shortcuts: %q", footer)
	}
}

func TestEditingHintExplainsHowToToggleHints(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, page := range []string{"proxies", "profiles", "connections", "rules", "logs"} {
			m, _ := proxiesModel(t, 80, 24)
			m.locale, m.page, m.width, m.height = i18n.New(language), page, 80, 24
			switch page {
			case "proxies":
				m.focusProxySearch()
			case "profiles":
				m.focus, m.profilesUI.Editing = "profiles.url", true
			case "connections":
				m.focus, m.connections.Editing = "conn.search", true
			case "rules":
				m.focus, m.rules.Editing = "rules.search", true
			case "logs":
				m.logsActivate("logs.search")
			}
			m.layout()
			footer := strings.TrimSpace(ansi.Strip(strings.Split(m.screen, "\n")[23]))
			if !strings.HasSuffix(footer, "Esc → "+m.tr("dashboard.footer.hideHints")) || strings.Contains(footer, m.tr("dashboard.footer.quit")) {
				t.Fatalf("%s/%s: editing advertises a shortcut owned by input: %q", language, page, footer)
			}
		}
	}
}

func TestProxiesHintsDescribeFocusedAction(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m, _ := proxiesModel(t, 160, 40)
		m.locale = i18n.New(language)
		for _, tc := range []struct {
			focus, group, action string
			width                int
		}{
			{"group.0", "", "expand", 160},
			{"group.0", "PROXY", "collapse", 160},
			{"group.0", "PROXY", "back", 80},
			{"group.0", "PROXY", "directory", 32},
			{"node.0.1", "PROXY", "selectNode", 160},
			{"node.1.0", "AUTO", "", 160},
			{"proxies.delay.0.1", "PROXY", "testNode", 160},
			{"proxies.sort.0", "PROXY", "sort", 160},
			{"proxies.test.0", "PROXY", "testGroup", 160},
			{"proxies.back", "PROXY", "back", 160},
			{"proxies.directory", "PROXY", "directory", 160},
			{"proxies.search", "PROXY", "search", 160},
			{"proxies.clear", "PROXY", "clear", 160},
		} {
			setProxyTestGroup(&m, tc.group)
			m.focus, m.width = tc.focus, tc.width
			got := m.contextHelp()
			want := m.tr("navigation.proxies.listBrowse")
			if tc.action != "" {
				want = m.tr("navigation.proxies.action." + tc.action)
			}
			if !strings.HasPrefix(got, want+" · ") {
				t.Fatalf("%s %s width %d advertises the wrong action: %q", language, tc.focus, tc.width, got)
			}
		}
		m.focus = "proxies.test.0"
		setProxyTestProgress(&m, "PROXY", 0, 7, true, false)
		if !strings.HasPrefix(m.contextHelp(), m.tr("navigation.proxies.action.cancelTest")) {
			t.Fatal("running group test did not advertise cancellation")
		}
		m.proxies.Editing = true
		if m.contextHelp() != m.tr("navigation.proxies.searching") {
			t.Fatal("search editing retained node selection hints")
		}
	}
}

func TestProxiesFooterShowsAvailableTestShortcuts(t *testing.T) {
	for _, tc := range []struct {
		language, node, group, cancel string
	}{
		{i18n.English, "t Latency test", "T Group latency test", "T Cancel test"},
		{i18n.Chinese, "t 延迟测试", "T 整组延迟测试", "T 取消延迟测试"},
	} {
		t.Run(tc.language, func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 40)
			defer func() { m.proxies.StopTests() }()
			m.locale = i18n.New(tc.language)
			moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup("AUTO") })
			check := func(node, group, cancel bool) {
				t.Helper()
				m.layout()
				footer := ansi.Strip(strings.Split(m.screen, "\n")[m.height-1])
				if strings.Contains(footer, tc.node) != node || strings.Contains(footer, tc.group) != group || strings.Contains(footer, tc.cancel) != cancel {
					t.Fatalf("wrong test shortcuts at %s: %q", m.focus, footer)
				}
			}

			m.focus = "group.0"
			check(false, true, false)
			m.focus = "proxies.test.0"
			check(false, true, false)
			m.focus = "node.0.1"
			check(true, true, false)
			m.focus = "proxies.delay.0.1"
			check(true, true, false)
			m, _ = update(m, key("t"))
			check(false, true, false)
			m, _ = update(m, key("T"))
			check(false, false, true)
			m.focus = "node.1.0"
			check(false, true, false)
			m.focus = "group.0"
			m, _ = update(m, key("T"))
			check(false, true, false)
		})
	}
}

func TestCompactFooterPrioritizesPageCommandsAndExit(t *testing.T) {
	for _, tc := range []struct {
		page, help string
		want       []string
	}{
		{"proxies", "Enter Expand · / Search · ↑↓ Move · T Test group · Esc Back", []string{"Enter Expand", "/ Search", "Esc"}},
		{"connections", "Enter Details · / Search · ↑↓ Browse · v Closed · p Pause · Esc Navigation", []string{"Enter Details", "/ Search", "p Pause", "Esc"}},
		{"connections", "Enter 详情 · / 搜索 · ↑↓ 浏览 · p 暂停 · Esc 导航", []string{"Enter 详情", "/ 搜索", "p 暂停", "Esc"}},
		{"logs", "/ Search · Ctrl+R Reconnect · ↑↓ Browse · End Latest · f Resume · Esc Back", []string{"/ Search", "End Latest", "f Resume", "Esc"}},
		{"rules", "→ Open group · / Search · ↑↓ Browse · ←/Esc Back", []string{"→ Open group", "/ Search", "Esc"}},
	} {
		o := dashboardOptions{Page: tc.page, Width: 40, Help: tc.help}
		line, hit := dashboardKeyHints(o)
		plain := ansi.Strip(line)
		for _, part := range tc.want {
			if !strings.Contains(plain, part) {
				t.Errorf("%s missing %q in %q", tc.page, part, plain)
			}
		}
		if ansi.StringWidth(plain) != 36 {
			t.Errorf("unexpected width in %q", plain)
		}
		if tc.page == "proxies" && (hit.ID != "proxies.search-hint" || ansi.Cut(plain, hit.X, hit.X+hit.W) != "/ Search") {
			t.Errorf("compact search shortcut lost its action: %+v in %q", hit, plain)
		}
	}
}

func TestFooterCombinesOnlyAvailableAliases(t *testing.T) {
	for _, tc := range []struct{ page, help, want string }{
		{"proxies", "Enter 延迟测试 · Tab 控件 · t 延迟测试 · T 整组延迟测试", "Enter/t 延迟测试 · Tab 控件 · T 整组延迟测试"},
		{"proxies", "Enter Group latency test · Tab Controls · T Group latency test", "Enter/T Group latency test · Tab Controls"},
		{"proxies", "Enter 取消延迟测试 · T 取消延迟测试", "Enter/T 取消延迟测试"},
		{"logs", "f 暂停 · 空格 暂停", "f/空格 暂停"},
		{"logs", "f Resume · Space Resume", "f/Space Resume"},
		{"logs", "Enter 恢复 · f 恢复", "Enter/f 恢复"},
		{"logs", "Enter Latest · End Latest · f Pause", "Enter/End Latest · f Pause"},
		{"connections", "Enter Pause · p Pause", "Enter/p Pause"},
		{"connections", "Enter 已关闭 · v 活动中", "Enter 已关闭 · v 活动中"},
		{"connections", "Enter 排序 · s 排序", "Enter/s 排序"},
		{"overview", "Enter 控件 · Tab 控件", "Enter 控件 · Tab 控件"},
	} {
		o := dashboardOptions{Page: tc.page, Width: 160, Help: tc.help, Locale: i18n.New(i18n.Chinese)}
		line, _ := dashboardKeyHints(o)
		left, _, _ := strings.Cut(ansi.Strip(line), "Ctrl+T")
		if got := strings.TrimSpace(left); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.page, got, tc.want)
		}
	}
}

func TestCombinedFooterKeysFitAndPreserveSearch(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		m, _ := proxiesModel(t, 160, 40)
		m.locale = i18n.New(lang)
		setProxyTestGroup(&m, "")
		m.focus = "group.0"
		hints := m.contextHints()
		original := hints.String()
		for width := 20; width <= 160; width++ {
			o := dashboardOptions{Page: "proxies", Width: width, Locale: m.locale, Hints: hints}
			line, hit := dashboardKeyHints(o)
			footer := ansi.Strip(line)
			if !strings.HasPrefix(footer, "Enter") || strings.Contains(footer, "Enter Enter") ||
				ansi.StringWidth(footer) != width-4 || hints.String() != original {
				t.Fatalf("%s/%d: invalid group entry or hints changed: %q", lang, width, footer)
			}
			if width >= 30 && !strings.HasPrefix(footer, "Enter/o ") || (width < 54 || width >= 90) && !strings.Contains(footer, "Esc") {
				t.Fatalf("%s/%d: lost combined entry or return: %q", lang, width, footer)
			}
			if strings.Contains(footer, m.tr("navigation.proxies.searchKey")) &&
				(hit.ID != "proxies.search-hint" || ansi.Cut(footer, hit.X, hit.X+hit.W) != m.tr("navigation.proxies.searchKey")) {
				t.Fatalf("%s/%d: misplaced search hit %+v in %q", lang, width, hit, footer)
			}
		}
	}
}
