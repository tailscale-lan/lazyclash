package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestCoreManagementShowsRunningVersionOnlyWhenDifferentOrUnknown(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m := ready(&fakeBackend{snapshot: app.Snapshot{
				Installed: true, Version: "v1.20.0", RunningVersion: "v1.19.33",
				Service: service.Status{Active: true, State: "active", PID: 42, StartedAt: time.Now().Add(-62 * time.Minute)},
			}})
			m.locale = i18n.New(language)
			m.openManagementWizard(false)
			screen := func() string {
				doc, _, _ := m.wizardDocument(80)
				return ansi.Strip(strings.Join(doc.Lines, "\n"))
			}
			details := screen()
			for _, field := range []string{
				m.tr("wizard.installed_version") + ": v1.20.0",
				m.tr("core_update.service_status") + ": " + m.tr("dashboard.status.running"),
				m.tr("wizard.running_version") + ": v1.19.33",
			} {
				if !strings.Contains(details, field) {
					t.Fatalf("missing management detail %q in %s", field, details)
				}
			}
			if strings.Contains(details, "01:02:") || strings.Contains(details, m.tr("wizard.platform_detected")+":") ||
				strings.Contains(details, m.tr("dashboard.setup.manager")+":") {
				t.Fatalf("management dialog still shows runtime diagnostics:\n%s", details)
			}
			m.snapshot.RunningVersion = m.snapshot.Version
			if strings.Contains(screen(), m.tr("wizard.running_version")) {
				t.Fatal("matching running version duplicates the installed version")
			}
			m.snapshot.RunningVersion = ""
			if !strings.Contains(screen(), m.tr("wizard.running_version")+": "+m.tr("wizard.unknown")) {
				t.Fatal("the missing running version should be visible while running")
			}
		})
	}
}

