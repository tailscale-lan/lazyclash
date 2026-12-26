package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/panels/downloads"
)

func inlineOperationMsg(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	for {
		if cmd == nil {
			t.Fatal("operation command is missing")
		}
		msg := cmd()
		batch, ok := msg.(tea.BatchMsg)
		if !ok {
			return msg
		}
		if len(batch) == 0 {
			t.Fatal("operation batch is empty")
		}
		cmd = batch[0]
	}
}

func TestInlineStartupChecksOnceAndPreservesLateNavigation(t *testing.T) {
	for _, leaveBefore := range []bool{false, true} {
		t.Run(fmt.Sprint(leaveBefore), func(t *testing.T) {
			checks, writes := 0, 0
			b := &fakeBackend{checkUpdate: func(ctx context.Context, channel mihomo.Channel, _ download.Config) (app.CoreUpdateCheck, error) {
				checks++
				return app.CoreUpdateCheck{LatestVersion: "v1.19.33", Channel: channel, CheckedAt: time.Now()}, ctx.Err()
			}, install: func(context.Context, app.InstallPlan, download.Config, func(download.Progress)) (app.InstallResult, error) {
				writes++
				return app.InstallResult{}, nil
			}}
			m := newTestModel(t.Context(), b, "en")
			initial := m.snapshotCmd(m.id, m.opCtx, true)()
			m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
			if leaveBefore {
				m, _ = update(m, key("7"))
			}
			previous := m.focus
			m, cmd := update(m, initial)
			if leaveBefore {
				if m.page != "settings" || m.focus != previous || m.busy || m.wizard.Open {
					t.Fatal("late initial state took ownership of navigation")
				}
				m, cmd = update(m, key("1"))
			}
			if !m.wizard.Inline || m.wizard.Open || m.busy || m.inlineVersionCtx == nil || m.inlineCanInstall() {
				t.Fatal("initial inline state did not perform only a read-only version check")
			}
			if !leaveBefore && m.focus != "setup.install" {
				t.Fatalf("default focus is %q", m.focus)
			}
			m, _ = update(m, key("2"))
			previous = m.focus
			m, _ = update(m, inlineOperationMsg(t, cmd))
			if checks != 1 || writes != 0 || m.busy || m.page != "proxies" || m.focus != previous {
				t.Fatal("read-only result installed a core or stole navigation")
			}
			m, _ = update(m, key("1"))
			m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
			if m.busy || checks != 1 || !m.inlineCanInstall() {
				t.Fatal("returning to the region duplicated its check")
			}
		})
	}
}

func TestInlineCheckFailureDisablesInstallAndRetriesInPlace(t *testing.T) {
	checks := 0
	b := &fakeBackend{checkUpdate: func(context.Context, mihomo.Channel, download.Config) (app.CoreUpdateCheck, error) {
		checks++
		if checks == 1 {
			return app.CoreUpdateCheck{}, errors.New("version unavailable")
		}
		return app.CoreUpdateCheck{LatestVersion: "v1.19.33", Channel: mihomo.ChannelStable}, nil
	}}
	m := newTestModel(t.Context(), b, "en")
	m, cmd := update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if m.inlineCanInstall() || m.wizard.Problem == "" || m.focus != "setup.resolve" || m.inlineInstallActivate("setup.install") != nil {
		t.Fatal("failed version check exposed an executable installation")
	}
	m, cmd = activateWizard(m, "resolve")
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if checks != 2 || !m.inlineCanInstall() || m.wizard.Open || m.wizard.Problem != "" {
		t.Fatal("inline retry did not recover the same installation region")
	}
}

func TestInlineFailureFocusPreservesOptionsAndRevealsLocalInput(t *testing.T) {
	t.Run("selected-options", func(t *testing.T) {
		m := ready(&fakeBackend{})
		m.checkInstallVersion()
		m.focus = "setup.version"
		m, _ = update(m, inlineVersionMsg{ctx: m.inlineVersionCtx, err: errors.New("check failed")})
		assertFocus(t, m, "setup.version")
	})
	t.Run("local-preflight", func(t *testing.T) {
		m := ready(&fakeBackend{})
		m.wizard.LocalMode = true
		m.wizard.Local.SetValue("/tmp/mihomo")
		m, _ = activateWizard(m, "install")
		m, _ = update(m, wizardMsg{id: m.id, kind: "prepare", err: errors.New("invalid executable")})
		if m.busy || m.focus != "setup.local" || !hasAction(m.targets, "setup.local") || !m.wizard.Local.Focused() {
			t.Fatal("local preflight failure did not reveal its editable source")
		}
	})
}

func TestInlineFailedCheckHasUniqueKeyboardTargets(t *testing.T) {
	m := newTestModel(t.Context(), &fakeBackend{}, "en")
	m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	m, _ = update(m, inlineVersionMsg{ctx: m.inlineVersionCtx, err: errors.New("fixture check failed")})
	seen := make(map[string]bool)
	for _, target := range m.contentTargets() {
		if seen[target.ID] {
			t.Fatalf("failed-check view repeats keyboard target %s", target.ID)
		}
		seen[target.ID] = true
	}
	visited := make(map[string]bool)
	for range len(m.focusTargets()) {
		m, _ = update(m, special(tea.KeyTab))
		visited[m.focus] = true
	}
	for _, id := range []string{"setup.version", "setup.change-route", "setup.choose-file", "setup.resolve", "setup.method"} {
		if !visited[id] {
			t.Fatalf("Tab navigation cannot reach %s after a failed check", id)
		}
	}
}

