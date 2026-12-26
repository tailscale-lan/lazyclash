package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func TestUnsupportedFirstInstallShowsReasonBeforeOnlineAndLocalShortcuts(t *testing.T) {
	reason := diag.New("diagnostic.service.platform", "core management requires Linux")
	b := &fakeBackend{snapshot: app.Snapshot{
		Capabilities: app.Capabilities{Runtime: app.Capability{Reason: reason.Error()}},
		Service:      service.Status{State: "unsupported"}, ServiceError: reason.Error(), ServiceDiagnostic: reason,
	}}
	m := newTestModel(t.Context(), b, "zh-Hans")
	initial := m.snapshotCmd(m.id, m.opCtx, true)()
	m, _ = update(m, tea.WindowSizeMsg{Width: 100, Height: 32})
	m, _ = update(m, initial)
	for _, shortcut := range []string{"i", "b"} {
		m, _ = update(m, key(shortcut))
		body, targets := m.inlineInstallBody(76)
		if m.busy || !m.wizard.Inline || m.wizard.LocalMode || len(targets) != 0 ||
			!strings.Contains(ansi.Strip(body), "内核管理需要 Linux") || m.inlineInstallActivate("setup.install") != nil {
			t.Fatalf("unsupported %s install offered an action or lost the capability reason: %s %#v", shortcut, ansi.Strip(body), targets)
		}
	}
	m, _ = update(m, key("a"))
	if m.page != "profiles" || m.form != "" || hasAction(m.contentTargets(), "profiles.install") || strings.Contains(m.screen, m.tr("profiles.go_install")) {
		t.Fatal("unsupported import shortcut left an unusable installation button")
	}
	if hasAction(settings.Core(m.navigationOptions().settingsView(), 76).Targets, "install") {
		t.Fatal("settings offered an install action on an unsupported platform")
	}
}

func TestFirstInstallUnsupportedReleaseArchitectureOffersLocalFile(t *testing.T) {
	s := app.Snapshot{Capabilities: app.Capabilities{Runtime: app.Capability{Supported: true}},
		ReleaseDownloadDiagnostic: release.CheckArchitecture("riscv64")}
	m := ready(&fakeBackend{snapshot: s})
	m, _ = update(m, key("i"))
	body, targets := m.inlineInstallBody(76)
	if m.busy || !strings.Contains(body, "riscv64") || m.focus != "setup.local" || !hasAction(targets, "setup.local") ||
		hasAction(targets, "setup.version") || hasAction(targets, "setup.resolve") || m.checkInstallVersion() != nil {
		t.Fatalf("unsupported download architecture did not go directly to the local file: %s", ansi.Strip(body))
	}
	m.wizard.Local.SetValue("/tmp/mihomo")
	if !m.inlineCanInstall() {
		t.Fatal("unsupported download architecture blocked a local executable")
	}
}