func TestCoreUpdateRequiresManualCheckAndConfirmation(t *testing.T) {
	checks, upgrades := 0, 0
	route := download.Config{Method: download.MethodAccelerated, Prefix: "https://accelerator.example.invalid/"}
	b := &fakeBackend{
		checkUpdate: func(ctx context.Context, channel mihomo.Channel, cfg download.Config) (app.CoreUpdateCheck, error) {
			checks++
			if channel != "" || cfg != route {
				t.Fatal("check did not use automatic channel and existing network settings")
			}
			return app.CoreUpdateCheck{InstalledVersion: "v1.19.32", LatestVersion: "v1.19.33", Channel: mihomo.ChannelStable, Status: mihomo.UpdateAvailable, CheckedAt: time.Now()}, ctx.Err()
		},
		upgradeCore: func(ctx context.Context, check app.CoreUpdateCheck, cfg download.Config, report func(download.Progress)) (app.CoreUpgradeResult, error) {
			upgrades++
			if cfg != route {
				t.Fatalf("upgrade used download settings %+v, want %+v", cfg, route)
			}
			if check.InstalledVersion != "v1.19.32" || check.LatestVersion != "v1.19.33" {
				t.Fatal("reviewed target changed")
			}
			report(download.Progress{Stage: "restart", Detail: "fixture readiness"})
			return app.CoreUpgradeResult{PreviousVersion: check.InstalledVersion, InstalledVersion: check.LatestVersion, Restarted: true}, ctx.Err()
		},
	}
	b.snapshot = app.Snapshot{Installed: true, Version: "v1.19.32"}
	m := ready(b)
	directionCleanup(t, &m)
	m.page, m.focus, m.width, m.height = "settings", "network", 160, 45
	m.layout()
	m, _ = update(m, special(tea.KeyEnter))
	if !m.downloads.Open {
		t.Fatal("download settings row did not open the network editor")
	}
	m, _ = update(m, special(tea.KeyRight), special(tea.KeyTab))
	m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m, _ = update(m, tea.PasteMsg{Content: route.Prefix})
	m, _ = update(m, tea.WindowSizeMsg{Width: 60, Height: 16})
	m, save := activateWizard(m, "save-network")
	m, _ = update(m, actionCmd(t, save)())
	if m.downloads.Open || m.page != "settings" || m.focus != "network" ||
		!strings.Contains(settingsPaintedTarget(t, m.screen, m.targets, m.focus), m.tr("wizard.method.accelerated")) {
		t.Fatalf("after saving download settings: page %q, focus %q, modal open %t, method %q, error %q",
			m.page, m.focus, m.downloads.Open, m.downloads.Saved.Method, m.wizard.Problem)
	}
	// The download preference and core version live in different cards.
	m, _ = update(m, key("/"), special(tea.KeyEnd), special(tea.KeyEnter))
	m, cmd := clickTarget(t, m, "install")
	if cmd != nil || checks != 0 || upgrades != 0 || !m.wizard.Open {
		t.Fatal("opening management queried or upgraded the core")
	}
	m, cmd = activateWizard(m, "check-update")
	if !m.busy || m.wizard.Step != core.Manage {
		t.Fatal("manual check did not show pending state")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	_, buttons, _ := m.wizardDocument(90)
	if checks != 1 || upgrades != 0 || m.wizard.Focus != "back" || len(buttons) != 3 ||
		buttons[0].ID != "back" || buttons[1].ID != "check-update" || buttons[2].ID != "upgrade" {
		t.Fatal("upgrade review must start on Back and end with the explicit upgrade action")
	}
	for _, want := range []string{"check-update", "upgrade"} {
		m, _ = update(m, special(tea.KeyTab))
		if m.wizard.Focus != want {
			t.Fatalf("Tab focused %q, want %q", m.wizard.Focus, want)
		}
	}
	m, cmd = update(m, special(tea.KeyEnter))
	if !m.busy || !m.wizard.Upgrading || m.wizard.Step != core.Installing {
		t.Fatal("upgrade did not reuse installation progress")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if upgrades != 1 || m.wizard.Step != core.Result || !m.wizard.UpgradeResult.Restarted || m.wizard.Problem != "" {
		t.Fatalf("upgrade result: %+v", m.wizard)
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.wizard.Open || m.page != "settings" || m.focus != "install" || !hasAction(m.targets, m.focus) {
		t.Fatal("finished upgrade did not return to its visible version row")
	}
}

func hasWizardButton(buttons []modal.Action, id string) bool {
	for _, button := range buttons {
		if button.ID == id {
			return true
		}
	}
	return false
}

func TestCoreUpdateStatusesDoNotAuthorizeUncertainOrDowngradeTargets(t *testing.T) {
	for _, status := range []mihomo.UpdateStatus{mihomo.UpdateCurrent, mihomo.UpdateAhead, mihomo.UpdateIncomparable, mihomo.UpdateNotInstalled, mihomo.UpdateUnavailable} {
		t.Run(string(status), func(t *testing.T) {
			m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true, Version: "v1.19.32"}})
			m.openWizard(false)
			m.wizard.UpgradeCheck = app.CoreUpdateCheck{InstalledVersion: "alpha-1234567", LatestVersion: "alpha-7654321", Channel: mihomo.ChannelAlpha, Status: status, CheckedAt: time.Now()}
			_, buttons, _ := m.wizardDocument(90)
			if hasWizardButton(buttons, "upgrade") || m.wizardActivate("upgrade") != nil || m.busy {
				t.Fatal("non-upgradeable check authorized an upgrade")
			}
		})
	}
}

