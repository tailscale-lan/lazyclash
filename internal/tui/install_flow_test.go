package tui

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func TestInstallUsesSharedStableCheckAndPinsItsVersionWithoutAnotherConfirmation(t *testing.T) {
	var events []string
	cfg := download.Config{Method: "environment"}
	b := &fakeBackend{prefs: prefs.Values{Network: cfg}}
	b.checkUpdate = func(ctx context.Context, channel mihomo.Channel, used download.Config) (app.CoreUpdateCheck, error) {
		events = append(events, "check")
		if channel != mihomo.ChannelStable || used != cfg {
			t.Fatal("installation did not reuse the stable update checker and selected network")
		}
		return app.CoreUpdateCheck{LatestVersion: "v1.19.33", Status: mihomo.UpdateNotInstalled, Channel: channel, CheckedAt: time.Now()}, ctx.Err()
	}
	b.resolve = func(ctx context.Context, selection string, used download.Config) (release.Info, error) {
		events = append(events, "resolve:"+selection)
		if selection != "v1.19.33" || used != cfg {
			t.Fatal("installation looked up mutable latest or changed the selected network")
		}
		return testRelease(), ctx.Err()
	}
	b.prepare = func(ctx context.Context, release release.Info, local string, reinstall bool) (app.InstallPlan, error) {
		events = append(events, "prepare")
		if release.Version != "v1.19.33" || local != "" || reinstall {
			t.Fatal("preflight changed the selected release")
		}
		return app.InstallPlan{Release: release, ActualPath: "/tmp/mihomo", Operation: "install"}, ctx.Err()
	}
	b.install = func(ctx context.Context, plan app.InstallPlan, used download.Config, report func(download.Progress)) (app.InstallResult, error) {
		events = append(events, "install")
		if plan.Release.Version != "v1.19.33" || used != cfg {
			t.Fatal("installation lost its fixed release or selected network")
		}
		return app.InstallResult{InstalledVersion: plan.Release.Version, Operation: plan.Operation}, ctx.Err()
	}
	m := ready(b)
	cmd := m.openManagementWizard(false)
	m, _ = update(m, actionCmd(t, cmd)())
	if strings.Join(events, ",") != "check" || m.busy || m.wizard.Step != core.Source {
		t.Fatal("entering installation downloaded, prepared or installed a core")
	}
	m, cmd = activateWizard(m, "install")
	for _, job := range []string{"resolve", "prepare", "install"} {
		if !m.busy || m.job != job || m.wizard.Step == core.Confirm {
			t.Fatalf("one install action did not proceed to %s without a confirmation: step=%s job=%s", job, m.wizard.Step, m.job)
		}
		id := m.id
		if duplicate := m.wizardActivate("install"); duplicate != nil || m.id != id {
			t.Fatal("pending installation accepted a duplicate install action")
		}
		m, cmd = update(m, actionCmd(t, cmd)())
	}
	if strings.Join(events, ",") != "check,resolve:v1.19.33,prepare,install" || m.wizard.Step != core.Result || m.wizard.Problem != "" {
		t.Fatalf("unexpected installation sequence: %v, step=%s error=%s", events, m.wizard.Step, m.wizard.Problem)
	}
}

