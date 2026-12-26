package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func startFailedInlineLookup(t *testing.T, b *fakeBackend, width int) Model {
	t.Helper()
	m := newTestModel(t.Context(), b, "zh-Hans")
	m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 32})
	m, query := update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	m, _ = update(m, inlineOperationMsg(t, query))
	if m.wizard.FailedKind != "install-check" || m.focus != "setup.resolve" {
		t.Fatalf("initial check did not reach focused Retry: error=%q focus=%q", m.wizard.Problem, m.focus)
	}
	return m
}

func TestInlineVersionFailureRecoveryActions(t *testing.T) {
	for _, tc := range []struct {
		name, detail string
		width        int
	}{
		{"offline", "fixture network unreachable", 160},
		{"restricted", "fixture proxy refused the connection", 42},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var routes []string
			b := &fakeBackend{checkUpdate: func(_ context.Context, _ mihomo.Channel, cfg download.Config) (app.CoreUpdateCheck, error) {
				routes = append(routes, cfg.Normalized().Method)
				return app.CoreUpdateCheck{}, errors.New(tc.detail)
			}}
			m := startFailedInlineLookup(t, b, tc.width)
			if tc.name == "offline" {
				m, _ = clickTarget(t, m, "setup.change-route")
				if m.focus != "setup.method" || m.menu.IsOpen() {
					t.Fatal("Change download method did not focus its selector")
				}
				m, _ = update(m, special(tea.KeyEnter), special(tea.KeyEnd), special(tea.KeyEnter))
				m, _ = activateWizard(m, "method-proxy")
				m, _ = update(m, special(tea.KeyTab), paste("socks5://127.0.0.1:1080"))
				var cmd tea.Cmd
				m, cmd = activateWizard(m, "save-network")
				m, cmd = update(m, inlineOperationMsg(t, cmd))
				m, _ = update(m, inlineOperationMsg(t, cmd))
				if len(routes) != 2 || routes[1] != download.MethodProxy || m.focus != "setup.resolve" || m.inlineCanInstall() {
					t.Fatalf("failed recheck on new route: routes=%v, focus=%q", routes, m.focus)
				}
			}
			body, _ := m.inlineInstallBody(dashboardBodyWidth(m.dashboardOptions()))
			screen := ansi.Strip(body)
			if !strings.Contains(screen, "版本查询失败") || strings.Contains(screen, tc.detail) {
				t.Fatalf("unexpected lookup failure:\n%s", screen)
			}
			for _, label := range []string{"更改下载方式", "填写内核路径", "重试"} {
				if strings.Count(screen, label) != 1 {
					t.Fatalf("expected one %q recovery action:\n%s", label, screen)
				}
			}
			backTab := shiftTab()
			for _, id := range []string{"setup.choose-file", "setup.change-route"} {
				m, _ = update(m, backTab)
				assertFocus(t, m, id)
			}
			var previous layout.Region
			for _, id := range []string{"setup.change-route", "setup.choose-file", "setup.resolve"} {
				if previous.ID != "" {
					m, _ = update(m, special(tea.KeyTab))
				}
				target := findTarget(t, m, id)
				if m.focus != id || target.Y < previous.Y || target.Y == previous.Y && target.X < previous.X+previous.W {
					t.Fatalf("Tab focus %q or visual order differs: %+v then %+v", m.focus, previous, target)
				}
				previous = target
			}
			m, _ = clickTarget(t, m, "setup.choose-file")
			if !m.wizard.LocalMode || !m.wizard.Local.Focused() || m.focus != "setup.local" || m.wizard.Problem != "" {
				t.Fatal("Enter core path did not open a clean, focused executable path field")
			}
			m, _ = update(m, paste("/tmp/mihomo"))
			if m.busy || !m.inlineCanInstall() || hasAction(m.contentTargets(), "setup.resolve") {
				t.Fatal("local file could not be selected independently of the failed query")
			}
		})
	}
}

