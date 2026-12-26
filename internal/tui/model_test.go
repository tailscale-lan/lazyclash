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
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/panels/downloads"
)

func TestInitialOverviewAndExplicitInstallFlow(t *testing.T) {
	b := &fakeBackend{}
	m := ready(b)
	if m.page != "overview" || m.wizard.Open || m.downloads.Open {
		t.Fatal("startup must leave the dashboard browsable")
	}
	for _, label := range []string{"Mihomo core", "Not installed", "Stable · v1.19.33", "Download and install"} {
		if !strings.Contains(ansi.Strip(m.View().Content), label) {
			t.Fatalf("missing %s", label)
		}
	}
	m, _ = update(m, key("i"))
	if m.wizard.Open || !m.wizard.Inline || m.wizard.Step != core.Source || m.busy {
		t.Fatal("install shortcut did not focus the inline installation region")
	}
	if m.busy || m.wizard.UpdateCheck.LatestVersion == "" || m.wizard.Release.Asset != "" {
		t.Fatal("read-only version check downloaded or resolved a release asset")
	}
	m, cmd := activateWizard(m, "install")
	for _, stage := range []string{"resolve", "prepare", "install"} {
		if !m.busy || m.job != stage || m.wizard.Step == core.Confirm {
			t.Fatalf("explicit install did not continue automatically through %s: step=%s job=%s", stage, m.wizard.Step, m.job)
		}
		if stage == "install" {
			b.snapshot = onboardingDefaultSnapshot()
		}
		m, cmd = update(m, actionCmd(t, cmd)())
	}
	if m.wizard.Step != core.Result || m.wizard.Result.InstalledVersion != "v1.19.33" || m.busy {
		t.Fatal("verified result not shown")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.wizard.Open || m.page != "overview" || m.inlineInstallVisible() {
		t.Fatal("Esc did not return to Overview")
	}
}

func TestResizePreservesWizardInputNetworkFocusAndJob(t *testing.T) {
	m := ready(&fakeBackend{})
	m.openManagementWizard(false)
	m.layout()
	m.wizard.Step = core.Source
	m.wizard.Specific = true
	m.wizard.Focus = "version-input"
	m.wizard.Version.SetValue("v1.19.33")
	m.wizard.Local.SetValue("/tmp/中文/mihomo")
	m.downloads.Saved = download.Config{Method: "accelerated", Prefix: "https://accelerator.example.invalid/"}
	m.downloads.Draft = m.downloads.Saved
	ctx := m.newJob("resolve")
	id := m.id
	for _, size := range [][2]int{{120, 32}, {100, 28}, {80, 24}, {60, 20}, {120, 18}, {160, 45}, {60, 20}, {120, 32}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		if m.id != id || ctx.Err() != nil || !m.busy || m.job != "resolve" || m.wizard.Focus != "version-input" {
			t.Fatalf("resize %v changed active operation or focus", size)
		}
		if m.wizard.Version.Value() != "v1.19.33" || m.wizard.Local.Value() != "/tmp/中文/mihomo" || m.downloads.Saved != m.downloads.Draft {
			t.Fatal("resize discarded choices")
		}
		assertCanvas(t, m.View().Content, size[0], size[1])
		assertRegions(t, m.targets, size[0], size[1])
	}
	m.cancel()
}

func TestResponsiveWizardModalAndFullPage(t *testing.T) {
	for _, size := range [][2]int{{120, 32}, {100, 28}, {80, 24}, {60, 20}, {120, 18}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m := ready(&fakeBackend{})
			m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			check := m.openManagementWizard(false)
			m.layout()
			if hasAction(m.targets, "install") {
				t.Fatal("pending version check retained a clickable Install button")
			}
			m, _ = update(m, actionCmd(t, check)())
			plain := ansi.Strip(m.View().Content)
			if !strings.Contains(plain, "Install Mihomo") {
				t.Fatal("wizard title missing")
			}
			modal := size[0] >= 110 && size[1] >= 30
			screen, _ := m.renderWizard("visible dashboard")
			if strings.HasPrefix(ansi.Strip(screen), "visible dashboard") != modal {
				t.Fatalf("wrong modal/full-page layout at %v:\n%s", size, plain)
			}
			assertCanvas(t, m.View().Content, size[0], size[1])
			assertRegions(t, m.targets, size[0], size[1])
			for _, id := range []string{"back", "install"} {
				r := findTarget(t, m, id)
				if r.Y >= size[1]-1 {
					t.Fatalf("footer target not inside frame: %+v", r)
				}
			}
		})
	}
}