func TestInstallSpecificAndLocalSourcesNeedOnlyOneInstallAction(t *testing.T) {
	for _, local := range []bool{false, true} {
		t.Run(map[bool]string{false: "specific", true: "local"}[local], func(t *testing.T) {
			checks, resolves, installs := 0, 0, 0
			b := &fakeBackend{}
			b.checkUpdate = func(context.Context, mihomo.Channel, download.Config) (app.CoreUpdateCheck, error) {
				checks++
				return app.CoreUpdateCheck{}, errors.New("not needed for this source")
			}
			b.resolve = func(_ context.Context, version string, _ download.Config) (release.Info, error) {
				resolves++
				if local || version != "v1.19.33" {
					t.Fatal("source resolved through the wrong path")
				}
				return testRelease(), nil
			}
			b.prepare = func(_ context.Context, release release.Info, path string, _ bool) (app.InstallPlan, error) {
				if local && path != "/tmp/local-mihomo" || !local && path != "" {
					t.Fatal("local executable path changed")
				}
				return app.InstallPlan{Release: testRelease(), Local: path, Operation: "install"}, nil
			}
			b.install = func(_ context.Context, _ app.InstallPlan, _ download.Config, _ func(download.Progress)) (app.InstallResult, error) {
				installs++
				return app.InstallResult{InstalledVersion: "v1.19.33"}, nil
			}
			m := ready(b)
			m.openManagementWizard(true)
			m.wizard.Local.SetValue("/tmp/local-mihomo")
			if !local {
				m.wizard.LocalMode, m.wizard.Specific = false, true
				m.wizard.Version.SetValue("v1.19.33")
			}
			m, cmd := activateWizard(m, "install")
			if !local {
				m, cmd = update(m, actionCmd(t, cmd)())
			}
			m, cmd = update(m, actionCmd(t, cmd)())
			if m.wizard.Step != core.Installing || !m.busy || installs != 0 {
				t.Fatal("preflight required a second install action")
			}
			m, _ = update(m, actionCmd(t, cmd)())
			if checks != 0 || installs != 1 || resolves != map[bool]int{false: 1, true: 0}[local] || m.wizard.Step != core.Result {
				t.Fatal("source performed an unnecessary query or installation")
			}
		})
	}
}

func TestInstallPreflightBlockAndFailureNeverDownload(t *testing.T) {
	for _, failure := range []string{"blocked", "error"} {
		t.Run(failure, func(t *testing.T) {
			installs := 0
			b := &fakeBackend{prepare: func(context.Context, release.Info, string, bool) (app.InstallPlan, error) {
				if failure == "error" {
					return app.InstallPlan{}, errors.New("preflight rejected")
				}
				return app.InstallPlan{Release: testRelease(), BlockedReason: "service unavailable"}, nil
			}, install: func(context.Context, app.InstallPlan, download.Config, func(download.Progress)) (app.InstallResult, error) {
				installs++
				return app.InstallResult{}, nil
			}}
			m := ready(b)
			m.openManagementWizard(true)
			m.wizard.Local.SetValue("/tmp/mihomo")
			m, cmd := activateWizard(m, "install")
			m, _ = update(m, actionCmd(t, cmd)())
			if m.busy || m.wizard.InstallRequested || installs != 0 {
				t.Fatal("failed preflight still authorized a download")
			}
			if failure == "blocked" {
				_, buttons, _ := m.wizardDocument(80)
				if m.wizard.Step != core.Confirm || hasWizardButton(buttons, "install") {
					t.Fatal("blocked plan exposed an executable install action")
				}
			} else if m.wizard.Problem == "" || m.wizard.Focus != "local" {
				t.Fatal("local preflight failure was hidden or left focus on an unavailable action")
			}
		})
	}
}

func TestInstallPendingPreflightCannotContinueAfterLeavingOrEditing(t *testing.T) {
	for _, action := range []string{"escape", "network", "edit"} {
		t.Run(action, func(t *testing.T) {
			installs := 0
			b := &fakeBackend{install: func(context.Context, app.InstallPlan, download.Config, func(download.Progress)) (app.InstallResult, error) {
				installs++
				return app.InstallResult{}, nil
			}}
			m := ready(b)
			m.openManagementWizard(true)
			m.wizard.Local.SetValue("/tmp/mihomo")
			m, cmd := activateWizard(m, "install")
			late := actionCmd(t, cmd)()
			switch action {
			case "escape":
				m, _ = update(m, special(tea.KeyEscape))
			case "network":
				m, _ = activateWizard(m, "network")
			case "edit":
				m.wizard.Focus = "local"
				m, _ = update(m, key("x"))
			}
			m, next := update(m, late)
			if m.wizard.InstallRequested || installs != 0 || m.job == "install" || next != nil && m.busy {
				t.Fatal("a stale preflight continued after the user changed or left installation")
			}
		})
	}
}