func TestInlineFailedLookupRechecksOnlyAfterSavingChangedRoute(t *testing.T) {
	var routes []string
	b := &fakeBackend{
		prefs: prefs.Values{Network: download.Config{Method: download.MethodDirect}},
		checkUpdate: func(_ context.Context, channel mihomo.Channel, cfg download.Config) (app.CoreUpdateCheck, error) {
			routes = append(routes, cfg.Method)
			if cfg.Method == download.MethodDirect {
				return app.CoreUpdateCheck{}, errors.New("direct connection unavailable")
			}
			return app.CoreUpdateCheck{LatestVersion: "v1.19.33", Channel: channel}, nil
		},
	}
	m := startFailedInlineLookup(t, b, 120)
	openRoute := func() {
		t.Helper()
		m, _ = clickTarget(t, m, "setup.method")
		if !m.menu.SelectOpen("setup.method") {
			t.Fatal("Change download method did not focus its selector")
		}
		m, _ = update(m, special(tea.KeyEnd), special(tea.KeyEnter))
		if !m.downloads.Open {
			t.Fatal("Change download method did not open download settings")
		}
	}
	openRoute()
	m, _ = activateWizard(m, "method-proxy")
	m, _ = update(m, special(tea.KeyEscape))
	if m.busy || m.downloads.Open || m.wizard.FailedKind != "install-check" {
		t.Fatal("cancelling discarded the lookup failure or started another check")
	}
	openRoute()
	m, cmd := activateWizard(m, "save-network")
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if m.busy || m.downloads.Open || m.wizard.FailedKind != "install-check" {
		t.Fatal("saving the original route should return to the failed check")
	}
	openRoute()
	m, _ = activateWizard(m, "method-proxy")
	m, _ = update(m, special(tea.KeyTab), paste("socks5://127.0.0.1:1080"))
	m, cmd = activateWizard(m, "save-network")
	m, cmd = update(m, inlineOperationMsg(t, cmd))
	if m.busy || m.inlineVersionCtx == nil || m.downloads.Open || m.wizard.InstallRequested {
		t.Fatal("saving the new route did not start a read-only check")
	}
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if len(routes) != 2 || routes[0] != download.MethodDirect || routes[1] != download.MethodProxy || !m.inlineCanInstall() || m.busy {
		t.Fatalf("unexpected query routes %v or install readiness after recovery", routes)
	}
}

func TestInlineSuccessfulVersionRetryKeepsFocusOnAvailableControl(t *testing.T) {
	for _, focus := range []string{"setup.resolve", "setup.version"} {
		t.Run(focus, func(t *testing.T) {
			checks := 0
			b := &fakeBackend{checkUpdate: func(context.Context, mihomo.Channel, download.Config) (app.CoreUpdateCheck, error) {
				checks++
				if checks == 1 {
					return app.CoreUpdateCheck{}, errors.New("version unavailable")
				}
				return app.CoreUpdateCheck{LatestVersion: "v1.19.33"}, nil
			}}
			m := startFailedInlineLookup(t, b, 120)
			m, retry := update(m, special(tea.KeyEnter))
			if m.busy || m.inlineVersionCtx == nil || m.focus != "setup.install" || m.inlineCanInstall() || hasAction(m.contentTargets(), "setup.resolve") {
				t.Fatal("retry did not return to the pending check with its recovery controls hidden")
			}
			want := "setup.install"
			if focus == "setup.version" {
				m, _ = clickTarget(t, m, focus)
				m, _ = update(m, special(tea.KeyEscape))
				want = focus
			}
			m, _ = update(m, inlineOperationMsg(t, retry))
			if checks != 2 || m.focus != want || !m.inlineCanInstall() || hasAction(m.contentTargets(), "setup.resolve") {
				t.Fatalf("successful retry: checks=%d, focus=%q, want=%q", checks, m.focus, want)
			}
		})
	}
}