func TestCoreUpdateHiddenByResizeCannotActivateOrMoveFocus(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	m.openManagementWizard(false)
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
	m, cmd := clickTarget(t, m, "check-update")
	m, _ = update(m, actionCmd(t, cmd)())
	m, _ = update(m, special(tea.KeyTab), special(tea.KeyTab))
	findTarget(t, m, "upgrade")
	if m.wizard.Focus != "upgrade" {
		t.Fatalf("failed to focus the visible confirmation: %q", m.wizard.Focus)
	}

	m, _ = update(m, tea.WindowSizeMsg{Width: 24, Height: 8})
	if hasAction(m.targets, "upgrade") {
		t.Fatal("the undersized window still shows the upgrade button")
	}
	for _, key := range []tea.KeyPressMsg{special(tea.KeyEnter), special(tea.KeyTab), {Code: tea.KeyTab, Mod: tea.ModShift}} {
		m, _ = update(m, key)
		if m.busy || m.wizard.Step != core.Manage || m.wizard.Focus != "upgrade" {
			t.Fatalf("%s activated or navigated a hidden upgrade action", key.String())
		}
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.busy || m.wizard.Open {
		t.Fatal("Escape from the resize notice did not close core management")
	}
}

func TestCoreUpdateCancellationWaitsForRecoveryAndIgnoresLateChecks(t *testing.T) {
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true, Version: "v1.19.32"}})
	m.openWizard(false)
	m, cmd := activateWizard(m, "check-update")
	late := actionCmd(t, cmd)()
	m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEscape})
	m, _ = update(m, late)
	if !m.wizard.Open || m.wizard.Step != core.Manage || m.busy || m.wizard.UpgradeCheck.LatestVersion != "" || m.wizard.Focus != "check-update" {
		t.Fatal("late cancelled check changed the management dialog")
	}
	m.openWizard(false)
	m.wizard.Upgrading = true
	m.wizard.UpgradeCheck = app.CoreUpdateCheck{InstalledVersion: "v1.19.32", LatestVersion: "v1.19.33", Channel: mihomo.ChannelStable, Status: mihomo.UpdateAvailable}
	cmd = m.runCoreInstall()
	m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if !m.busy || !m.wizard.Cancelling || !m.wizard.Open {
		t.Fatal("upgrade cancellation exited before recovery completed")
	}
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"canceled", context.Canceled, "core_update.cancelled"},
		{"recovery failed", errors.Join(context.Canceled, diag.New("diagnostic.upgrade.rollbackRestart", "fixture recovery failed")), "core_update.failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, _ := update(m, wizardMsg{id: m.id, kind: "upgrade", err: tc.err})
			doc, buttons, _ := result.wizardDocument(80)
			body := ansi.Strip(strings.Join(doc.Lines, "\n"))
			if result.busy || result.wizard.Step != core.Result || !strings.Contains(body, result.tr(tc.want)) {
				t.Fatalf("unexpected cancellation result: %s", body)
			}
			if result.wizard.UpgradeCancelled != (tc.err == context.Canceled) ||
				hasWizardButton(buttons, "check-update") == result.wizard.UpgradeCancelled {
				t.Fatal("cancellation and rollback failure share the same outcome")
			}
		})
	}
}

func TestSettingsCoreUpdateReturnsToItsTrigger(t *testing.T) {
	const trigger = "install"
	for _, tc := range []struct {
		name    string
		pending bool
		key     rune
	}{
		{"back", false, 0}, {"enter on default", false, tea.KeyEnter}, {"escape", false, tea.KeyEscape},
		{"cancel", true, 0}, {"escape while checking", true, tea.KeyEscape},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
			directionCleanup(t, &m)
			m.page, m.focus, m.width, m.height = "settings", trigger, 80, 24
			m.revealContentFocus()
			m.layout()
			m, cmd := clickTarget(t, m, trigger)
			if cmd != nil || !m.wizard.Open || m.wizard.Step != core.Manage || m.busy || m.wizard.Focus != "check-update" {
				t.Fatal("click should open core management with Check focused")
			}
			m, cmd = update(m, special(tea.KeyEnter))
			if m.wizard.Step != core.Manage || m.job != "check-update" {
				t.Fatal("checking updates changed dialogs or did not start the query")
			}
			result := actionCmd(t, cmd)()
			button := "cancel"
			if !tc.pending {
				m, _ = update(m, result)
				if m.wizard.Focus != "back" || m.busy {
					t.Fatal("available update did not default to Back")
				}
				button = "back"
			}
			m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
			if tc.key != 0 {
				m, _ = update(m, special(tc.key))
			} else {
				m, _ = clickTarget(t, m, button)
			}
			if tc.pending {
				m, _ = update(m, result)
				if !m.wizard.Open || m.wizard.Step != core.Manage || m.busy || m.wizard.UpgradeCheck.LatestVersion != "" {
					t.Fatal("cancelling a check must return to the same dialog and ignore a late result")
				}
				m, _ = update(m, special(tea.KeyEscape))
			}
			if m.wizard.Open || m.busy || m.page != "settings" || m.focus != trigger || !hasAction(m.targets, trigger) {
				t.Fatal("return did not restore the visible update action in Settings")
			}
		})
	}
}