func TestInlineFailedBackgroundCheckEntersRetryFromNavigation(t *testing.T) {
	for _, navigateBeforeSnapshot := range []bool{false, true} {
		t.Run(fmt.Sprint(navigateBeforeSnapshot), func(t *testing.T) {
			m := newTestModel(t.Context(), &fakeBackend{}, "en")
			if navigateBeforeSnapshot {
				m, _ = update(m, special(tea.KeyEscape))
			}
			m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
			if !navigateBeforeSnapshot {
				m, _ = update(m, special(tea.KeyEscape))
			}
			if m.focus != "menu" && m.focus != "nav.overview" {
				t.Fatal("fixture did not return to navigation")
			}
			// At the default compact size Escape focuses the menu. Enter first
			// opens that navigation group; the next Enter enters its content.
			m, _ = update(m, inlineVersionMsg{ctx: m.inlineVersionCtx, err: errors.New("fixture check failed")})
			if m.focus != "menu" && m.focus != "nav.overview" {
				t.Fatal("background check failure took focus from navigation")
			}
			if m.focus == "menu" {
				m, _ = update(m, special(tea.KeyEnter))
			}
			id := m.id
			m, _ = update(m, special(tea.KeyEnter))
			if m.focus != "setup.resolve" || m.busy || m.id != id {
				t.Fatal("returning to content focused disabled Install or activated Retry")
			}
			m, _ = update(m, special(tea.KeyEnter))
			if m.busy || m.inlineVersionCtx == nil || m.id != id {
				t.Fatal("focused Retry did not perform an explicit new check")
			}
			m.stopInlineVersionCheck()
		})
	}
}

func TestInlinePendingQueryDoesNotTrapAlternativeSetupShortcuts(t *testing.T) {
	for _, shortcut := range []string{"a", "n", "b", "i"} {
		t.Run(shortcut, func(t *testing.T) {
			m := newTestModel(t.Context(), &fakeBackend{}, "en")
			m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
			ctx := m.inlineVersionCtx
			m, _ = update(m, key(shortcut))
			interrupted := shortcut == "b" || shortcut == "n"
			if (ctx.Err() != nil) != interrupted || m.wizard.InstallRequested {
				t.Fatal("the alternative setup action interrupted the wrong query or retained installation authorization")
			}
			if interrupted {
				m, _ = update(m, inlineVersionMsg{ctx: ctx, check: app.CoreUpdateCheck{LatestVersion: "stale"}})
				if m.wizard.UpdateCheck.LatestVersion == "stale" {
					t.Fatal("cancelled query replaced the alternative setup state")
				}
			}
			switch shortcut {
			case "a":
				if m.page != "profiles" || m.focus != "profiles.install" || m.form != "" || m.busy {
					t.Fatal("import shortcut did not open the installation guidance")
				}
			case "n":
				if !m.downloads.Open || m.busy {
					t.Fatal("pending query swallowed download settings")
				}
			case "b":
				if !m.wizard.LocalMode || m.focus != "setup.local" || m.busy {
					t.Fatal("pending query swallowed the local executable shortcut")
				}
			case "i":
				if m.busy || m.inlineVersionCtx != ctx || m.wizard.Open {
					t.Fatal("explicit install shortcut did not preserve the inline check")
				}
				m.stopInlineVersionCheck()
			}
		})
	}
}

func TestInlineInstallKeepsResultUntilUserReturnsToOverview(t *testing.T) {
	starts, installs := 0, 0
	b := &fakeBackend{control: func(_ context.Context, action string) error {
		starts++
		if action != "start" {
			t.Fatal(action)
		}
		return nil
	}}
	b.install = func(_ context.Context, plan app.InstallPlan, _ download.Config, report func(download.Progress)) (app.InstallResult, error) {
		installs++
		report(download.Progress{Stage: "download", Downloaded: 5, Total: 10})
		b.snapshot = onboardingDefaultSnapshot()
		return app.InstallResult{InstalledVersion: plan.Release.Version}, nil
	}
	m := ready(b)
	m.width, m.height = 120, 32
	m.layout()
	m, cmd := clickTarget(t, m, "setup.install")
	for _, job := range []string{"resolve", "prepare", "install"} {
		if m.job != job || m.wizard.Open || m.wizard.Step == core.Confirm {
			t.Fatalf("unexpected %s state: job=%s step=%s", job, m.job, m.wizard.Step)
		}
		if job == "install" {
			m, _ = update(m, key("7"))
			if m.page != "settings" || !m.busy {
				t.Fatal("installation prevented browsing another page")
			}
		}
		m, cmd = update(m, inlineOperationMsg(t, cmd))
	}
	if installs != 1 || starts != 0 || !m.snapshot.Installed || m.page != "settings" || m.wizard.Step != core.Result {
		t.Fatal("background installation started the core or changed the current page")
	}
	m, _ = update(m, key("1"))
	if !m.inlineInstallVisible() || m.focus != "setup.start" || hasAction(m.contentTargets(), "core.toggle") {
		t.Fatal("returning to the overview lost the pending install result")
	}
	m, _ = update(m, resultMsg{id: m.id, hasSnapshot: true, snapshot: b.snapshot})
	if !m.inlineInstallVisible() || !hasAction(m.contentTargets(), "setup.start") {
		t.Fatal("refreshing the installed snapshot dismissed the pending result")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if starts != 0 || m.busy || m.snapshot.Service.Active || m.inlineInstallVisible() || !hasAction(m.contentTargets(), "core.toggle") {
		t.Fatal("acknowledging the result should display the ordinary stopped overview")
	}
}

func TestInlineReplacementDefaultsToBackEvenAfterLeavingOverview(t *testing.T) {
	for _, background := range []bool{false, true} {
		t.Run(fmt.Sprint("background=", background), func(t *testing.T) {
			m := ready(&fakeBackend{prepare: func(_ context.Context, r release.Info, _ string, _ bool) (app.InstallPlan, error) {
				return app.InstallPlan{Release: r, ExistingVersion: "v1.20.0", Operation: "update"}, nil
			}})
			m.width, m.height = 120, 32
			m.layout()
			m, cmd := update(m, special(tea.KeyEnter))
			m, cmd = update(m, inlineOperationMsg(t, cmd))
			if m.job != "prepare" {
				t.Fatalf("expected replacement preflight, got %q", m.job)
			}
			if background {
				m, _ = update(m, key("7"))
			}
			m, _ = update(m, inlineOperationMsg(t, cmd))
			if m.wizard.Step != core.Confirm || m.busy {
				t.Fatal("replacement preflight did not wait for confirmation")
			}
			if background {
				if m.page != "settings" {
					t.Fatal("replacement preflight moved the active page")
				}
				m, _ = update(m, key("1"))
			}
			assertFocus(t, m, "setup.back")
			m, _ = update(m, special(tea.KeyEnter))
			if m.busy || !m.inlineInstallVisible() || m.wizard.Step != core.Source {
				t.Fatal("default Enter did not leave the existing core alone")
			}
		})
	}
}

func TestInlineActionOrderMatchesTabTraversal(t *testing.T) {
	for _, tc := range []struct {
		name, first, second string
		step                core.Step
		err                 string
	}{
		{"install", "setup.method", "setup.install", core.Source, ""},
		{"replace", "setup.back", "setup.install", core.Confirm, ""},
		{"failure route", "setup.done", "setup.job-route", core.Result, "offline"},
		{"failure retry", "setup.job-route", "setup.retry", core.Result, "offline"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := ready(&fakeBackend{})
			m.width, m.height = 120, 32
			m.wizard.Step, m.wizard.Problem, m.focus = tc.step, tc.err, tc.first
			m.layout()
			first, second := findTarget(t, m, tc.first), findTarget(t, m, tc.second)
			if first.Y != second.Y || first.X+first.W > second.X {
				t.Fatalf("expected adjacent actions in reading order: %+v, %+v", first, second)
			}
			m, _ = update(m, special(tea.KeyTab))
			if m.focus != tc.second {
				t.Fatalf("Tab from %s landed on %s", tc.first, m.focus)
			}
			m, _ = update(m, shiftTab())
			if m.focus != tc.first {
				t.Fatalf("Shift+Tab from %s landed on %s", tc.second, m.focus)
			}
		})
	}
}