func TestInstallCancellationWaitsForCleanupAndRejectsDuplicates(t *testing.T) {
	for _, cancelWith := range []string{"cancel task", "parent"} {
		t.Run(cancelWith, func(t *testing.T) {
			started, canceled, allowCleanup := make(chan struct{}), make(chan struct{}), make(chan struct{})
			defer close(allowCleanup)
			b := &fakeBackend{install: func(ctx context.Context, _ app.InstallPlan, _ download.Config, p func(download.Progress)) (app.InstallResult, error) {
				close(started)
				p(download.Progress{Stage: "download", Downloaded: 10, Total: 100})
				<-ctx.Done()
				close(canceled)
				<-allowCleanup
				return app.InstallResult{}, ctx.Err()
			}}
			m := confirmModel(t, b)
			m, cmd := activateWizard(m, "install")
			run := actionCmd(t, cmd)
			result := make(chan tea.Msg, 1)
			go func() { result <- run() }()
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("install not started")
			}
			id := m.id
			m, cmd = activateWizard(m, "install")
			if cmd != nil || m.id != id {
				t.Fatal("duplicate install accepted")
			}
			if cancelWith == "parent" {
				m, cmd = update(m, parentCanceledMsg{})
			} else {
				m.cancelTask(true)
			}
			if cmd != nil || !m.busy || !m.quitting || !m.wizard.Cancelling {
				t.Fatal("quit bypassed cleanup")
			}
			select {
			case <-canceled:
			case <-time.After(time.Second):
				t.Fatal("context cancellation not propagated")
			}
			select {
			case <-result:
				t.Fatal("result returned before cleanup was allowed")
			default:
			}
			// Permit cleanup without closing the channel twice in the deferred guard.
			allowCleanup <- struct{}{}
			var done tea.Msg
			select {
			case done = <-result:
			case <-time.After(time.Second):
				t.Fatal("cleanup did not finish")
			}
			m, cmd = update(m, done)
			if m.busy {
				t.Fatal("operation remained busy")
			}
			expectQuit(t, cmd)
		})
	}
}

func TestEscapeCancelsInstallWithoutClosingResult(t *testing.T) {
	m := confirmModel(t, &fakeBackend{})
	m, _ = activateWizard(m, "install")
	m, cmd := update(m, special(tea.KeyEsc))
	if cmd != nil || !m.busy || m.quitting || !m.wizard.Open || !m.wizard.Cancelling {
		t.Fatal("Esc should request cancel while retaining progress")
	}
	m, cmd = update(m, wizardMsg{id: m.id, kind: "install", err: context.Canceled})
	if cmd != nil || m.busy || !m.wizard.Open || m.wizard.Step != core.Result || !strings.Contains(m.wizard.Problem, "canceled") {
		t.Fatal("canceled install result missing")
	}
}

func TestLateMessagesCannotReplaceCurrentOperation(t *testing.T) {
	m := ready(&fakeBackend{})
	m.openManagementWizard(false)
	m.layout()
	m.wizard.Step = core.Source
	m.newJob("resolve")
	old := m.id
	m.abortLookup()
	m.openDownloads()
	m.downloads.Version = downloads.Check{Status: "Not tested"}
	id := m.id
	stale := []tea.Msg{resultMsg{id: old, snapshot: app.Snapshot{Installed: true}, hasSnapshot: true}, wizardMsg{id: old, kind: "prepare", plan: app.InstallPlan{Release: testRelease()}}, downloads.Result{ID: old, Kind: "version", Release: testRelease()}, nextProgressMsg{progressMsg: progressMsg{id: old, progress: download.Progress{Stage: "done"}}}}
	for _, msg := range stale {
		m, _ = update(m, msg)
		if m.id != id || m.snapshot.Installed || m.wizard.Step != core.Source || m.downloads.Version.Status != "Not tested" || m.wizard.Progress.Stage != "" {
			t.Fatalf("stale %T changed current state", msg)
		}
	}
}

func TestTextInputOwnsQAndDigitsAndSourceEditingIsVisible(t *testing.T) {
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}})
	m.openManagementWizard(false)
	m.layout()
	m.wizard.Step = core.Source
	m.wizard.Specific = true
	m.wizard.Focus = "version-input"
	m.layout()
	for _, letter := range "q1234" {
		m, _ = update(m, key(string(letter)))
	}
	if m.wizard.Version.Value() != "q1234" || m.page != "overview" || !m.wizard.Open || m.quitting {
		t.Fatal("global shortcuts intercepted wizard text")
	}
	m.wizard.Open = false
	m.layout()
	m, _ = update(m, key("a"))
	for _, letter := range "q1234" {
		m, _ = update(m, key(string(letter)))
	}
	if m.input.Value() != "q1234" || m.page != "overview" || m.quitting {
		t.Fatal("global shortcuts intercepted import text")
	}
	m.input.SetValue("https://secret.example/private-token?q=super-secret")
	m.layout()
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "https://secret.example/private-token?q=super-secret") {
		t.Fatal("subscription source is not visible for editing")
	}
	m, _ = update(m, special(tea.KeyEsc))
	if m.form != "" || m.input.Value() != "" {
		t.Fatal("cancel did not clear source input")
	}
	m, _ = update(m, key("n"))
	m.downloads.Draft.Method = "accelerated"
	m.downloads.Prefix.SetValue("https://accelerator.example/private-token/")
	m.downloads.Draft.Prefix = m.downloads.Prefix.Value()
	m.wizard.Focus = "prefix"
	m.layout()
	if !strings.Contains(ansi.Strip(m.View().Content), "https://accelerator.example/private-token/") {
		t.Fatal("acceleration prefix is not visible for editing")
	}
}