func TestPendingInstallLookupShowsStatusAndKeepsLocalOptionAvailable(t *testing.T) {
	m := newTestModel(t.Context(), &fakeBackend{}, "zh-Hans")
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
	m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	ctx := m.inlineVersionCtx
	if m.busy || m.inlineVersionCtx == nil {
		t.Fatal("expected a pending version query")
	}
	body, targets := m.inlineInstallBody(dashboardBodyWidth(m.dashboardOptions()))
	screen := ansi.Strip(body)
	if !strings.Contains(screen, m.tr("dashboard.setup.checking")) {
		t.Fatalf("missing query status:\n%s", screen)
	}
	for _, label := range []string{"更改下载方式", "填写内核路径", "重试"} {
		if strings.Contains(screen, label) {
			t.Fatalf("pending query showed recovery action %q:\n%s", label, screen)
		}
	}
	for _, hidden := range []string{"setup.change-route", "setup.choose-file", "setup.resolve"} {
		if hasAction(targets, hidden) || hasAction(m.focusTargets(), hidden) {
			t.Fatalf("pending query left a mouse or keyboard target for %s", hidden)
		}
	}

	m, _ = clickTarget(t, m, "setup.version")
	if !m.menu.IsOpen() || len(m.menu.Items()) == 0 || m.menu.Items()[0].Label != m.tr("dashboard.setup.stable") || !m.menu.Items()[0].Checked {
		t.Fatalf("pending lookup lost the stable version choice: %+v", m.menu.Items())
	}
	m, _ = update(m, special(tea.KeyEnd), special(tea.KeyEnter))
	m, _ = update(m, inlineVersionMsg{ctx: ctx, check: app.CoreUpdateCheck{LatestVersion: "late"}})
	if m.busy || ctx.Err() == nil || m.wizard.UpdateCheck.LatestVersion != "" || !m.wizard.LocalMode || m.focus != "setup.local" {
		t.Fatal("selecting a local executable during lookup did not isolate and focus the path editor")
	}
	body, targets = m.inlineInstallBody(dashboardBodyWidth(m.dashboardOptions()))
	screen = ansi.Strip(body)
	for _, label := range []string{m.tr("dashboard.setup.source"), m.tr("dashboard.setup.file"), m.tr("dashboard.setup.coreFile"), "/usr/local/bin/mihomo"} {
		if !strings.Contains(screen, label) {
			t.Fatalf("local form is missing %q:\n%s", label, screen)
		}
	}
	if !hasAction(targets, "setup.local") || hasAction(targets, "setup.method") {
		t.Fatalf("local source has unexpected controls: %+v", targets)
	}
}

func TestSpecificInstallVersionIsIndependentOfLatestLookup(t *testing.T) {
	var tags []string
	b := &fakeBackend{checkUpdate: func(context.Context, mihomo.Channel, download.Config) (app.CoreUpdateCheck, error) {
		return app.CoreUpdateCheck{}, errors.New("unreachable")
	}, resolve: func(_ context.Context, tag string, _ download.Config) (release.Info, error) {
		tags = append(tags, tag)
		return release.Info{}, errors.New("unknown tag")
	}}
	m := startFailedInlineLookup(t, b, 120)
	m, query := clickTarget(t, m, "setup.resolve")
	late := inlineOperationMsg(t, query)
	m, _ = clickTarget(t, m, "setup.version")
	m, _ = update(m, special(tea.KeyDown), special(tea.KeyEnter))
	m, _ = update(m, late)
	if !m.wizard.Specific || m.focus != "setup.version-input" || m.busy || m.wizard.Problem != "" {
		t.Fatal("selected tag inherited the latest version lookup")
	}
	m, _ = update(m, paste("v1.19.33"))
	if !m.inlineCanInstall() || hasAction(m.contentTargets(), "setup.resolve") {
		t.Fatal("tag installation still requires latest version discovery")
	}
	m, resolve := update(m, special(tea.KeyEnter))
	if m.job != "resolve" || !m.wizard.InstallRequested {
		t.Fatal("submitting a tag did not resolve that release")
	}
	m, _ = update(m, inlineOperationMsg(t, resolve))
	m, _ = update(m, special(tea.KeyBackspace), key("4"))
	if !m.inlineCanInstall() || m.wizard.FailedKind != "" {
		t.Fatal("editing the failed tag did not enable the new selection")
	}
	m, resolve = update(m, special(tea.KeyEnter))
	m, _ = update(m, inlineOperationMsg(t, resolve))
	if !slices.Equal(tags, []string{"v1.19.33", "v1.19.34"}) {
		t.Fatalf("resolution reused a stale tag: %v", tags)
	}
}