func TestInstallEmptyVersionFailsAfterOneSharedCheck(t *testing.T) {
	for _, requested := range []bool{false, true} {
		t.Run(map[bool]string{false: "initial", true: "explicit"}[requested], func(t *testing.T) {
			checks, resolves := 0, 0
			b := &fakeBackend{checkUpdate: func(context.Context, mihomo.Channel, download.Config) (app.CoreUpdateCheck, error) {
				checks++
				return app.CoreUpdateCheck{Channel: mihomo.ChannelStable, Status: mihomo.UpdateNotInstalled}, nil
			}, resolve: func(context.Context, string, download.Config) (release.Info, error) {
				resolves++
				return testRelease(), nil
			}}
			m := ready(b)
			var cmd tea.Cmd
			if requested {
				m.openManagementWizard(true)
				m.wizard.LocalMode = false
				m, cmd = activateWizard(m, "install")
			} else {
				cmd = m.openManagementWizard(false)
			}
			m, _ = update(m, actionCmd(t, cmd)())
			if checks != 1 || resolves != 0 || m.busy || m.wizard.InstallRequested || m.wizard.Problem == "" || m.wizard.Focus != "resolve" {
				t.Fatal("empty remote version caused a repeated query, a download, or silent success")
			}
		})
	}
}

func TestDownloadSaveDuringResolveOrPreflightKeepsVersionWithoutResumingInstall(t *testing.T) {
	for _, stage := range []string{"resolve", "prepare"} {
		t.Run(stage, func(t *testing.T) {
			checks, resolves, installs := 0, 0, 0
			b := &fakeBackend{checkUpdate: func(_ context.Context, _ mihomo.Channel, cfg download.Config) (app.CoreUpdateCheck, error) {
				checks++
				return app.CoreUpdateCheck{LatestVersion: "v1.19.33", Channel: mihomo.ChannelStable, Status: mihomo.UpdateNotInstalled, CheckedAt: time.Now()}, nil
			}, resolve: func(context.Context, string, download.Config) (release.Info, error) {
				resolves++
				return testRelease(), nil
			}, install: func(context.Context, app.InstallPlan, download.Config, func(download.Progress)) (app.InstallResult, error) {
				installs++
				return app.InstallResult{}, nil
			}}
			m := ready(b)
			initial := m.openManagementWizard(false)
			m, _ = update(m, actionCmd(t, initial)())
			m, cmd := activateWizard(m, "install")
			if stage == "prepare" {
				m, cmd = update(m, actionCmd(t, cmd)())
			}
			late := actionCmd(t, cmd)()
			m, _ = activateWizard(m, "network")
			m.downloads.Draft = download.Config{Method: download.MethodProxy, ProxyURL: "http://localhost:3128"}
			m, save := activateWizard(m, "save-network")
			m, _ = update(m, actionCmd(t, save)())
			if m.downloads.Open || m.busy || m.wizard.InstallRequested || m.downloads.Saved.Method != download.MethodProxy || m.wizard.UpdateCheck.LatestVersion != "v1.19.33" {
				t.Fatal("saving replaced the completed version query or retained an earlier install authorization")
			}
			m, _ = update(m, late)
			if checks != 1 || resolves != 1 || installs != 0 || m.busy || m.wizard.Step != core.Source || m.wizard.InstallRequested {
				t.Fatal("saving or a stale result resumed an installation")
			}
		})
	}
}

func TestInstallRemoteFailureCanSwitchToLocalWithoutRetainingTheError(t *testing.T) {
	m := ready(&fakeBackend{checkUpdate: func(context.Context, mihomo.Channel, download.Config) (app.CoreUpdateCheck, error) {
		return app.CoreUpdateCheck{}, errors.New("fixture remote unavailable")
	}})
	cmd := m.openManagementWizard(false)
	m, _ = update(m, actionCmd(t, cmd)())
	if m.wizard.Problem == "" {
		t.Fatal("remote failure missing")
	}
	m, _ = activateWizard(m, "local-mode")
	if !m.wizard.LocalMode || m.wizard.Focus != "local" || m.wizard.Problem != "" || m.wizard.FailedKind != "" || m.busy {
		t.Fatal("switching to a local source retained the failed remote operation")
	}
}