func TestInlineInstallControlsFollowVisualTabOrder(t *testing.T) {
	for _, language := range []string{"en", "zh-Hans"} {
		for _, width := range []int{48, 80, 160} {
			t.Run(fmt.Sprintf("%s/%d", language, width), func(t *testing.T) {
				m := ready(&fakeBackend{})
				m.locale = i18n.New(language)
				m.width, m.height = width, 45
				m.layout()
				m, _ = clickTarget(t, m, "setup.version")
				if !m.menu.SelectOpen("setup.version") {
					t.Fatal("initial source selector is not clickable")
				}
				m, _ = update(m, special(tea.KeyEscape))

				chain := []string{"setup.version", "setup.method", "setup.install"}
				for i, id := range chain {
					assertFocus(t, m, id)
					if i+1 < len(chain) {
						m, _ = update(m, special(tea.KeyTab))
					}
				}
				for i := len(chain) - 2; i >= 0; i-- {
					m, _ = update(m, shiftTab())
					if m.focus != chain[i] {
						t.Fatalf("Shift+Tab reached %s, want %s", m.focus, chain[i])
					}
				}

				for i := 1; i < len(chain); i++ {
					left, right := findTarget(t, m, chain[i-1]), findTarget(t, m, chain[i])
					if right.Y < left.Y || right.Y == left.Y && right.X < left.X+left.W {
						t.Fatalf("Tab order differs from placement: %+v then %+v", left, right)
					}
				}
			})
		}
	}
}

