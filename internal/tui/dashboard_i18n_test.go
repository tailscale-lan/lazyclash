package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestLocalizedDashboardPreservesCanvasAndActions(t *testing.T) {
	longName := strings.Repeat("自定义代理组中文路径/", 12)
	snapshot := app.Snapshot{
		Installed: true, ConfigReady: true, HasRun: true,
		Version: "v1.19.33", RunningVersion: "v1.19.33", Applied: longName,
		Controller: "http://127.0.0.1:9097", Profiles: []string{"default", longName},
		Groups:  []controller.Group{{Name: longName, Type: "Selector", Now: longName}},
		Service: service.Status{Active: true, State: "active", Linger: true},
		Mode:    app.ModeStatus{Desired: "rule", Actual: "rule", Running: true},
	}
	for _, language := range []string{"en", "zh-Hans"} {
		locale := i18n.New(language)
		for _, size := range [][2]int{{160, 45}, {120, 32}, {100, 28}, {80, 24}, {60, 20}, {30, 12}, {20, 7}, {10, 4}, {1, 1}} {
			for _, page := range prefs.StartPages() {
				t.Run(fmt.Sprintf("%s/%dx%d/%s", language, size[0], size[1], page), func(t *testing.T) {
					m := Model{locale: locale, page: page, snapshot: snapshot}
					o := dashboardOptions{Locale: locale, Width: size[0], Height: size[1], Page: page, Snapshot: snapshot, Header: m.pageHeader()}
					screen, hits, _ := renderDashboard(o)
					assertCanvas(t, screen, size[0], size[1])
					assertRegions(t, hits, size[0], size[1])
					if size[0] >= 100 && size[1] >= 20 {
						rows := strings.Split(screen, "\n")
						for _, hit := range hits {
							if strings.HasPrefix(hit.ID, "nav.") {
								painted := ansi.Strip(ansi.Cut(rows[hit.Y+hit.H/2], hit.X, hit.X+hit.W))
								if !strings.Contains(painted, pageTitle(strings.TrimPrefix(hit.ID, "nav."), locale)) {
									t.Fatalf("navigation action misses its translated label: %s=%q", hit.ID, painted)
								}
							}
						}
					}
				})
			}
		}
	}
}

func TestCompactDashboardJoinsBrandAndLocalizedPageTitle(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		locale := i18n.New(language)
		for _, height := range []int{24, 6} {
			for _, page := range prefs.StartPages() {
				o := dashboardOptions{Locale: locale, Width: 100, Height: height, Page: page}
				screen, _, _ := renderDashboard(o)
				header := ansi.Strip(strings.Split(screen, "\n")[dashboardGeometry(o).HeaderY])
				want := "lazyClash ▎ " + pageTitle(page, locale)
				if !strings.Contains(header, want) {
					t.Errorf("%s/%s at height %d: expected %q in header, got %q", language, page, height, want, header)
				}
			}
		}
	}
}

func TestCompactNerdDashboardKeepsMarkerWithoutPageIcon(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		locale := i18n.New(language)
		for _, page := range prefs.StartPages() {
			o := dashboardOptions{Locale: locale, Width: 100, Height: 24, Page: page, Icons: widget.NerdIcons}
			screen, _, _ := renderDashboard(o)
			header := ansi.Strip(strings.Split(screen, "\n")[dashboardGeometry(o).HeaderY])
			want := "lazyClash ▎ " + pageTitle(page, locale)
			if !strings.Contains(header, want) || strings.Contains(header, o.Icons.Page(page, true)) {
				t.Fatalf("%s/%s: compact Nerd header = %q, want marker title without page icon %q", language, page, header, want)
			}
		}
	}
}

func TestSidebarDashboardTitleKeepsInsetWithoutMarker(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		locale := i18n.New(language)
		for _, page := range prefs.StartPages() {
			o := dashboardOptions{Locale: locale, Width: 160, Height: 45, Page: page}
			screen, _, _ := renderDashboard(o)
			g := dashboardGeometry(o)
			if !g.Sidebar {
				t.Fatal("wide dashboard did not reserve the sidebar")
			}
			header := ansi.Strip(strings.Split(screen, "\n")[g.HeaderY])
			content := ansi.Cut(header, g.HeaderX, g.HeaderX+2+ansi.StringWidth(pageTitle(page, locale)))
			want := "  " + pageTitle(page, locale)
			if content != want || strings.Contains(content, "▎") {
				t.Fatalf("%s/%s: sidebar title = %q, want %q", language, page, content, want)
			}
		}
	}
}

