package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func onboardingReady(t *testing.T, backend memoryBackend, language string) Model {
	t.Helper()
	m := newTestModel(t.Context(), backend, language)
	m, cmd := update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	if m.inlineVersionCtx != nil {
		m, _ = update(m, inlineOperationMsg(t, cmd))
	}
	return m
}

func onboardingDefaultSnapshot() app.Snapshot {
	return app.Snapshot{
		Installed: true, ConfigReady: true, Version: "v1.19.33",
		Service:      service.Status{State: "inactive"},
		Capabilities: app.Capabilities{Scope: "user", Runtime: app.Capability{Supported: true}},
		Mode:         app.ModeStatus{Desired: "rule"},
	}
}

func TestOnboardingInitialMessagesFocusInstallWithoutStartingWork(t *testing.T) {
	for _, language := range []string{"en", "zh-Hans"} {
		for _, size := range [][2]int{{120, 32}, {80, 24}, {60, 20}} {
			for _, order := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
				t.Run(fmt.Sprintf("%s/%dx%d/%v", language, size[0], size[1], order), func(t *testing.T) {
					calls := 0
					b := &fakeBackend{
						resolve: func(context.Context, string, download.Config) (release.Info, error) {
							calls++
							return testRelease(), nil
						},
						install: func(context.Context, app.InstallPlan, download.Config, func(download.Progress)) (app.InstallResult, error) {
							calls++
							return app.InstallResult{}, nil
						},
						control: func(context.Context, string) error { calls++; return nil },
					}
					m := newTestModel(t.Context(), b, language)
					messages := []tea.Msg{
						tea.WindowSizeMsg{Width: size[0], Height: size[1]},
						tea.ColorProfileMsg{Profile: colorprofile.TrueColor},
						m.snapshotCmd(m.id, m.opCtx, true)(),
					}
					var check tea.Cmd
					for _, index := range order {
						var cmd tea.Cmd
						m, cmd = update(m, messages[index])
						if index == 2 {
							check = cmd
						}
					}
					if m.focus != "setup.install" || m.busy || m.inlineVersionCtx == nil || m.wizard.Open || !m.wizard.Inline || calls != 0 {
						t.Fatalf("startup did not focus the read-only inline setup: focus=%s busy=%v wizard=%v calls=%d", m.focus, m.busy, m.wizard.Open, calls)
					}
					assertScreen(t, m, size[0], size[1])
					if hasAction(m.targets, "setup.install") {
						t.Fatal("pending version check retained a clickable Install button")
					}
					findTarget(t, m, "setup.version")
					beforeID := m.id
					m, _ = update(m, special(tea.KeyEnter))
					if m.wizard.Open || m.wizard.Step != core.Source || m.busy || m.inlineVersionCtx == nil || m.id != beforeID || calls != 0 {
						t.Fatalf("pending version check accepted a duplicate install: step=%s busy=%v calls=%d", m.wizard.Step, m.busy, calls)
					}
					m, _ = update(m, inlineOperationMsg(t, check))
					if m.busy || m.wizard.UpdateCheck.LatestVersion != "v1.19.33" || calls != 0 {
						t.Fatal("checking the recommended version resolved, installed or started a core")
					}
					for _, id := range []string{"setup.install", "setup.version", "setup.method"} {
						hit := findTarget(t, m, id)
						painted := ansi.Strip(ansi.Cut(strings.Split(m.screen, "\n")[hit.Y], hit.X, hit.X+hit.W))
						label := m.tr("wizard.download_install")
						switch id {
						case "setup.version":
							label = m.wizard.UpdateCheck.LatestVersion
						case "setup.method":
							label = m.installSelect(id).Label()
						}
						if !strings.Contains(painted, label) {
							t.Fatalf("%s target misses translated label %q: %q", id, label, painted)
						}
					}
				})
			}
		}
	}
}

func TestOnboardingUnknownInstallationDoesNotSuggestFreshSetup(t *testing.T) {
	b := &fakeBackend{snapshotErr: errors.New("installation state is unreadable")}
	m := onboardingReady(t, b, "en")
	if m.snapshotReady || overviewSetupVisible(m.navigationOptions()) || hasAction(m.targets, "core.install") || hasAction(m.targets, "setup.install") {
		t.Fatal("failed state read was presented as a confirmed fresh installation")
	}
	if !strings.Contains(m.failure, "installation state is unreadable") {
		t.Fatal("initial state read failure was hidden")
	}
}

