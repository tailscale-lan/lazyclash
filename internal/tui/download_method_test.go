package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/prefs"
)

func clearDownloadProxyEnvironment(t *testing.T) {
	t.Helper()
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY"} {
		t.Setenv(name, "")
		t.Setenv(strings.ToLower(name), "")
	}
}

func TestDownloadTabsFollowDraftAndKeyboardOrder(t *testing.T) {
	clearDownloadProxyEnvironment(t)
	for _, size := range [][2]int{{160, 45}, {80, 24}, {60, 20}, {40, 16}} {
		m := ready(&fakeBackend{})
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m.openDownloads()
		m.layout()
		for _, method := range []string{"direct", "accelerated", "proxy"} {
			if m.downloads.Draft.Method != method || m.wizard.Focus != "method-"+method {
				t.Fatalf("size %v: selected %q, focus %q, want %q", size, m.downloads.Draft.Method, m.wizard.Focus, method)
			}
			doc, _, _ := m.wizardDocument(80)
			if hasAction(doc.Targets, "method-environment") || hasAction(doc.Targets, "prefix") != (method == "accelerated") || hasAction(doc.Targets, "proxy-url") != (method == "proxy") {
				t.Fatalf("unexpected controls for %s: %+v", method, doc.Targets)
			}
			plain := ansi.Strip(strings.Join(doc.Lines, "\n"))
			if strings.Contains(plain, "(*)") || strings.Contains(plain, "Remember") || strings.Contains(plain, "Not tested") {
				t.Fatalf("unexpected initial dialog content: %s", plain)
			}
			m, _ = update(m, special(tea.KeyRight))
		}
		m, _ = update(m, special(tea.KeyEnd))
		if m.downloads.Draft.Method != "proxy" {
			t.Fatal("End did not reach the last tab")
		}
		m, _ = update(m, special(tea.KeyHome))
		for _, want := range []string{"back", "test", "save-network", "method-direct"} {
			m, _ = update(m, special(tea.KeyTab))
			if m.wizard.Focus != want {
				t.Fatalf("size %v: Tab focused %s, want %s", size, m.wizard.Focus, want)
			}
		}
		m, _ = update(m, shiftTab())
		if m.wizard.Focus != "save-network" {
			t.Fatalf("Shift+Tab focused %s", m.wizard.Focus)
		}
		left, test, save := findTarget(t, m, "back"), findTarget(t, m, "test"), findTarget(t, m, "save-network")
		if left.Y == save.Y {
			if left.Y != test.Y || left.X+left.W != test.X || test.X+test.W != save.X {
				t.Fatalf("size %v: separated footer buttons: %v %v %v", size, left, test, save)
			}
		} else if test.Y != left.Y+1 || save.Y != test.Y+1 || left.X != test.X || test.X != save.X || left.W != test.W || test.W != save.W {
			t.Fatalf("size %v: expected one equal-width column: %v %v %v", size, left, test, save)
		}
	}
}

func TestSavedEnvironmentTabRemainsReachableWithoutProxy(t *testing.T) {
	clearDownloadProxyEnvironment(t)
	m := ready(&fakeBackend{prefs: prefs.Values{Network: download.Config{Method: download.MethodEnvironment}}})
	m.openDownloads()
	doc, _, _ := m.wizardDocument(100)
	if !hasAction(doc.Targets, "method-environment") || m.wizard.Focus != "method-environment" {
		t.Fatal("saved environment tab is unavailable")
	}
}