func TestNerdSidebarDashboardTitleUsesSelectedPageIcon(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		locale := i18n.New(language)
		for _, page := range prefs.StartPages() {
			o := dashboardOptions{Locale: locale, Width: 160, Height: 45, Page: page, Icons: widget.NerdIcons}
			screen, _, _ := renderDashboard(o)
			g := dashboardGeometry(o)
			icon := o.Icons.Page(page, true)
			if icon == "" {
				t.Fatalf("%s/%s: missing selected page icon", language, page)
			}
			header := ansi.Strip(strings.Split(screen, "\n")[g.HeaderY])
			want := "  " + icon + o.Icons.LeadingGap() + pageTitle(page, locale)
			content := ansi.Cut(header, g.HeaderX, g.HeaderX+ansi.StringWidth(want))
			if content != want || strings.Contains(content, "▎") {
				t.Fatalf("%s/%s: Nerd sidebar title = %q, want %q", language, page, content, want)
			}
		}
	}
}

func TestLanguageSelectUsesCurrentNativeNameAndDisplayCellHit(t *testing.T) {
	for language, label := range map[string]string{i18n.English: "English ▾", i18n.Chinese: "简体中文 ▾"} {
		for _, width := range []int{20, 30, 56, 80} {
			o := dashboardOptions{Locale: i18n.New(language), LanguagePreference: language, PlainButtons: true}
			block := settings.Interface(o.settingsView(), width)
			assertCanvas(t, strings.Join(block.Lines, "\n"), width, len(block.Lines))
			assertRegions(t, block.Targets, width, len(block.Lines))
			hit := findTarget(t, Model{targets: block.Targets}, "settings.language")
			painted := ansi.Strip(ansi.Cut(block.Lines[hit.Y], hit.X, hit.X+hit.W))
			if !strings.Contains(strings.Join(strings.Fields(painted), " "), label) || ansi.StringWidth(painted) != hit.W {
				t.Fatalf("%s/%d: language target misses label %q: %q", language, width, label, painted)
			}
			if !strings.Contains(ansi.Strip(block.Lines[hit.Y+1]), o.Locale.T("settings.startPage")) {
				t.Fatalf("%s/%d: a hint occupies the row below the language control", language, width)
			}
			o.Busy = true
			if hasAction(settings.Interface(o.settingsView(), width).Targets, "settings.language") {
				t.Fatal("language switching remains clickable during an operation")
			}
		}
	}
}

func TestDashboardTransientMessagesDoNotDependOnTranslatedText(t *testing.T) {
	for _, language := range []string{"en", "zh-Hans"} {
		o := dashboardOptions{Locale: i18n.New(language), Width: 80, Height: 24, Message: "custom idle refresh", MessageTransient: true}
		screen, _, _ := renderDashboard(o)
		if strings.Contains(ansi.Strip(screen), o.Message) {
			t.Fatal("explicitly transient message remained visible")
		}
		o.Message, o.MessageTransient = "State refreshed", false
		o.Notifications = []notice.Item{{ID: 1, Kind: "done", Message: o.Message}}
		screen, _, _ = renderDashboard(o)
		if !strings.Contains(ansi.Strip(screen), o.Message) {
			t.Fatal("message was hidden because of English wording")
		}
	}
}

func TestLocalizedCoreControlsPreserveStateAndSelection(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New("zh-Hans"), Snapshot: app.Snapshot{Installed: true, Service: service.Status{Active: true, State: "active"}}}
	block := overviewFrame(o).Card("overview.card.dashboard.control.core", 56)
	plain := ansi.Strip(strings.Join(block.Lines, "\n"))
	if !hasAction(block.Targets, "core.toggle") || strings.Count(plain, "运行中") != 1 || strings.Count(plain, "停止") != 1 || strings.Contains(plain, "启动") || strings.Contains(plain, "已开启") {
		t.Fatal("core toggle lost its localized running state or stop affordance")
	}
	o.Snapshot.Service.Active = false
	o.Snapshot.Service.State = "unknown"
	block = overviewFrame(o).Card("overview.card.dashboard.control.core", 56)
	plain = ansi.Strip(strings.Join(block.Lines, "\n"))
	if hasAction(block.Targets, "core.toggle") || !strings.Contains(plain, "? 未知") || strings.Contains(plain, "运行中") || strings.Contains(plain, "已开启") || strings.Contains(plain, "启动") || strings.Contains(plain, "停止") {
		t.Fatal("unknown core toggle invented a confirmed state or action")
	}
}