func TestOnboardingShortScreenStartsAtCoreTransfer(t *testing.T) {
	for _, tc := range []struct {
		lang          string
		width, height int
	}{{"zh-Hans", 60, 20}, {"en", 80, 24}} {
		t.Run(tc.lang, func(t *testing.T) {
			m := onboardingReady(t, &fakeBackend{}, tc.lang)
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			m, cmd := update(m, special(tea.KeyEnter))
			m, cmd = update(m, inlineOperationMsg(t, cmd)) // resolve release
			m, _ = update(m, inlineOperationMsg(t, cmd))   // prepare install
			if m.job != "install" || m.focus != "content" || m.scroll != 0 {
				t.Fatalf("install opened at focus=%s scroll=%d job=%s", m.focus, m.scroll, m.job)
			}
			transfer := func(downloaded int64) {
				p := download.Progress{Stage: "download", Downloaded: downloaded, Total: 20 << 20, BytesPerSecond: 2 << 20}
				m, _ = update(m, nextProgressMsg{progressMsg: progressMsg{id: m.id, progress: p, transfers: m.wizard.Transfers.Observe(p, time.Now())}})
			}
			transfer(12 << 20)
			screen := ansi.Strip(m.View().Content)
			for _, want := range []string{"Mihomo", "60%", "12.0 / 20.0 MiB", "2.0 MiB/s"} {
				if !strings.Contains(screen, want) {
					t.Fatalf("default viewport lacks %q:\n%s", want, screen)
				}
			}
			if strings.Contains(m.contextHelp(), "Enter") {
				t.Fatalf("transfer view suggests activating a control: %s", m.contextHelp())
			}
			for _, width := range []int{38, 20, tc.width} {
				m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: tc.height})
				if !strings.Contains(ansi.Strip(m.screen), m.tr("dashboard.setup.coreDownload")) {
					t.Fatalf("%d-column transfer view obscured its heading:\n%s", width, ansi.Strip(m.screen))
				}
			}
			m, _ = update(m, special(tea.KeyEnter)) // repeated Enter in a legacy terminal
			if m.wizard.Cancelling {
				t.Fatal("Enter on the progress view cancelled the install")
			}
			m, _ = update(m, special(tea.KeyEnd))
			scrolled := m.scroll
			transfer(14 << 20)
			m, _ = update(m, key("3"), key("1"))
			if scrolled == 0 || m.scroll != scrolled || m.focus != "content" {
				t.Fatalf("manual scroll %d was lost: scroll=%d focus=%s", scrolled, m.scroll, m.focus)
			}
			m, _ = update(m, special(tea.KeyTab))
			if m.focus != "setup.cancel" || !hasAction(m.targets, "setup.cancel") {
				t.Fatal("Tab failed to focus and reveal the cancel button")
			}
			m, _ = update(m, shiftTab())
			assertFocus(t, m, "content")
			m, _ = update(m, special(tea.KeyEscape))
			if !m.wizard.Cancelling || m.opCtx.Err() == nil {
				t.Fatal("Esc did not cancel from the progress view")
			}
		})
	}
}

func TestOnboardingLateInitialSnapshotPreservesUserNavigation(t *testing.T) {
	m := newTestModel(t.Context(), &fakeBackend{}, "en")
	initial := m.snapshotCmd(m.id, m.opCtx, true)()
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
	m, _ = update(m, key("7"))
	before := m.focus
	m, _ = update(m, initial)
	if m.page != "settings" || m.focus != before || m.wizard.Open {
		t.Fatalf("late initial state took focus from the chosen page: page=%s focus=%s want=%s", m.page, m.focus, before)
	}
	before = m.focus
	m, _ = update(m, resultMsg{id: m.id - 1, hasSnapshot: true, snapshot: onboardingDefaultSnapshot()})
	if m.page != "settings" || m.focus != before || m.snapshot.Installed {
		t.Fatal("stale state result changed the chosen page or installation state")
	}
}

func TestUninstalledOverviewShowsInstallationEvenAfterGuideWasDismissed(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{GuideDismissed: true}}
	m := onboardingReady(t, b, "en")
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
	m, _ = update(m, key("3"))
	if m.page != "profiles" || m.wizard.Open {
		t.Fatal("uninstalled core prevented ordinary page navigation")
	}
	m, _ = update(m, key("1"))
	if !m.inlineInstallVisible() || m.page != "overview" || !hasAction(m.targets, "setup.install") || hasAction(m.contentTargets(), "card.profiles") {
		t.Fatal("returning to Overview did not retain the uninstalled core card")
	}
}