func TestOverviewRequestsMissingAcceleratorAndReusesSavedAddress(t *testing.T) {
	const prefix = "https://custom.example/"
	for _, saved := range []string{"", prefix} {
		m := ready(&fakeBackend{prefs: prefs.Values{Network: download.Config{Method: download.MethodDirect, Prefix: saved}}})
		cmd := m.applyInstallChoice("setup.method", download.MethodAccelerated)
		if m.downloads.Prefix.Value() != saved {
			t.Fatalf("saved prefix %q: editor=%q", saved, m.downloads.Prefix.Value())
		}
		if saved == "" {
			if m.busy || m.focus != "setup.prefix" || !m.downloads.Prefix.Focused() || m.inlineCanInstall() || m.downloads.Saved.Method != download.MethodDirect {
				t.Fatal("an empty accelerator must prompt for an address before saving or downloading")
			}
			m.layout()
			m, _ = update(m, paste(prefix), special(tea.KeyEnter))
			m, cmd = update(m, special(tea.KeyEnter))
		}
		if m.job != "save-network" {
			t.Fatalf("expected address to be saved, got job %q", m.job)
		}
		m, _ = update(m, inlineOperationMsg(t, cmd))
		want := download.Config{Method: download.MethodAccelerated, Prefix: prefix}
		if m.downloads.Open || m.downloads.Saved != want {
			t.Fatalf("saved prefix %q: overview route=%+v", saved, m.downloads.Saved)
		}
	}
}