func TestCoreManagementDisplaysMaintenanceInReadingOrderAndKeepsReviewedUpdate(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	m.locale = i18n.New(i18n.English)
	m.openManagementWizard(false)
	for _, tc := range []struct {
		width, height int
		stacked       bool
	}{
		{120, 32, false},
		{40, 16, true},
	} {
		m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
		change := findTarget(t, m, "manual-install")
		remove := findTarget(t, m, "remove-core")
		if tc.stacked && change.Y >= remove.Y || !tc.stacked && (change.Y != remove.Y || change.X+change.W > remove.X) {
			t.Fatalf("%dx%d: manual replacement must precede removal: %v %v", tc.width, tc.height, change, remove)
		}
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
	m, cmd := update(m, special(tea.KeyEnter))
	m, _ = update(m, actionCmd(t, cmd)())
	checked := m.wizard.UpgradeCheck
	for _, want := range []string{"remove-core", "manual-install"} {
		m, _ = update(m, shiftTab())
		if m.wizard.Focus != want {
			t.Fatalf("reverse action order: got %q, want %q", m.wizard.Focus, want)
		}
	}
	for _, want := range []string{"remove-core", "back"} {
		m, _ = update(m, special(tea.KeyTab))
		if m.wizard.Focus != want {
			t.Fatalf("forward action order: got %q, want %q", m.wizard.Focus, want)
		}
	}
	m, _ = clickTarget(t, m, "manual-install")
	if m.busy || m.wizard.Step != core.Source || !m.wizard.Specific || m.wizard.Focus != "version-input" {
		t.Fatal("manual replacement did not open on the specific version field")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.wizard.Step != core.Manage || m.wizard.Focus != "manual-install" ||
		m.wizard.UpgradeCheck != checked || !hasAction(m.targets, "upgrade") {
		t.Fatal("returning from manual replacement lost the reviewed update or focus")
	}
}

func TestCoreUpgradeSuccessRemainsSuccessWhenStatusRefreshFails(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Version: "v1.19.32"}}
	m := ready(b)
	b.snapshotErr = errors.New("fixture status failure")
	m.openWizard(false)
	m.wizard.Upgrading = true
	m.wizard.UpgradeCheck = app.CoreUpdateCheck{InstalledVersion: "v1.19.32", LatestVersion: "v1.19.33", Channel: mihomo.ChannelStable, Status: mihomo.UpdateAvailable}
	cmd := m.runCoreInstall()
	m, _ = update(m, actionCmd(t, cmd)())
	if m.wizard.Problem != "" || m.wizard.RefreshError == "" || m.wizard.UpgradeResult.InstalledVersion != "v1.19.33" {
		t.Fatal("status refresh failure disguised a committed upgrade")
	}
}