func TestOnboardingDefaultConfigurationNeedsNoSubscriptionOrGuideCompletion(t *testing.T) {
	for _, language := range []string{"en", "zh-Hans"} {
		t.Run(language, func(t *testing.T) {
			calls := 0
			b := &fakeBackend{snapshot: onboardingDefaultSnapshot()}
			b.control = func(_ context.Context, action string) error {
				calls++
				if action != "start" {
					t.Fatalf("unexpected default-configuration action %q", action)
				}
				b.snapshot.Service = service.Status{Active: true, State: "active"}
				b.snapshot.RunningVersion = b.snapshot.Version
				b.snapshot.Mode.Actual, b.snapshot.Mode.Running = b.snapshot.Mode.Desired, true
				b.snapshot.Groups = []controller.Group{{Name: "PROXY", Type: "Selector", Now: "DIRECT", All: []string{"DIRECT", "REJECT"}}}
				return nil
			}
			m := onboardingReady(t, b, language)
			defer m.stopRuntime()
			defer m.stopCoreStatus()
			m.width, m.height = 120, 32
			m.layout()
			body, actions := renderOverview(m.navigationOptions(), dashboardBodyWidth(m.dashboardOptions()))
			plain := ansi.Strip(body)
			if label := m.tr("profiles.add_subscription"); !strings.Contains(plain, label) {
				t.Fatalf("overview did not show the empty selection: missing %q\n%s", label, plain)
			}
			if !hasAction(actions, "card.profiles") {
				t.Fatal("empty subscription card lost its navigation entry")
			}
			if overviewSetupVisible(m.navigationOptions()) || hasAction(actions, "core.install") || !hasAction(actions, "core.toggle") || calls != 0 || m.busy {
				t.Fatal("a subscription or completed guide was required before explicitly starting the built-in configuration")
			}
			m.focus = "core.toggle"
			m.layout()
			m, cmd := update(m, special(tea.KeyEnter))
			if !m.busy || calls != 0 || m.snapshot.Service.Active {
				t.Fatal("explicit Start did not preserve the observed stopped state while waiting for the backend")
			}
			m, _ = update(m, actionCmd(t, cmd)())
			if !m.snapshot.Service.Active || m.busy || calls != 1 || overviewSetupVisible(m.navigationOptions()) {
				t.Fatal("default configuration did not reach ordinary running state after explicit Start")
			}
			body, _ = renderOverview(m.navigationOptions(), dashboardBodyWidth(m.dashboardOptions()))
			plain = ansi.Strip(body)
			for _, label := range []string{m.tr("dashboard.overview.route"), "PROXY → DIRECT"} {
				if !strings.Contains(plain, label) {
					t.Fatalf("normal built-in running strategy missing %q", label)
				}
			}
			if name := profileview.Name(&m.snapshot, m.snapshot.Applied, m.locale); name != m.tr("profiles.none_selected") {
				t.Fatal("starting the core should preserve the empty subscription selection")
			}
		})
	}
}

func TestOnboardingInstallationResultKeepsDefaultReadyAndStopped(t *testing.T) {
	calls := 0
	b := &fakeBackend{control: func(context.Context, string) error { calls++; return nil }}
	b.install = func(_ context.Context, plan app.InstallPlan, _ download.Config, _ func(download.Progress)) (app.InstallResult, error) {
		b.snapshot = onboardingDefaultSnapshot()
		return app.InstallResult{InstalledVersion: plan.Release.Version, Operation: "install"}, nil
	}
	m := confirmModel(t, b)
	m, cmd := activateWizard(m, "install")
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.snapshot.ConfigReady || m.snapshot.Applied != "" || m.snapshot.Service.Active || calls != 0 {
		t.Fatal("installation did not retain the ready, stopped built-in configuration")
	}
	m, _ = activateWizard(m, "done")
	if m.wizard.Open || m.page != "overview" || overviewSetupVisible(m.navigationOptions()) || !hasAction(m.contentTargets(), "core.toggle") || calls != 0 {
		t.Fatal("leaving the installation result required another onboarding step or started the core implicitly")
	}
}

func TestUninstalledOverviewHasOneCoreCardAcrossLanguagesAndSizes(t *testing.T) {
	for _, language := range []string{"en", "zh-Hans"} {
		locale := i18n.New(language)
		for _, size := range [][2]int{{160, 45}, {120, 32}, {100, 20}, {80, 24}, {60, 20}, {30, 12}, {20, 7}, {10, 4}, {1, 1}} {
			t.Run(fmt.Sprintf("%s/%dx%d", language, size[0], size[1]), func(t *testing.T) {
				o := dashboardOptions{Locale: locale, Width: size[0], Height: size[1], Page: "overview", Focus: "core.install"}
				body, _ := renderOverview(o, dashboardBodyWidth(o))
				plain := ansi.Strip(body)
				width := dashboardBodyWidth(o)
				if cards := overviewFrame(o).Page(width).Cards; width >= 4 && (len(cards) != 1 || cards[0].W != width) {
					t.Fatalf("expected one full-width core card, got %+v", cards)
				}
				for _, label := range []string{locale.T("dashboard.overview.route"), locale.T("dashboard.traffic.title")} {
					if strings.Contains(plain, label) {
						t.Fatalf("unavailable dashboard card distracts from initial installation: %q", label)
					}
				}
				screen, hits, _ := renderDashboard(o)
				assertCanvas(t, screen, size[0], size[1])
				assertRegions(t, hits, size[0], size[1])
			})
		}
	}
}