func TestInlineInstallRetriesOnlyFailedStep(t *testing.T) {
	for _, tc := range []struct {
		failed             string
		local, changeRoute bool
		want               []string
	}{
		{"check", false, false, []string{"check", "check", "resolve", "prepare", "install"}},
		{"resolve", false, false, []string{"resolve", "resolve", "prepare", "install"}},
		{"prepare", false, false, []string{"resolve", "prepare", "prepare", "install"}},
		{"prepare", true, false, []string{"prepare", "prepare", "install"}},
		{"install", false, true, []string{"resolve", "prepare", "install", "install"}},
	} {
		t.Run(strings.Join(tc.want, "-"), func(t *testing.T) {
			var calls []string
			record := func(stage string) error {
				first := !slices.Contains(calls, stage)
				calls = append(calls, stage)
				if stage == tc.failed && first {
					return errors.New("fixture unavailable")
				}
				return nil
			}
			r := testRelease()
			b := &fakeBackend{}
			b.checkUpdate = func(context.Context, mihomo.Channel, download.Config) (app.CoreUpdateCheck, error) {
				return app.CoreUpdateCheck{LatestVersion: r.Version}, record("check")
			}
			b.resolve = func(_ context.Context, tag string, _ download.Config) (release.Info, error) {
				if tag != r.Version {
					t.Fatalf("resolved %q, want pinned %q", tag, r.Version)
				}
				return r, record("resolve")
			}
			b.prepare = func(_ context.Context, release release.Info, path string, _ bool) (app.InstallPlan, error) {
				if tc.local && path != "/tmp/mihomo" || !tc.local && release != r {
					t.Fatalf("lost the selected source: %+v, %q", release, path)
				}
				return app.InstallPlan{Operation: "install", Release: r, Local: path}, record("prepare")
			}
			b.install = func(_ context.Context, p app.InstallPlan, cfg download.Config, _ func(download.Progress)) (app.InstallResult, error) {
				if tc.changeRoute && slices.Contains(calls, "install") && cfg.Method != download.MethodProxy {
					t.Fatalf("retry used stale route %q", cfg.Method)
				}
				err := record("install")
				b.snapshot.Installed = err == nil
				return app.InstallResult{InstalledVersion: p.Release.Version}, err
			}
			m := ready(b)
			m.noColor, m.colorProfile = false, colorprofile.TrueColor
			m.wizard.LocalMode = tc.local
			m.wizard.Local.SetValue("/tmp/mihomo")
			m.wizard.UpdateCheck.LatestVersion = r.Version
			if tc.failed == "check" {
				m.wizard.UpdateCheck.LatestVersion = ""
			}
			// Exercise explicit installation even when it needs version discovery.
			cmd := m.requestInstall()
			for m.busy {
				m, cmd = update(m, inlineOperationMsg(t, cmd))
			}
			if m.wizard.Problem == "" {
				t.Fatal("expected the injected failure")
			}
			action := "setup.resolve"
			if m.wizard.Step == core.Result {
				action = "setup.retry"
			}
			if tc.failed == "resolve" || tc.failed == "prepare" {
				expectActionFill(t, m, action, m.tr("wizard.retry"), theme.PrimaryButtonBackground)
				if !tc.local {
					expectActionFill(t, m, "setup.network", m.tr("dashboard.setup.changeRoute"), theme.ButtonSecondaryBackground)
				}
			}
			if tc.changeRoute {
				m.inlineInstallActivate("setup.job-route")
				m.downloads.Draft = download.Config{Method: download.MethodProxy, ProxyURL: "http://localhost:3128"}
				m, cmd = activateWizard(m, "save-network")
				m, _ = update(m, inlineOperationMsg(t, cmd))
				if m.busy || m.wizard.Step != core.Result || m.wizard.FailedKind != "install" {
					t.Fatal("saving the route forgot the failed step or began installation")
				}
			}
			cmd = m.inlineInstallActivate(action)
			for m.busy {
				m, cmd = update(m, inlineOperationMsg(t, cmd))
			}
			if !slices.Equal(calls, tc.want) || m.completedInstall == nil {
				t.Fatalf("calls %v, want %v; finished at %s", calls, tc.want, m.wizard.Step)
			}
		})
	}
}

func TestInstallRetryRechecksChangedPlanBeforeReplacement(t *testing.T) {
	b := &fakeBackend{}
	m := ready(b)
	m.wizard.Release = testRelease()
	m.wizard.Plan = app.InstallPlan{Release: m.wizard.Release, Operation: "install"}
	m.wizard.Step, m.focus = core.Installing, "content"
	updated := onboardingDefaultSnapshot()
	b.prepare = func(_ context.Context, release release.Info, _ string, _ bool) (app.InstallPlan, error) {
		if release != testRelease() {
			t.Fatalf("preflight lost the selected release: %+v", release)
		}
		return app.InstallPlan{Release: release, ExistingVersion: updated.Version, Operation: "update"}, nil
	}
	m, _ = update(m, wizardMsg{id: m.id, kind: "install", snapshot: updated, hasSnapshot: true,
		err: diag.New("diagnostic.install.preflightChanged", "installation changed")})
	cmd := m.inlineInstallActivate("setup.retry")
	if m.job != "prepare" || !m.inlineInstallVisible() {
		t.Fatalf("changed plan reused after retry: job %q", m.job)
	}
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if m.busy || !m.inlineInstallVisible() || m.wizard.Step != core.Confirm || m.focus != "setup.back" {
		t.Fatalf("external installation lost its review: step %s, focus %q", m.wizard.Step, m.focus)
	}
}