func TestInstallOptionSelectionPreservesDraftAndCurrentChoice(t *testing.T) {
	m := ready(&fakeBackend{})
	m.width, m.height = 160, 45
	m.layout()
	m, _ = clickTarget(t, m, "setup.version")
	m, _ = update(m, special(tea.KeyDown))
	if !m.menu.SelectOpen("setup.version") || m.wizard.Specific || m.busy {
		t.Fatal("browsing versions changed the selection")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if !m.wizard.Specific || m.focus != "setup.version-input" {
		t.Fatal("choosing a specific version did not focus its editor")
	}
	m, _ = update(m, paste("v1.2.3"))
	m, _ = clickTarget(t, m, "setup.version")
	m, _ = update(m, special(tea.KeyEnter))
	if !m.wizard.Specific || m.busy || m.wizard.Version.Value() != "v1.2.3" {
		t.Fatal("reselecting the current version changed the draft or began a lookup")
	}
	m, _ = clickTarget(t, m, "setup.version")
	m, _ = update(m, special(tea.KeyEnd), special(tea.KeyEnter))
	if !m.wizard.LocalMode || m.focus != "setup.local" || hasAction(m.contentTargets(), "setup.method") {
		t.Fatal("choosing a local file did not reveal its editor and hide the network selector")
	}
	m, _ = clickTarget(t, m, "setup.version")
	m, _ = update(m, special(tea.KeyUp), special(tea.KeyEnter))
	if m.wizard.LocalMode || !m.wizard.Specific || m.wizard.Version.Value() != "v1.2.3" || !hasAction(m.contentTargets(), "setup.method") {
		t.Fatal("returning to a specific version lost the previous draft")
	}
}

func TestLocalInstallRequiresAbsolutePath(t *testing.T) {
	m := ready(&fakeBackend{})
	m.beginInlineInstall(true, false)
	for _, tc := range []struct {
		path         string
		hint, canRun bool
	}{
		{"", false, false},
		{"  ", false, false},
		{"bin/mihomo", true, false},
		{"/tmp/mihomo", false, true},
	} {
		m.wizard.Local.SetValue(tc.path)
		if m.inlineCanInstall() != tc.canRun {
			t.Fatalf("unexpected install availability for %q", tc.path)
		}
		body, _ := m.inlineInstallBody(120)
		compact := strings.Join(strings.Fields(ansi.Strip(body)), "")
		hint := strings.Join(strings.Fields(m.tr("dashboard.setup.pathHint")), "")
		if strings.Contains(compact, hint) != tc.hint {
			t.Fatalf("path guidance does not match input %q:\n%s", tc.path, ansi.Strip(body))
		}
	}
}

func TestInlineInputsOwnPrintableKeysAndPreserveDraftAcrossPages(t *testing.T) {
	m := ready(&fakeBackend{})
	m, _ = activateWizard(m, "version")
	m, _ = update(m, special(tea.KeyDown), special(tea.KeyEnter))
	for _, r := range "q1234567" {
		m, _ = update(m, key(string(r)))
	}
	if m.wizard.Version.Value() != "q1234567" || m.page != "overview" || m.quitting {
		t.Fatal("global shortcuts intercepted inline input")
	}
	m, _ = update(m, special(tea.KeyEscape), key("7"), key("1"))
	if m.wizard.Version.Value() != "q1234567" || !m.wizard.Specific {
		t.Fatal("page navigation lost inline input state")
	}
}

func TestInlineCancelWaitsForCleanupAndKeepsNavigation(t *testing.T) {
	m := ready(&fakeBackend{})
	ctx := m.newJob("install")
	m.wizard.Step, m.focus = core.Installing, "setup.cancel"
	m.wizard.Progress = download.Progress{Stage: "download", Downloaded: 10, Total: 100}
	m, _ = update(m, special(tea.KeyEscape))
	if ctx.Err() == nil || !m.busy || !m.wizard.Cancelling || !m.inlineInstallVisible() || m.wizard.Open {
		t.Fatal("cancel did not wait for installation cleanup in the inline region")
	}
	m, _ = update(m, key("7"))
	previous := m.focus
	m, _ = update(m, wizardMsg{id: m.id, kind: "install", err: context.Canceled})
	if m.busy || m.wizard.Step != core.Source || m.page != "settings" || m.focus != previous {
		t.Fatal("cleanup result took navigation or failed to retain the inline result")
	}
	m, _ = update(m, key("1"))
	if !m.wizard.InstallCancelled || m.wizard.Problem != "" || !strings.Contains(ansi.Strip(m.View().Content), "Installation canceled.") {
		t.Fatal("cancellation did not restore the install form with its notice")
	}
}

func TestInlineInstallCancelRequiresFreshActivation(t *testing.T) {
	m := ready(&fakeBackend{})
	ctx := m.newJob("install")
	m.wizard.Step, m.focus = core.Installing, "setup.cancel"
	for _, code := range []rune{tea.KeyEnter, tea.KeySpace} {
		m, _ = update(m, tea.KeyPressMsg{Code: code, IsRepeat: true})
		if ctx.Err() != nil || m.wizard.Cancelling {
			t.Fatal("repeating the activation key cancelled the installation")
		}
	}
	m, _ = update(m, special(tea.KeyEnter))
	if ctx.Err() == nil || !m.wizard.Cancelling {
		t.Fatal("a fresh Enter on the cancel button did not cancel")
	}
}

func TestDownloadEditorResumesInterruptedVersionQueryWithCommittedRoute(t *testing.T) {
	for _, save := range []bool{false, true} {
		t.Run(fmt.Sprintf("save=%v", save), func(t *testing.T) {
			var checked, written []download.Config
			b := &fakeBackend{
				checkUpdate: func(ctx context.Context, channel mihomo.Channel, cfg download.Config) (app.CoreUpdateCheck, error) {
					checked = append(checked, cfg)
					return app.CoreUpdateCheck{LatestVersion: "v1.19.33", Channel: channel}, ctx.Err()
				},
				save: func(ctx context.Context, cfg download.Config) error {
					written = append(written, cfg)
					return ctx.Err()
				},
			}
			m := ready(b)
			m.width, m.height, m.focus = 160, 42, "setup.install"
			original := m.downloads.Saved
			stale := inlineOperationMsg(t, m.checkInstallVersion())
			m.layout()
			m, _ = update(m, key("n"))
			m, _ = activateWizard(m, "method-proxy")
			m, _ = update(m, special(tea.KeyTab))
			proxy := download.Config{Method: download.MethodProxy, ProxyURL: "socks5://127.0.0.1:1080"}
			m, _ = update(m, tea.PasteMsg{Content: proxy.ProxyURL})
			m, _ = update(m, stale)
			if !m.downloads.Open || m.busy || m.wizard.UpdateCheck.LatestVersion != "" {
				t.Fatal("the interrupted version query replaced download settings")
			}
			want := original
			var resumed tea.Cmd
			if save {
				want = proxy
				m, resumed = activateWizard(m, "save-network")
				m, resumed = update(m, inlineOperationMsg(t, resumed))
			} else {
				m, resumed = update(m, special(tea.KeyEscape))
			}
			if m.downloads.Open || m.busy || m.inlineVersionCtx == nil || m.wizard.InstallRequested || m.downloads.Saved != want {
				t.Fatal("leaving the download editor failed to resume the read-only version query")
			}
			m, _ = update(m, inlineOperationMsg(t, resumed))
			if len(checked) != 2 || checked[0] != original || checked[1] != want || !m.inlineCanInstall() {
				t.Fatalf("resumed version query used unexpected routes %+v", checked)
			}
			if save && (len(written) != 1 || written[0] != want) || !save && len(written) != 0 {
				t.Fatalf("unexpected writes to download preferences %+v", written)
			}
			m, _ = update(m, key("7"))
			m, _ = clickTarget(t, m, "network")
			if !m.downloads.Open || m.downloads.Draft != want || m.downloads.Proxy.Value() != want.ProxyURL {
				t.Fatal("settings did not show the route committed in the installer")
			}
		})
	}
}

func TestInstallerDisplaysAuthenticatedProxyInEditorWithoutSavingCredentials(t *testing.T) {
	const endpoint = "http://fixture-user:fixture-password@127.0.0.1:3128"
	probes := 0
	m := ready(&fakeBackend{
		checkUpdate: func(_ context.Context, _ mihomo.Channel, cfg download.Config) (app.CoreUpdateCheck, error) {
			probes++
			if cfg.Method != download.MethodProxy || cfg.ProxyURL != endpoint {
				t.Fatal("the proxy connection test lost its configured endpoint")
			}
			return app.CoreUpdateCheck{}, errors.New("proxy is unavailable")
		},
		save: func(context.Context, download.Config) error {
			t.Fatal("authenticated URL reached persistent preferences")
			return nil
		},
	})
	m, _ = update(m, tea.WindowSizeMsg{Width: 150, Height: 40})
	m, _ = clickTarget(t, m, "setup.method")
	m, _ = update(m, special(tea.KeyEnd), special(tea.KeyEnter))
	m, _ = activateWizard(m, "method-proxy")
	m, _ = update(m, special(tea.KeyTab))
	m, _ = update(m, tea.PasteMsg{Content: endpoint})
	m, cmd := activateWizard(m, "test")
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if probes != 1 || !m.downloads.Details || m.downloads.Version.Status != downloads.Failed {
		t.Fatal("an authenticated proxy should support a temporary connection test")
	}
	m, _ = activateWizard(m, "save-network")
	if m.busy || !m.downloads.Open || m.wizard.Focus != "proxy-url" || m.downloads.Proxy.Err == nil {
		t.Fatal("credentials should prevent saving and focus the editable proxy address")
	}
	checkDownloadProxyFrame(t, m, endpoint)
	if strings.Count(ansi.Strip(m.screen), "fixture-password") != 1 {
		t.Fatal("probe diagnostics repeated the password outside the editor")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.downloads.Proxy.Value() != "" || m.downloads.Draft.ProxyURL != "" || m.downloads.Saved.Method != download.MethodDirect {
		t.Fatal("cancel retained the temporary authenticated endpoint")
	}
}

func TestInlineDownloadMethodChangeInvalidatesPendingInstallation(t *testing.T) {
	m := ready(&fakeBackend{})
	m, cmd := activateWizard(m, "install")
	late := inlineOperationMsg(t, cmd)
	// While resolving, the route selector is disabled. The download
	// settings shortcut remains available to interrupt the lookup.
	m, _ = update(m, key("n"))
	if !m.downloads.Open || m.busy || m.wizard.InstallRequested {
		t.Fatal("network editor retained an earlier installation authorization")
	}
	m.downloads.Draft = download.Config{Method: download.MethodProxy, ProxyURL: "http://localhost:3128"}
	m, cmd = activateWizard(m, "save-network")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.busy || m.downloads.Open || m.wizard.InstallRequested || !m.inlineCanInstall() {
		t.Fatal("saving should return to the available pinned version and wait for an explicit install")
	}
	m, _ = update(m, late)
	if m.busy || m.wizard.Step != core.Source || m.wizard.Release.Asset != "" || m.downloads.Saved.Method != download.MethodProxy {
		t.Fatal("stale resolution resumed installation after the download method changed")
	}
}

func TestInlineSuccessfulInstallFocusesManualStart(t *testing.T) {
	m := ready(&fakeBackend{})
	m.wizard.Step, m.focus = core.Installing, "setup.cancel"
	snapshot := onboardingDefaultSnapshot()
	m, _ = update(m, wizardMsg{id: m.id, kind: "install", hasSnapshot: true, snapshot: snapshot, result: app.InstallResult{InstalledVersion: snapshot.Version}})
	targets := m.contentTargets()
	if m.focus != "setup.start" || len(targets) != 2 || targets[0].ID != "setup.import" || targets[1].ID != "setup.start" || m.snapshot.Service.Active {
		t.Fatalf("successful installation offered unexpected focus or actions: %s %+v", m.focus, targets)
	}
	m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
	if m.busy || m.page != "overview" || !m.inlineInstallVisible() {
		t.Fatal("a held key activated the newly focused start button")
	}
	m, _ = update(m, shiftTab())
	assertFocus(t, m, "setup.import")
	m, _ = update(m, special(tea.KeyTab))
	assertFocus(t, m, "setup.start")
	m, _ = update(m, special(tea.KeyEscape))
	if m.inlineInstallVisible() || m.snapshot.Service.Active || m.busy {
		t.Fatal("Esc should show the stopped overview without starting")
	}
}

func TestInlineInstallResultImportsThroughProfileToolbar(t *testing.T) {
	const source = "/tmp/onboarding.yaml"
	for _, mouse := range []bool{false, true} {
		t.Run(fmt.Sprintf("mouse=%t", mouse), func(t *testing.T) {
			var drafts []app.ProfileDraft
			b := &fakeBackend{createProfile: func(_ context.Context, draft app.ProfileDraft) error {
				drafts = append(drafts, draft)
				return nil
			}, control: func(context.Context, string) error {
				t.Fatal("import attempted to control the core")
				return nil
			}}
			m := ready(b)
			m.width, m.height = 80, 24
			m.wizard.Step, m.focus = core.Installing, "content"
			b.snapshot = onboardingDefaultSnapshot()
			m, _ = update(m, wizardMsg{id: m.id, kind: "install", hasSnapshot: true, snapshot: b.snapshot,
				result: app.InstallResult{InstalledVersion: b.snapshot.Version}})
			if mouse {
				m, _ = clickTarget(t, m, "setup.import")
			} else {
				m, _ = update(m, shiftTab(), special(tea.KeyEnter))
			}
			if m.page != "profiles" || m.focus != "profiles.url" || !m.profilesUI.Editing || !m.profilesUI.URL.Focused() || len(drafts) != 0 {
				t.Fatalf("import did not open the subscription input: %s %s", m.page, m.focus)
			}
			m, _ = update(m, tea.PasteMsg{Content: source})
			m, cmd := update(m, special(tea.KeyEnter))
			m = finishProfileJob(t, m, cmd)
			if len(drafts) != 1 || drafts[0].Address != source || m.snapshot.Service.Active || m.completedInstall != nil {
				t.Fatalf("unexpected subscription result: drafts=%v, service=%+v", drafts, m.snapshot.Service)
			}
		})
	}
}

func TestInlineResultRetainsInstalledCoreUntilStartSucceeds(t *testing.T) {
	const problem = "fixture start failed"
	b := &fakeBackend{}
	m := ready(b)
	m.width, m.height = 120, 42
	m.wizard.Step, m.focus = core.Installing, "setup.cancel"
	b.snapshot = onboardingDefaultSnapshot()
	result := app.InstallResult{InstalledVersion: b.snapshot.Version, GeoData: &app.GeoPreparation{Cancelled: true}}
	m, _ = update(m, wizardMsg{id: m.id, kind: "install", hasSnapshot: true, snapshot: b.snapshot, result: result})
	attempts := 0
	b.control = func(ctx context.Context, action string) error {
		attempts++
		if action != "start" {
			t.Fatalf("unexpected service operation %q", action)
		}
		switch attempts {
		case 1:
			return errors.New(problem)
		case 2:
			return nil // Control accepted the request, but the service is still stopped.
		}
		b.snapshot.Service.State, b.snapshot.Service.Active = "active", true
		return ctx.Err()
	}
	start := findTarget(t, m, "setup.start")
	m, cmd := click(m, start)
	if !m.busy || !m.inlineInstallVisible() {
		t.Fatal("starting dismissed the installation result before receiving the outcome")
	}
	if m.inlineInstallActivate("setup.start") != nil || m.inlineInstallActivate("setup.done") != nil || !m.inlineInstallVisible() {
		t.Fatal("a second activation resubmitted the start or dismissed the pending result")
	}
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if attempts != 1 || m.busy || m.completedInstall == nil || m.snapshot.Service.Active ||
		!strings.Contains(ansi.Strip(m.screen), problem) || hasAction(m.contentTargets(), "setup.retry") {
		t.Fatalf("start failure lost the installed result, its error, or offered an install retry:\n%s", ansi.Strip(m.screen))
	}
	m, cmd = clickTarget(t, m, "setup.start")
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if attempts != 2 || m.busy || m.completedInstall == nil || m.snapshot.Service.Active {
		t.Fatal("a successful control call dismissed the result without an active service observation")
	}
	m, cmd = clickTarget(t, m, "setup.start")
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if attempts != 3 || m.busy || !m.snapshot.Service.Active || m.inlineInstallVisible() || m.page != "overview" || !hasAction(m.contentTargets(), "core.toggle") {
		t.Fatal("successful start did not display the running overview")
	}
}

func TestInlineCommittedInstallRemainsAcknowledgableAfterRefreshFailure(t *testing.T) {
	b := &fakeBackend{}
	b.install = func(context.Context, app.InstallPlan, download.Config, func(download.Progress)) (app.InstallResult, error) {
		return app.InstallResult{InstalledVersion: "v1.19.33"}, nil
	}
	m := ready(b)
	b.snapshotErr = errors.New("unavailable")
	m.width, m.height = 120, 40
	m.wizard.Plan = app.InstallPlan{Release: testRelease()}
	cmds := commandBatch(t, m.runCoreInstall())
	m, _ = update(m, cmds[0]())
	body, controls := m.inlineInstallBody(110)
	if m.completedInstall == nil || !m.snapshotStale || len(controls) != 2 || controls[0].ID != "setup.done" || controls[1].ID != "setup.refresh" ||
		m.completedInstall.Result.InstalledVersion != "v1.19.33" || !strings.Contains(ansi.Strip(body), m.tr("dashboard.setup.refreshFailed")) {
		t.Fatalf("refresh error hid the committed install or exposed a retry: %s", ansi.Strip(body))
	}
	b.snapshot, b.snapshotErr = onboardingDefaultSnapshot(), nil
	starts := 0
	b.control = func(ctx context.Context, action string) error {
		if action != "start" {
			t.Fatalf("unexpected service operation %q", action)
		}
		starts++
		b.snapshot.Service.Active, b.snapshot.Service.State = true, "active"
		b.snapshotErr = errors.New("fixture service snapshot unavailable")
		return ctx.Err()
	}
	if m.inlineInstallActivate("setup.start") != nil || m.inlineInstallActivate("setup.import") != nil || m.page != "overview" {
		t.Fatal("an unconfirmed installation accepted start or import")
	}
	m, cmd := clickTarget(t, m, "setup.refresh")
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if starts != 0 || strings.Contains(ansi.Strip(m.screen), m.tr("dashboard.setup.refreshFailed")) || !hasAction(m.contentTargets(), "setup.start") {
		t.Fatal("refresh did not restore the stopped result and clear the old warning")
	}
	m, cmd = clickTarget(t, m, "setup.start")
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if starts != 1 || !m.inlineInstallVisible() || !m.snapshotStale {
		t.Fatal("the result was dismissed before actual service state could be confirmed")
	}
	b.snapshotErr = nil
	m, cmd = clickTarget(t, m, "setup.refresh")
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if starts != 1 || !m.snapshot.Service.Active || m.completedInstall == nil || len(m.contentTargets()) != 2 || !hasAction(m.contentTargets(), "setup.done") || !hasAction(m.contentTargets(), "setup.import") || m.completedInstall.StartError != "" {
		t.Fatal("refresh did not retain the completed record and confirm the running core without starting it again")
	}
}

func TestInlineInstallResultFollowsExternalServiceChanges(t *testing.T) {
	b := &fakeBackend{}
	m := ready(b)
	m.width, m.height = 120, 32
	m.wizard.Step, m.focus = core.Installing, "content"
	b.snapshot = onboardingDefaultSnapshot()
	m, _ = update(m, wizardMsg{id: m.id, kind: "install", hasSnapshot: true, snapshot: b.snapshot,
		result: app.InstallResult{InstalledVersion: b.snapshot.Version}})

	// The process watcher may confirm a start before the full refresh returns.
	active := b.snapshot.Service
	active.State, active.Active = "active", true
	m, _ = update(m, runtimeResultMsg{generation: m.runtime.generation, events: []app.RuntimeEvent{{
		Source: app.RuntimeStatus, Instance: 1, Snapshot: app.RuntimeSnapshot{State: "ready", Service: active},
	}}})
	if m.focus != "setup.done" || hasAction(m.contentTargets(), "setup.start") || m.completedInstall == nil {
		t.Fatal("the running result kept the stale start action or discarded the installation record")
	}
	if m.inlineInstallActivate("setup.start") != nil {
		t.Fatal("a stale Start target launched a control task")
	}
	body, _ := m.inlineInstallBody(112)
	if !strings.Contains(ansi.Strip(body), m.tr("dashboard.status.running")) {
		t.Fatal("the result header did not reflect the running service")
	}
	b.snapshot.ServiceObservedAt = time.Now()
	m, _ = update(m, m.refreshCoreStatus()())
	if m.focus != "setup.start" || !hasAction(m.contentTargets(), "setup.start") {
		t.Fatal("the stopped service did not regain Start or moved focus off the user's control")
	}
	for _, state := range []string{"activating", "unknown"} {
		b.snapshot.Service.State, b.snapshot.ServiceObservedAt = state, time.Now()
		m, _ = update(m, m.refreshCoreStatus()())
		controls := m.contentTargets()
		if hasAction(controls, "setup.start") || hasAction(controls, "setup.refresh") != (state == "unknown") {
			t.Fatalf("result actions do not match service state %s: %+v", state, controls)
		}
	}

	m, _ = update(m, key("3"))
	b.snapshot = app.Snapshot{ServiceObservedAt: time.Now()}
	m, _ = update(m, m.refreshCoreStatus()())
	if m.page != "profiles" || m.completedInstall != nil {
		t.Fatal("confirmed external uninstall retained a historical result or switched pages")
	}
	m, _ = clickTarget(t, m, "profiles.install")
	if m.page != "overview" || m.wizard.Step != core.Source || !m.wizard.Inline || hasAction(m.contentTargets(), "setup.start") {
		t.Fatal("the subscription installation shortcut returned to the historical result")
	}
}

func TestInlineInstallResultSurvivesSettingsDialogs(t *testing.T) {
	for _, saveFails := range []bool{false, true} {
		t.Run(fmt.Sprintf("saveFails=%v", saveFails), func(t *testing.T) {
			const saveError = "cannot write test preferences"
			b := &fakeBackend{save: func(context.Context, download.Config) error {
				if saveFails {
					return errors.New(saveError)
				}
				return nil
			}}
			m := ready(b)
			m.width, m.height = 160, 45
			now := time.Now()
			m.wizard.Transfers = core.Transfers{Started: now.Add(-13 * time.Second), Stopped: now}
			m.wizard.Transfers = m.wizard.Transfers.Observe(download.Progress{
				Stage: "download", Downloaded: 5 << 20, Total: 5 << 20,
			}, now)
			b.snapshot = onboardingDefaultSnapshot()
			result := app.InstallResult{InstalledVersion: b.snapshot.Version}
			m, _ = update(m, wizardMsg{id: m.id, kind: "install", result: result, hasSnapshot: true, snapshot: b.snapshot})
			m, _ = update(m, key("7"))
			m, _ = clickTarget(t, m, "network")
			if !m.downloads.Open {
				t.Fatal("settings download row did not open the editor")
			}
			m, _ = activateWizard(m, "method-proxy")
			m, _ = update(m, special(tea.KeyTab), paste("socks5://127.0.0.1:1080"))
			m, cmd := activateWizard(m, "save-network")
			m, _ = update(m, actionCmd(t, cmd)())
			if saveFails {
				if !m.downloads.Open || !strings.Contains(m.wizard.Problem, saveError) {
					t.Fatal("failed save lost its error inside the network editor")
				}
				m, _ = update(m, special(tea.KeyEscape))
			} else {
				if m.downloads.Open || m.busy || m.downloads.Saved.Method != download.MethodProxy {
					t.Fatalf("saving download settings launched another job or lost the new method: %s %+v", m.job, m.downloads.Saved)
				}
				m, _ = clickTarget(t, m, "install")
				m, cmd = update(m, special(tea.KeyEnter))
				m, _ = update(m, actionCmd(t, cmd)())
				m, _ = update(m, special(tea.KeyEscape))
			}
			m, _ = update(m, key("1"))
			body, controls := m.inlineInstallBody(dashboardBodyWidth(m.dashboardOptions()))
			if !m.inlineInstallVisible() || len(controls) != 2 || controls[0].ID != "setup.import" || controls[1].ID != "setup.start" || m.focus != "setup.start" ||
				m.completedInstall == nil || m.completedInstall.Result.InstalledVersion != result.InstalledVersion ||
				!strings.Contains(ansi.Strip(body), m.tr("dashboard.setup.installed")) || strings.Contains(ansi.Strip(body), saveError) {
				t.Fatalf("settings replaced the pending installation result: %s", ansi.Strip(body))
			}
			for _, want := range []string{m.tr("dashboard.setup.elapsed", "0:13"), "5.0 MiB", "✓"} {
				if !strings.Contains(ansi.Strip(body), want) {
					t.Fatalf("settings replaced the completed transfer record %q: %s", want, ansi.Strip(body))
				}
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.inlineInstallVisible() || !hasAction(m.contentTargets(), "core.toggle") {
				t.Fatal("acknowledging the pending result did not show the stopped core")
			}
		})
	}
}

func TestInlineSourceChangeRemovesHiddenFieldsFromTabOrder(t *testing.T) {
	m := ready(&fakeBackend{})
	m.width, m.height = 80, 24
	m, _ = activateWizard(m, "version")
	m, _ = update(m, special(tea.KeyEnd), special(tea.KeyEnter), key("x"))
	if m.focus != "setup.local" || !m.wizard.Local.Focused() {
		t.Fatal("local source did not focus its Bubbles input")
	}
	if !hasAction(m.targets, "setup.local") || hasAction(m.contentTargets(), "setup.method") {
		t.Fatal("local source did not reveal its input or retained irrelevant remote version controls")
	}
	m, _ = clickTarget(t, m, "setup.version")
	m, _ = update(m, special(tea.KeyHome), special(tea.KeyEnter))
	if m.wizard.Local.Focused() || m.focus != "setup.version" {
		t.Fatal("switching to stable left focus in the hidden path input")
	}
	for _, target := range m.focusTargets() {
		if target.ID == "setup.local" || target.ID == "setup.version-input" {
			t.Fatalf("stable mode retained a hidden Tab stop %s", target.ID)
		}
	}
	m, _ = clickTarget(t, m, "setup.version")
	m, _ = update(m, special(tea.KeyEnd), special(tea.KeyEnter))
	if m.focus != "setup.local" || m.wizard.Local.Value() != "x" {
		t.Fatal("returning to the local source lost the path draft or focus")
	}
}

func TestInlinePresentationRetainsSidebarAndFitsTerminal(t *testing.T) {
	for _, language := range []string{"en", "zh-Hans"} {
		for _, size := range [][2]int{{216, 55}, {160, 45}, {120, 32}, {80, 24}, {60, 20}, {120, 18}, {30, 12}, {24, 8}, {20, 7}} {
			for _, state := range []string{"initial", "local", "progress", "success", "failure"} {
				t.Run(fmt.Sprintf("%s/%v/%s", language, size, state), func(t *testing.T) {
					m := ready(&fakeBackend{})
					m.locale = i18n.New(language)
					m.width, m.height = size[0], size[1]
					m.wizard.LocalMode = state == "local"
					switch state {
					case "progress":
						m.busy, m.job, m.wizard.Step = true, "install", core.Installing
						m.wizard.Progress = download.Progress{Stage: "download", Downloaded: 1 << 20, Total: 4 << 20}
					case "success":
						m.snapshot = onboardingDefaultSnapshot()
						m.wizard.Step = core.Result
						m.wizard.Result.InstalledVersion = "v1.19.33"
					case "failure":
						m.wizard.Step, m.wizard.Problem = core.Result, "fixture failed"
					}
					m.layout()
					assertCanvas(t, m.View().Content, size[0], size[1])
					assertRegions(t, m.targets, size[0], size[1])
					g := dashboardGeometry(m.dashboardOptions())
					if size[0] >= 38 {
						if g.Width != g.HeaderWidth || g.X != g.HeaderX {
							t.Fatalf("inline body must fill the same width as its header: %+v", g)
						}
						if strings.Contains(m.screen, "▔") {
							t.Fatal("inline setup retained a horizontal page divider")
						}
					}
					if g.Sidebar && !hasAction(m.targets, "nav.settings") {
						t.Fatal("inline setup removed the ordinary sidebar")
					}
					if state == "initial" && size[0] >= 60 && size[1] >= 18 && !hasAction(m.targets, "setup.install") {
						t.Fatal("primary installation action is below the initial fold")
					}
					if state == "initial" && size[0] >= 60 && size[1] >= 18 && !hasAction(m.contentTargets(), "setup.version") {
						t.Fatal("initial source selector is missing")
					}
				})
			}
		}
	}
}

func TestInlineInstallTextUsesAvailableWidthAndControlsStayCompact(t *testing.T) {
	for _, tc := range []struct{ width, textX, textWidth int }{
		{160, 24, 131}, // Sidebar visible.
		{48, 4, 40},    // Compact header, with room for an interactive form.
	} {
		t.Run(fmt.Sprint(tc.width), func(t *testing.T) {
			m := ready(&fakeBackend{})
			m.width, m.height = tc.width, 55
			m.wizard.LocalMode = true
			m.wizard.Local.SetValue("/tmp/mihomo")
			m.layout()
			input := findTarget(t, m, "setup.local")
			install := findTarget(t, m, "setup.install")
			source := findTarget(t, m, "setup.version")
			if tc.width == 160 && (input.Y != source.Y || install.Y != source.Y || input.X < source.X+source.W || install.X < input.X+input.W) {
				t.Fatalf("local controls should share a wide row: %+v %+v %+v", source, input, install)
			}
			if tc.width == 48 && (input.Y <= source.Y || install.Y <= input.Y) {
				t.Fatalf("local controls should stack on a narrow screen: %+v %+v %+v", source, input, install)
			}

			// An unbroken path or diagnostic can use the complete row. Check
			// both its longest run and total visible cells to catch clipping.
			const length = 123
			checkText := func(marker string) {
				t.Helper()
				screen := ansi.Strip(m.screen)
				want := min(length, tc.textWidth)
				if strings.Count(screen, marker) != length || !strings.Contains(screen, strings.Repeat(marker, want)) ||
					strings.Contains(screen, strings.Repeat(marker, want+1)) {
					t.Fatalf("expected all %d %q cells, wrapped at %d columns:\n%s", length, marker, want, screen)
				}
			}
			m.wizard.Step, m.wizard.Problem = core.Result, strings.Repeat("#", length)
			m.layout()
			checkText("#")
		})
	}
}

func TestInlineCompactNoticeFitsAndRetainsEscapeSemantics(t *testing.T) {
	for _, installing := range []bool{false, true} {
		t.Run(fmt.Sprint(installing), func(t *testing.T) {
			m := ready(&fakeBackend{})
			m.width, m.height = 24, 8
			m.focus = "setup.install"
			var ctx context.Context
			if installing {
				ctx = m.newJob("install")
				m.wizard.Step = core.Installing
				m.wizard.Progress.Stage = "download"
				m.focus = "setup.cancel"
			}
			m.layout()
			if !strings.Contains(ansi.Strip(m.screen), "Please enlarge terminal") || len(m.contentTargets()) != 0 {
				t.Fatal("compact setup did not replace clipped actions with the size notice")
			}
			assertCanvas(t, m.View().Content, 24, 8)
			assertRegions(t, m.targets, 24, 8)
			m, _ = update(m, special(tea.KeyEnter))
			if !installing && m.busy {
				t.Fatal("compact setup activated an invisible install action")
			}
			m, _ = update(m, special(tea.KeyEscape))
			if installing {
				if !m.busy || !m.wizard.Cancelling || ctx.Err() == nil {
					t.Fatal("compact installation did not wait for cancellation cleanup")
				}
			} else if m.focus != "menu" {
				t.Fatal("compact setup did not return to navigation")
			}
		})
	}
}