func TestInlineProxyAddressValidatesSavesAndRechecks(t *testing.T) {
	var writes, checks []download.Config
	b := &fakeBackend{
		save: func(_ context.Context, cfg download.Config) error {
			writes = append(writes, cfg)
			return nil
		},
		checkUpdate: func(_ context.Context, channel mihomo.Channel, cfg download.Config) (app.CoreUpdateCheck, error) {
			checks = append(checks, cfg)
			return app.CoreUpdateCheck{LatestVersion: "v1.19.34", Channel: channel}, nil
		},
	}
	m := newTestModel(t.Context(), b, "en")
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
	m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	previous := m.inlineVersionCtx
	if previous == nil {
		t.Fatal("expected the initial direct version lookup")
	}
	m, _ = clickTarget(t, m, "setup.method")
	m, _ = update(m, special(tea.KeyDown)) // GitHub acceleration
	m, _ = update(m, special(tea.KeyDown)) // Custom proxy
	m, _ = update(m, special(tea.KeyEnter))
	if m.downloads.Open || m.focus != "setup.proxy-url" || !m.downloads.Proxy.Focused() {
		t.Fatalf("choosing a new proxy should focus its inline address, focus=%q", m.focus)
	}
	m, _ = update(m, paste("invalid"), special(tea.KeyEnter))
	if m.inlineCanInstall() || m.downloads.Proxy.Err == nil || m.focus != "setup.proxy-url" || len(writes) != 0 || m.busy {
		t.Fatal("invalid proxy was accepted or its field lost focus")
	}
	m, _ = clickTarget(t, m, "setup.proxy-url.clear")
	const address = "socks5://127.0.0.1:1080"
	m, _ = update(m, tea.PasteMsg{Content: address})
	if !m.inlineCanInstall() || hasAction(m.targets, "setup.save-route") {
		t.Fatal("valid address must enable installation without a separate apply action")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.focus != "setup.install" || len(writes) != 0 {
		t.Fatal("finishing the address must only focus Install")
	}
	m, _ = update(m, inlineVersionMsg{ctx: previous, err: errors.New("the previous route timed out")})
	if !m.inlineCanInstall() || m.focus != "setup.install" || m.wizard.Problem != "" || previous.Err() == nil {
		t.Fatal("the old route lookup survived the address change or disturbed the new installation")
	}
	m, save := update(m, special(tea.KeyEnter))
	if m.job != "save-network" {
		t.Fatalf("submitting a proxy started %q", m.job)
	}
	m, check := update(m, inlineOperationMsg(t, save))
	m, _ = update(m, inlineOperationMsg(t, check))
	want := download.Config{Method: download.MethodProxy, ProxyURL: address}
	if len(writes) != 1 || writes[0] != want || len(checks) != 1 || checks[0] != want || m.downloads.Saved != want ||
		m.job != "resolve" || !m.wizard.InstallRequested || m.downloads.Open {
		t.Fatalf("expected one save followed by installation through the selected proxy: writes=%+v checks=%+v", writes, checks)
	}
}

func TestInlineInstallRetainsProxyAfterSaveFailure(t *testing.T) {
	var writes int
	m := ready(&fakeBackend{save: func(context.Context, download.Config) error {
		writes++
		if writes == 1 {
			return errors.New("preferences are read-only")
		}
		return nil
	}})
	m.applyInstallChoice("setup.method", download.MethodProxy)
	m.layout()
	const address = "http://127.0.0.1:7890"
	m, _ = update(m, tea.PasteMsg{Content: address})
	m, _ = update(m, special(tea.KeyEnter))
	m, save := update(m, special(tea.KeyEnter))
	m, _ = update(m, inlineOperationMsg(t, save))
	if m.downloads.Proxy.Value() != address || !m.inlineCanInstall() || m.wizard.InstallRequested || m.busy || m.wizard.Problem == "" {
		t.Fatal("failed save should keep the draft and allow an explicit retry")
	}
	m, retry := clickTarget(t, m, "setup.install")
	m, _ = update(m, inlineOperationMsg(t, retry))
	if writes != 2 || m.downloads.Saved.ProxyURL != address || m.job != "check-update" || !m.wizard.InstallRequested {
		t.Fatal("retry should resume installation only after the proxy is saved")
	}
}

func TestDiscardingInvalidInlineRouteRestoresInstall(t *testing.T) {
	m := ready(&fakeBackend{})
	m.wizard.UpdateCheck.LatestVersion = "v1.19.34"
	m.applyInstallChoice("setup.method", download.MethodProxy)
	m.layout()
	m, _ = update(m, paste("invalid"), special(tea.KeyEnter))
	if m.wizard.FailedKind != "save-network" || m.inlineCanInstall() {
		t.Fatal("invalid address must be corrected before installation")
	}
	m.applyInstallChoice("setup.method", "configure")
	m, _ = update(m, special(tea.KeyEscape))
	if m.downloads.Open || m.downloads.Changed() || m.wizard.Problem != "" || !m.inlineCanInstall() {
		t.Fatal("discarding the invalid address did not restore the saved route")
	}
}

func TestAccelerationPreviewExpandsTheActualFullURL(t *testing.T) {
	m := ready(&fakeBackend{})
	m.openDownloads()
	m.downloads.Draft = download.Config{Method: "accelerated", Prefix: "https://accelerator.example.invalid/"}
	m.wizard.Release = testRelease()
	setProxyTestGroup(&m, "PROXY")
	doc, _, _ := m.wizardDocument(300)
	if strings.Contains(ansi.Strip(strings.Join(doc.Lines, "\n")), testRelease().URL) {
		t.Fatal("full URL preview should be collapsed initially")
	}
	m.wizardActivate("url-preview")
	if m.proxies.ActiveGroup != "PROXY" {
		t.Fatal("opening a download preview changed the selected proxy group")
	}
	doc, _, _ = m.wizardDocument(300)
	if !strings.Contains(ansi.Strip(strings.Join(doc.Lines, "\n")), m.downloads.Draft.Prefix+testRelease().URL) {
		t.Fatal("expanded preview differs from the requested acceleration URL")
	}
}

func TestEnvironmentProxyStatusNeverDisplaysCredentials(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://sensitive-user:secret-pass@proxy.example.invalid:7890")
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
	m := ready(&fakeBackend{})
	m.openDownloads()
	m.downloads.Draft.Method = "environment"
	doc, _, _ := m.wizardDocument(120)
	plain := ansi.Strip(strings.Join(doc.Lines, "\n"))
	if !strings.Contains(plain, "Environment proxy detected") || strings.Contains(plain, "secret-pass") || strings.Contains(plain, "sensitive-user") {
		t.Fatalf("environment status is missing or exposes credentials: %s", plain)
	}
}

func TestFirstInstallMirrorFollowsInlineChecksAndDownload(t *testing.T) {
	const prefix = "https://mirror.example/"
	want := download.Config{Method: download.MethodAccelerated, Prefix: prefix}
	var calls []download.Config
	b := &fakeBackend{prefs: prefs.Values{FirstInstallMirror: prefix}}
	b.save = func(context.Context, download.Config) error {
		t.Fatal("a default must not save the global download method")
		return nil
	}
	b.checkUpdate = func(_ context.Context, channel mihomo.Channel, cfg download.Config) (app.CoreUpdateCheck, error) {
		calls = append(calls, cfg)
		return app.CoreUpdateCheck{LatestVersion: "v1.19.33", Channel: channel}, nil
	}
	b.resolve = func(_ context.Context, _ string, cfg download.Config) (release.Info, error) {
		calls = append(calls, cfg)
		return testRelease(), nil
	}
	b.install = func(_ context.Context, p app.InstallPlan, cfg download.Config, _ func(download.Progress)) (app.InstallResult, error) {
		calls = append(calls, cfg)
		b.snapshot = onboardingDefaultSnapshot()
		return app.InstallResult{InstalledVersion: p.Release.Version}, nil
	}
	m := newTestModel(t.Context(), b, "en")
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
	m, cmd := update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if m.downloads.Route() != want || m.downloads.Changed() || m.downloads.Prefix.Value() != prefix || !m.inlineCanInstall() {
		t.Fatalf("unexpected initial route: %+v, prefix=%q", m.downloads.Route(), m.downloads.Prefix.Value())
	}
	m, _ = update(m, key("7"))
	m.openDownloads()
	if m.downloads.Route().Method != download.MethodDirect || m.downloads.Changed() {
		t.Fatal("install hint leaked into settings")
	}
	m.closeDownloads()
	m, _ = update(m, key("1"))
	m, cmd = clickTarget(t, m, "setup.install")
	for _, job := range []string{"resolve", "prepare", "install"} {
		if m.job != job {
			t.Fatalf("expected %s, got %q", job, m.job)
		}
		m, cmd = update(m, inlineOperationMsg(t, cmd))
	}
	if len(calls) != 3 || calls[0] != want || calls[1] != want || calls[2] != want {
		t.Fatalf("unexpected check, resolution or download routes: %+v", calls)
	}
	if m.downloads.FirstInstallMirror != "" || m.downloads.Saved.Method != download.MethodDirect || m.downloads.Changed() {
		t.Fatal("hint survived successful installation")
	}
}

func TestFirstInstallMirrorFailureCanSwitchToDirect(t *testing.T) {
	b := &fakeBackend{prefs: prefs.Values{FirstInstallMirror: "https://mirror.example/"}}
	m := ready(b)
	m.checkInstallVersion()
	m, _ = update(m, inlineVersionMsg{ctx: m.inlineVersionCtx, err: errors.New("mirror unavailable")})
	if m.inlineCanInstall() || m.downloads.Route().Method != download.MethodAccelerated {
		t.Fatal("mirror failure silently changed source")
	}
	cmd := m.applyInstallChoice("setup.method", download.MethodDirect)
	m, cmd = update(m, inlineOperationMsg(t, cmd))
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if !m.inlineCanInstall() || m.downloads.Route() != (download.Config{Method: download.MethodDirect}) || m.downloads.FirstInstallMirror != "" {
		t.Fatalf("manual selection did not replace hint: %+v", m.downloads.Route())
	}
}

func TestFirstInstallMirrorRechecksAfterSavingDirectInSettings(t *testing.T) {
	b := &fakeBackend{prefs: prefs.Values{FirstInstallMirror: "https://mirror.example/"}}
	var checked download.Config
	b.checkUpdate = func(_ context.Context, channel mihomo.Channel, cfg download.Config) (app.CoreUpdateCheck, error) {
		checked = cfg
		return app.CoreUpdateCheck{LatestVersion: "v1.19.33", Channel: channel}, nil
	}
	m := ready(b)
	m, _ = update(m, key("7"))
	m.openDownloads()
	m, cmd := update(m, inlineOperationMsg(t, m.saveDownloads()))
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if checked.Method != download.MethodDirect || m.downloads.FirstInstallMirror != "" || m.downloads.Changed() {
		t.Fatalf("saved direct route did not replace the initial mirror: %+v", checked)
	}
}