func TestCoreUpdateBilingualLayoutAndError(t *testing.T) {
	for _, language := range []string{"en", "zh-Hans"} {
		m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true, Version: "v1.19.32"}})
		m.locale = i18n.New(language)
		m.openWizard(false)
		m.wizard.UpgradeCheck = app.CoreUpdateCheck{InstalledVersion: "v1.19.32", LatestVersion: "v1.19.33", Channel: mihomo.ChannelStable, Status: mihomo.UpdateAvailable, CheckedAt: time.Now()}
		for _, size := range [][2]int{{160, 45}, {110, 30}, {80, 24}, {60, 20}, {40, 12}, {20, 5}} {
			m.width, m.height = size[0], size[1]
			for _, step := range []core.Step{core.Manage, core.Installing, core.Result} {
				m.wizard.Step = step
				m.wizard.Upgrading = step != core.Manage
				screen, hits := m.renderWizard("")
				assertCanvas(t, screen, size[0], size[1])
				assertRegions(t, hits, size[0], size[1])
			}
		}
		m.wizard.Step, m.wizard.Upgrading = core.Manage, false
		m.wizard.UpgradeCheck = app.CoreUpdateCheck{}
		m.wizard.Problem = "fixture network rejected"
		doc, _, _ := m.wizardDocument(80)
		if !strings.Contains(ansi.Strip(strings.Join(doc.Lines, "\n")), "fixture network rejected") {
			t.Fatal("check error not visible")
		}
	}
}

func TestCoreUpdateCompactReviewShowsVersionsStatusAndRestartWarning(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, tc := range []struct{ state, impact string }{
			{"active", "core_update.impact_running"},
			{"inactive", "core_update.impact_stopped"},
			{"", "core_update.impact_unknown"},
		} {
			m := ready(&fakeBackend{snapshot: app.Snapshot{
				Installed: true, Version: "v1.19.32", Service: service.Status{State: tc.state, Active: tc.state == "active"},
			}})
			m.locale = i18n.New(language)
			m.width, m.height = 40, 16
			m.openWizard(false)
			m.wizard.Focus = "back"
			m.wizard.UpgradeCheck = app.CoreUpdateCheck{InstalledVersion: "v1.19.32", LatestVersion: "v1.19.33", Channel: mihomo.ChannelStable, Status: mihomo.UpdateAvailable, CheckedAt: time.Now()}
			screen, _ := m.renderWizard("")
			plain := ansi.Strip(screen)
			impactStart := strings.Split(layout.Wrap(m.tr(tc.impact), m.width-2*widget.DialogInset), "\n")[0]
			for _, expected := range []string{"v1.19.32 → v1.19.33", m.tr("core_update.stable"), m.tr("core_update.service_status"), impactStart, m.tr("core_update.upgrade")} {
				if !strings.Contains(plain, expected) {
					t.Fatalf("%s/%s compact review hides %q: \n%s", language, tc.state, expected, plain)
				}
			}
		}
	}
}

func TestCoreUpdateCheckFailureHasRetryFocusAndClosedWizardDoesNotRetryOnNetworkSave(t *testing.T) {
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true, Version: "v1.19.32"}, checkUpdate: func(context.Context, mihomo.Channel, download.Config) (app.CoreUpdateCheck, error) {
		return app.CoreUpdateCheck{}, errors.New("fixture network error")
	}})
	m.openWizard(false)
	cmd := m.checkCoreUpdate()
	m, _ = update(m, actionCmd(t, cmd)())
	if m.wizard.Problem == "" || m.wizard.Focus != "check-update" {
		t.Fatal("failed check did not focus the visible retry action")
	}
	m.wizard.Open = false
	m.openDownloads()
	m.downloads.Draft = download.Config{Method: download.MethodProxy, ProxyURL: "socks5://127.0.0.1:1080"}
	m, save := activateWizard(m, "save-network")
	m, _ = update(m, actionCmd(t, save)())
	if m.downloads.Open || m.busy || m.downloads.Saved.Method != download.MethodProxy {
		t.Fatal("network-only settings triggered a stale update operation")
	}
}