func TestInstalledCoreManualReplacementStillReviewsThePlan(t *testing.T) {
	installs := 0
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Version: "v1.20.0"}}
	b.prepare = func(ctx context.Context, release release.Info, local string, _ bool) (app.InstallPlan, error) {
		return app.InstallPlan{Release: testRelease(), Local: local, ExistingVersion: "v1.20.0", Operation: "update", ActualPath: "/tmp/mihomo", ServiceActive: true}, ctx.Err()
	}
	b.install = func(context.Context, app.InstallPlan, download.Config, func(download.Progress)) (app.InstallResult, error) {
		installs++
		return app.InstallResult{}, nil
	}
	m := ready(b)
	if cmd := m.openManagementWizard(false); cmd != nil || m.busy || m.wizard.Step != core.Manage {
		t.Fatal("opening installed-core management performed a lookup or replacement")
	}
	m.openManagementWizard(true)
	m.wizard.Local.SetValue("/tmp/older-mihomo")
	m, cmd := activateWizard(m, "install")
	m, _ = update(m, actionCmd(t, cmd)())
	doc, buttons, _ := m.wizardDocument(80)
	if installs != 0 || m.busy || m.wizard.Step != core.Confirm || m.wizard.Plan.ExistingVersion != "v1.20.0" || !hasWizardButton(buttons, "install") || m.wizard.Focus != "back" {
		t.Fatal("manual replacement of an installed core skipped its impact review")
	}
	view := ansi.Strip(strings.Join(doc.Lines, "\n"))
	if !strings.Contains(view, "v1.20.0 → "+testRelease().Version) || !strings.Contains(view, m.tr("wizard.replace_after_restart")) || hasAction(doc.Targets, "reinstall") {
		t.Fatalf("running replacement review has the wrong comparison, timing or controls: %s", view)
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.wizard.Step != core.Source || m.busy || installs != 0 {
		t.Fatal("Enter on the default replacement action did not return to version selection")
	}
	m, cmd = activateWizard(m, "install")
	m, _ = update(m, actionCmd(t, cmd)())
	m, _ = update(m, special(tea.KeyTab))
	if m.wizard.Focus != "install" {
		t.Fatalf("Tab from Back focused %q, want Install", m.wizard.Focus)
	}
	m, cmd = update(m, special(tea.KeyEnter))
	m, _ = update(m, actionCmd(t, cmd)())
	if installs != 1 || m.wizard.Step != core.Result {
		t.Fatal("explicit confirmation did not replace the core")
	}
}

func TestCoreReplacementRequiresAnExistingInstallationAfterPreflight(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Version: "v1.20.0"}}
	b.prepare = func(ctx context.Context, r release.Info, local string, _ bool) (app.InstallPlan, error) {
		return app.InstallPlan{Release: testRelease(), Local: local, Operation: "install"}, ctx.Err()
	}
	m := ready(b)
	m.openManagementWizard(true)
	m.wizard.Local.SetValue("/tmp/mihomo")
	m, cmd := activateWizard(m, "install")
	m, _ = update(m, actionCmd(t, cmd)())
	_, buttons, _ := m.wizardDocument(80)
	if m.wizard.Step != core.Confirm || m.busy || hasWizardButton(buttons, "install") {
		t.Fatal("a vanished installation remained replaceable or started a new installation")
	}
	m, _ = activateWizard(m, "install")
	if m.wizard.Step != core.Confirm || m.busy {
		t.Fatal("the guarded confirmation started work")
	}
}

type installFlowPTYBackend struct {
	*fakeBackend
	observation atomic.Pointer[app.Snapshot]
	reread      func(context.Context, app.Snapshot) (app.Snapshot, error)
}

func (b *installFlowPTYBackend) Snapshot(ctx context.Context) (app.Snapshot, error) {
	snap := *b.observation.Load()
	if b.reread != nil && snap.Installed {
		return b.reread(ctx, snap)
	}
	return snap, ctx.Err()
}