func TestModalMouseDoesNotReachDashboardAndActualButtonsWork(t *testing.T) {
	m := ready(&fakeBackend{})
	m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 45})
	behind := findTarget(t, m, "nav.settings")
	initial := m.openManagementWizard(false)
	m.layout()
	m, _ = update(m, actionCmd(t, initial)())
	for _, r := range m.targets {
		if strings.HasPrefix(r.ID, "nav.") {
			t.Fatal("modal kept dashboard targets")
		}
	}
	m, _ = click(m, behind)
	if m.page != "overview" || !m.wizard.Open {
		t.Fatal("mouse click penetrated modal")
	}
	target := findTarget(t, m, "install")
	line := strings.Split(m.View().Content, "\n")[target.Y]
	if !strings.Contains(ansi.Strip(ansi.Cut(line, target.X, target.X+target.W)), "Download and install") {
		t.Fatal("button target misses painted label")
	}
	m, cmd := click(m, target)
	if !m.busy || m.job != "resolve" || m.wizard.Step != core.Source {
		t.Fatal("actual install click did not trigger pinned asset lookup")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	m.abortLookup()
	m.wizard.Step = core.Confirm
	m.wizard.Plan.Warnings = make([]string, 30)
	for i := range m.wizard.Plan.Warnings {
		m.wizard.Plan.Warnings[i] = "long diagnostic line 中文"
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 60, Height: 20})
	m.wizard.Scroll = 0
	m.wizard.Reveal = false
	m.layout()
	m, _ = update(m, tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if m.wizard.Scroll == 0 {
		t.Fatal("wheel did not scroll wizard")
	}
	m, _ = update(m, tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if m.wizard.Scroll != 0 {
		t.Fatal("wheel up did not return to previous position")
	}
}

func TestWizardLongContentAndProgressRemainWithinTerminal(t *testing.T) {
	long := strings.Repeat("中文路径/", 40) + strings.Repeat("x", 200)
	for _, size := range [][2]int{{160, 45}, {120, 32}, {100, 28}, {80, 24}, {60, 20}, {120, 18}, {20, 7}, {3, 2}} {
		for _, step := range []core.Step{core.Manage, core.Source, core.Confirm, core.Installing, core.Result} {
			t.Run(fmt.Sprintf("%v/%s", size, step), func(t *testing.T) {
				m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true, Version: long, Service: service.Status{Active: true}}})
				m.openManagementWizard(false)
				m.wizard.Step = step
				m.wizard.Release = testRelease()
				m.wizard.Plan = app.InstallPlan{Release: testRelease(), ActualPath: long, Warnings: []string{long}}
				m.wizard.Result = app.InstallResult{InstalledVersion: long, ActualPath: long}
				m.wizard.Progress = download.Progress{Stage: "download", Downloaded: 256, Total: 0, Detail: long}
				m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				assertCanvas(t, m.View().Content, size[0], size[1])
				assertRegions(t, m.targets, size[0], size[1])
			})
		}
	}
	m := ready(&fakeBackend{})
	m.openManagementWizard(false)
	m.wizard.Step = core.Installing
	m.wizard.Progress = download.Progress{Stage: "download", Downloaded: 512, Total: 0}
	m.layout()
	if !strings.Contains(ansi.Strip(m.View().Content), "indeterminate") {
		t.Fatal("unknown total not clearly indicated")
	}
	m.wizard.Progress.Total = 1024
	m.layout()
	if !strings.Contains(ansi.Strip(m.View().Content), "50.0%") {
		t.Fatal("known progress percent missing")
	}
}

func TestFailedRefreshPreservesLastSnapshotAndProfilesDeduplicate(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Version: "known", Profiles: []string{"default", "work", "work"}}, snapshotErr: errors.New("lock timeout")}
	m := newTestModel(context.Background(), b, "en")
	m, _ = update(m, resultMsg{id: m.id, snapshot: b.snapshot, hasSnapshot: true})
	cmd := m.serviceAction("restart")
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.snapshot.Installed || m.snapshot.Version != "known" || !strings.Contains(m.failure, "refresh current state") {
		t.Fatal("failed refresh erased valid dashboard state")
	}
	if got := strings.Join(profileview.IDs(m.snapshot.Profiles), ","); got != "work" {
		t.Fatal(got)
	}
}