// Explicit real-PTY fixture: all backend activity is in memory. No executable,
// network, managed installation or system service is touched.
func TestInstallFlowPTYFixture(t *testing.T) {
	report := ptyReportPath(t, "INSTALL")
	var checks, resolves, prepares, installs, starts, imports atomic.Int32
	scenario := os.Getenv("LAZYCLASH_INSTALL_PTY_SCENARIO")
	b := &installFlowPTYBackend{fakeBackend: &fakeBackend{}}
	if scenario == "mirror" {
		b.prefs.FirstInstallMirror = "https://mirror.test/"
	}
	if os.Getenv("LAZYCLASH_INSTALL_PTY_THEME") == "light" {
		b.prefs.Theme = prefs.ThemeLight
	}
	initial := app.Snapshot{
		Capabilities: app.Capabilities{Scope: "user", Backend: service.BuiltinBackend, Runtime: app.Capability{Supported: true}},
	}
	if scenario == "service-conflict" {
		initial.Capabilities.Backend = service.SystemdBackend
	}
	if scenario == "unsupported" {
		initial.Capabilities.Runtime = app.Capability{Reason: "Core management requires Linux"}
		initial.Service.State = "unsupported"
	}
	b.observation.Store(&initial)
	// The PTY driver acknowledges each capture after the frame settles.
	waitForCapture := func(ctx context.Context, stage string) error {
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		for {
			if _, err := os.Stat(report + "." + stage); err == nil {
				return nil
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
			}
		}
	}
	if scenario == "result-sync" {
		b.reread = func(ctx context.Context, snap app.Snapshot) (app.Snapshot, error) {
			if err := waitForCapture(ctx, "refresh"); err != nil {
				return app.Snapshot{}, err
			}
			state, err := os.ReadFile(report + ".service")
			if err != nil {
				return app.Snapshot{}, errors.New("fixture status read failed")
			}
			switch string(state) {
			case "active":
				snap.Service.Active, snap.Service.State, snap.Service.PID = true, "active", 42
				snap.RunningVersion = snap.Version
			case "absent":
				return app.Snapshot{Capabilities: snap.Capabilities}, ctx.Err()
			}
			return snap, ctx.Err()
		}
		b.runtime = func(ctx context.Context) (app.RuntimeSnapshot, error) {
			if err := waitForCapture(ctx, "watch"); err != nil {
				return app.RuntimeSnapshot{}, err
			}
			snap, err := b.Snapshot(ctx)
			state := "stopped"
			if !snap.Installed {
				state = "uninstalled"
			} else if snap.Service.Active {
				state = "ready"
			}
			return app.RuntimeSnapshot{State: state, Service: snap.Service, RunningVersion: snap.RunningVersion}, err
		}
	}
	b.control = func(ctx context.Context, action string) error {
		if action != "start" {
			return errors.New("unexpected fixture service action")
		}
		attempt := starts.Add(1)
		if scenario == "start-port" {
			return &app.StartPortConflict{CurrentPort: 7897, SuggestedPort: 7898,
				Err: diag.New("diagnostic.settings.portUnavailable", "local %s port %s is unavailable; no other service was stopped", "tcp", "127.0.0.1:7897")}
		}
		if attempt == 1 && scenario == "start-retry" {
			return errors.New("fixture listener occupied")
		}
		if err := waitForCapture(ctx, "start"); err != nil {
			return err
		}
		snap := *b.observation.Load()
		snap.HasRun, snap.Service.Active, snap.Service.State = true, true, "active"
		snap.Service.PID, snap.RunningVersion = 42, snap.Version
		b.observation.Store(&snap)
		return nil
	}
	b.createProfile = func(ctx context.Context, draft app.ProfileDraft) error {
		imports.Add(1)
		snap := *b.observation.Load()
		if !snap.Installed || snap.Service.Active || draft.Address != "/tmp/onboarding-subscription.yaml" {
			return errors.New("fixture expected a local subscription and an installed, stopped core")
		}
		if err := waitForCapture(ctx, "import"); err != nil {
			return err
		}
		snap.Profiles = []string{"first"}
		snap.ProfileDetails = []app.ProfileInfo{{ID: "first", Name: "First subscription"}}
		b.observation.Store(&snap)
		return nil
	}
	b.checkUpdate = func(ctx context.Context, channel mihomo.Channel, _ download.Config) (app.CoreUpdateCheck, error) {
		attempt := checks.Add(1)
		select {
		case <-ctx.Done():
			return app.CoreUpdateCheck{}, ctx.Err()
		case <-time.After(120 * time.Millisecond):
		}
		if (scenario == "check-local" || scenario == "phases") && attempt == 1 {
			if err := waitForCapture(ctx, "checking"); err != nil {
				return app.CoreUpdateCheck{}, err
			}
		}
		if channel != mihomo.ChannelStable {
			return app.CoreUpdateCheck{}, errors.New("fixture expected stable channel")
		}
		if scenario == "check-local" || scenario == "pinned" || (scenario == "check-retry" && attempt == 1) {
			return app.CoreUpdateCheck{}, errors.New("Fixture version check failed while reading release metadata. Retry when the test mirror publishes its manifest.")
		}
		return app.CoreUpdateCheck{LatestVersion: "v1.19.33", Channel: channel, Status: mihomo.UpdateNotInstalled, CheckedAt: time.Now()}, nil
	}
	b.resolve = func(ctx context.Context, version string, _ download.Config) (release.Info, error) {
		if resolves.Add(1) == 1 && scenario == "resolve-retry" {
			return release.Info{}, errors.New("fixture resolve failed")
		}
		asset := testRelease()
		if scenario == "pinned" {
			asset.Version = "v1.19.32"
		}
		if version != asset.Version {
			return release.Info{}, errors.New("fixture expected the selected version")
		}
		return asset, ctx.Err()
	}
	b.prepare = func(ctx context.Context, release release.Info, local string, _ bool) (app.InstallPlan, error) {
		attempt := prepares.Add(1)
		if scenario == "service-conflict" {
			err := diag.New("diagnostic.service.exists", "service %s already exists; refusing to overwrite it", "lazyclash-mihomo.service")
			return app.InstallPlan{Release: release, BlockedReason: err.Error(), BlockedDiagnostic: err}, nil
		}
		if scenario == "local-retry" {
			if local != "/opt/mihomo" {
				return app.InstallPlan{}, errors.New("fixture local path changed")
			}
			release = testRelease()
		}
		if attempt == 1 && (scenario == "prepare-retry" || scenario == "local-retry") {
			return app.InstallPlan{}, errors.New("fixture prepare failed")
		}
		return app.InstallPlan{Release: release, Local: local, ActualPath: "/tmp/fixture/mihomo", Operation: "install"}, ctx.Err()
	}
	b.install = func(ctx context.Context, plan app.InstallPlan, _ download.Config, progress func(download.Progress)) (app.InstallResult, error) {
		attempt := installs.Add(1)
		installed := onboardingDefaultSnapshot()
		installed.Version = plan.Release.Version
		if plan.Local != "" {
			b.observation.Store(&installed)
			return app.InstallResult{InstalledVersion: installed.Version, Operation: plan.Operation}, ctx.Err()
		}
		received := int64(12 << 20)
		if scenario == "restart" && attempt == 2 {
			received = 1 << 20
		}
		if scenario == "phases" {
			// Exercise the production sampler with uneven byte deltas. The last
			// observation below remains the checkpoint shared by all scenarios.
			for _, kib := range []int64{0, 380, 884, 1456, 1830, 2096, 2440, 2980, 3756, 4394, 4820, 5350, 6090, 7030, 7860, 8560, 9030, 9420, 9940, 10700, 11660} {
				progress(download.Progress{Stage: "download", Downloaded: kib << 10, Total: 20 << 20})
				select {
				case <-ctx.Done():
					return app.InstallResult{}, ctx.Err()
				case <-time.After(100 * time.Millisecond):
				}
			}
		}
		progress(download.Progress{Stage: "download", Downloaded: received, Total: 20 << 20, BytesPerSecond: 2 << 20,
			Detail: "Fixture transfer is copying the selected release to the staging directory before verifying the archive checksum."})
		if scenario != "cancel" {
			if err := waitForCapture(ctx, "download"); err != nil {
				return app.InstallResult{}, err
			}
			if scenario == "resume" || scenario == "restart" {
				if attempt == 1 {
					return app.InstallResult{}, &download.Error{Kind: "connection", Operation: "download"}
				}
				if err := waitForCapture(ctx, "retry"); err != nil {
					return app.InstallResult{}, err
				}
			}
			if scenario == "phases" {
				for _, stage := range []string{"extract", "verify", "deploy"} {
					progress(download.Progress{Stage: stage})
					if err := waitForCapture(ctx, stage); err != nil {
						return app.InstallResult{}, err
					}
				}
			} else {
				progress(download.Progress{Stage: "deploy", Detail: "Validating configuration and committing the staged installation"})
			}
			progress(download.Progress{Stage: "geodata", Detail: "geoip.metadb", Downloaded: 3 << 20, Total: 4 << 20, BytesPerSecond: 1 << 20})
			if scenario == "geo-cancel" {
				progress(download.Progress{Stage: "geodata", Detail: "GeoIP.dat", Downloaded: 728 << 10, Total: 16 << 20, BytesPerSecond: 1 << 20})
				progress(download.Progress{Stage: "geodata", Detail: "ASN.mmdb", Downloaded: 712 << 10, Total: 9 << 20, BytesPerSecond: 1 << 20})
			}
			progress(download.Progress{Stage: "geodata", Detail: "GeoSite.dat", Downloaded: 2 << 20, Total: 8 << 20, BytesPerSecond: 1 << 20})
			if scenario == "slow-stall" {
				if err := waitForCapture(ctx, "sample"); err != nil {
					return app.InstallResult{}, err
				}
				for _, name := range []string{"geoip.metadb", "GeoIP.dat", "ASN.mmdb"} {
					progress(download.Progress{Stage: "geodata", Detail: name, Downloaded: 4 << 20, Total: 4 << 20, FileStatus: download.FileStaged})
				}
				site := download.Progress{Stage: "geodata", Detail: "GeoSite.dat", Downloaded: 2 << 20, Total: 8 << 20, BytesPerSecond: 16 << 10}
				ticker := time.NewTicker(time.Second)
				defer ticker.Stop()
				for range 4 {
					select {
					case <-ctx.Done():
						return app.InstallResult{}, ctx.Err()
					case <-ticker.C:
						site.Downloaded += 16 << 10
						progress(site)
					}
				}
				// The UI's normal clock must reveal and update a stall even
				// though the backend emits no progress until the driver resumes it.
				if err := waitForCapture(ctx, "resume-data"); err != nil {
					return app.InstallResult{}, err
				}
				site.Downloaded += 16 << 10
				progress(site)
			}
			geo := &app.GeoPreparation{}
			if err := waitForCapture(ctx, "geo"); err != nil {
				if scenario != "geo-cancel" || !errors.Is(err, context.Canceled) {
					return app.InstallResult{}, err
				}
				geo.Cancelled = true
			} else {
				var staged []download.Progress
				finish := func(name string) {
					if scenario == "partial" && name == "GeoSite.dat" {
						progress(download.Progress{Stage: "geodata", Detail: name, Downloaded: 2 << 20, Total: 8 << 20, FileStatus: download.FileTimedOut})
						geo.Failed = append(geo.Failed, name)
						return
					}
					size := int64(4 << 20)
					if name == "GeoSite.dat" {
						size = 8 << 20
					}
					file := download.Progress{Stage: "geodata", Detail: name, Downloaded: size, Total: size, FileStatus: download.FileStaged}
					staged = append(staged, file)
					progress(file)
				}
				var remaining []string
				for _, name := range app.DefaultGeoFiles() {
					if name == "geoip.metadb" || name == "GeoSite.dat" {
						finish(name)
					} else {
						remaining = append(remaining, name)
						progress(download.Progress{Stage: "geodata", Detail: name, Downloaded: 2 << 20, Total: 4 << 20, BytesPerSecond: 1 << 20})
					}
				}
				if scenario == "success" || scenario == "partial" {
					if err := waitForCapture(ctx, "geo-remaining"); err != nil {
						return app.InstallResult{}, err
					}
				}
				for _, name := range remaining {
					finish(name)
				}
				if scenario == "success" || scenario == "partial" || scenario == "publish-fail" {
					if err := waitForCapture(ctx, "publish"); err != nil {
						return app.InstallResult{}, err
					}
				}
				for _, file := range staged {
					if scenario == "publish-fail" {
						file.FileStatus = download.FileFailed
						geo.Failed = append(geo.Failed, file.Detail)
					} else {
						file.FileStatus = download.FileComplete
						geo.Prepared = append(geo.Prepared, file.Detail)
					}
					progress(file)
				}
				if scenario == "publish-fail" {
					geo.Diagnostic = diag.New("diagnostic.profile.serviceChanged", "service changed while validating the profile")
					geo.Warning = geo.Diagnostic.Error()
				}
			}
			b.observation.Store(&installed)
			return app.InstallResult{InstalledVersion: plan.Release.Version, Operation: "install",
				GeoData: geo}, nil
		}
		<-ctx.Done()
		time.Sleep(80 * time.Millisecond)
		return app.InstallResult{}, ctx.Err()
	}
	language := os.Getenv("LAZYCLASH_INSTALL_PTY_LANGUAGE")
	testutil.NoError(t, Run(context.Background(), b, b, language))
	writePTYReport(t, report, map[string]int32{"checks": checks.Load(), "resolves": resolves.Load(), "prepares": prepares.Load(), "installs": installs.Load(), "starts": starts.Load(), "imports": imports.Load()})
}
