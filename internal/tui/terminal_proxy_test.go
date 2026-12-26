package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
)

type terminalBackend struct {
	*fakeBackend
	calls      int
	starts     int
	startError error
	fail       bool
}

func (b *terminalBackend) SetTerminalProxy(_ context.Context, enabled bool) error {
	b.calls++
	if b.fail {
		return errors.New("installation failed")
	}
	b.snapshot.TerminalProxy.Desired = enabled
	if enabled && !b.snapshot.TerminalProxy.Loaded {
		b.snapshot.TerminalProxy.Installed = true
		b.snapshot.TerminalProxy.State = "pending"
	}
	return nil
}

func (b *terminalBackend) UpdateTerminalIntegration(context.Context) error {
	b.snapshot.TerminalProxy.State = "off"
	b.snapshot.TerminalProxy.Installed = true
	return nil
}

func TestOutdatedTerminalIntegrationCanUpdateWithStoppedCore(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.Service.Active = false
	b.snapshot.TerminalProxy = shellproxy.Status{Shell: "bash", State: "outdated"}
	m := ready(b.fakeBackend)
	m.backend = b
	defer m.stopRuntime()
	card := overviewFrame(m.navigationOptions()).Card("overview.card.dashboard.overview.network", 80)
	if hasAction(card.Targets, "terminal.updateIntegration") || hasAction(card.Targets, "terminal.toggle") || !hasAction(card.Targets, "network.configure") {
		t.Fatal("outdated integration should only offer configuration")
	}
	m = openTerminalSettingsForTest(t, m)
	if m.network.Focus != "terminal.updateIntegration" || !hasAction(m.targets, "terminal.updateIntegration") {
		t.Fatal("settings did not offer the integration update")
	}
	m.activateNetwork("terminal.default")
	if m.activateNetwork("terminal.updateIntegration") != nil || !m.network.Open || m.busy {
		t.Fatal("an update could discard unsaved settings")
	}
	m.activateNetwork("terminal.default")
	cmd := m.activateNetwork("terminal.updateIntegration")
	if cmd == nil || !m.busy {
		t.Fatal("missing update operation")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if b.calls != 0 || !m.snapshot.TerminalProxy.Installed || m.snapshot.TerminalProxy.Desired {
		t.Fatal("update changed session proxy intent or failed to refresh the snapshot")
	}
}

func TestFirstTerminalProxyEnableInstallsWithoutConfirmationAndAwaitsActivation(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.Service.State, b.snapshot.Service.Active = "active", true
	b.snapshot.TerminalProxy = shellproxy.Status{Shell: "bash", State: "uninstalled"}
	m := ready(b.fakeBackend)
	m.backend = b
	defer m.stopRuntime()
	m.width, m.height = 120, 32
	cmd := m.activate("terminal.toggle")
	if m.form != "" || b.calls != 0 || !m.busy || cmd == nil {
		t.Fatal("first enable must directly start the asynchronous operation")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if b.calls != 1 || !m.snapshot.TerminalProxy.Installed || m.snapshot.TerminalProxy.Applied || m.snapshot.TerminalProxy.State != "pending" {
		t.Fatal("saved request was confused with applied environment")
	}
	cmd = m.activate("terminal.toggle")
	m, _ = update(m, actionCmd(t, cmd)())
	if b.calls != 2 || m.snapshot.TerminalProxy.Desired {
		t.Fatal("disable reinstalled or lost request")
	}
}

func TestTerminalProxyInstallationFailureDoesNotSaveSuccess(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend(), fail: true}
	b.snapshot.Service.State, b.snapshot.Service.Active = "active", true
	b.snapshot.TerminalProxy = shellproxy.Status{Shell: "zsh", State: "uninstalled"}
	m := ready(b.fakeBackend)
	m.backend = b
	defer m.stopRuntime()
	m.width, m.height = 120, 32
	cmd := m.activate("terminal.toggle")
	m, _ = update(m, actionCmd(t, cmd)())
	if b.calls != 1 || m.snapshot.TerminalProxy.Desired || m.snapshot.TerminalProxy.Installed || m.failure == "" {
		t.Fatal("failed install claimed success")
	}
}

func TestOverviewTerminalProxyShowsDesiredAndAppliedSeparately(t *testing.T) {
	for state, want := range map[string]string{
		"uninstalled": "dashboard.network.notSetUp",
		"incomplete":  "dashboard.network.incomplete",
		"conflict":    "dashboard.network.error",
		"error":       "dashboard.status.unknown", // No acknowledgment was read.
		"off":         "dashboard.network.off",
		"on":          "dashboard.network.on",
		"customized":  "dashboard.network.customized",
		"pending":     "dashboard.network.pending",
		"enabling":    "dashboard.network.enabling",
		"disabling":   "dashboard.network.disabling",
		"unsupported": "",
	} {
		o := dashboardOptions{Snapshot: hostTUNBackend().snapshot}
		o.Snapshot.Service.Active, o.Snapshot.Service.State, o.Snapshot.TerminalPort = true, "active", 7897
		o.Snapshot.TerminalProxy = shellproxy.Status{State: state, Desired: state == "pending" || state == "customized", Pending: state == "pending", ActivationCommand: "source '/private/example/bash.sh'"}
		for _, width := range []int{16, 40, 100} {
			card := overviewFrame(o).Card("overview.card.dashboard.overview.network", width)
			assertCanvas(t, strings.Join(card.Lines, "\n"), width, len(card.Lines))
			assertRegions(t, card.Targets, width, len(card.Lines))
			if state == "unsupported" {
				if hasAction(card.Targets, "terminal.toggle") || width >= 40 && !strings.Contains(ansi.Strip(strings.Join(card.Lines, "\n")), o.Locale.T("terminal.title")) {
					t.Fatal("unsupported shell exposed a terminal proxy control")
				}
				continue
			}
			if width >= 100 {
				row := ansi.Strip(card.Lines[3])
				switching := state == "pending" || state == "enabling" || state == "disabling"
				if !strings.Contains(row, o.Locale.T("terminal.title")) || switching != strings.Contains(row, o.Locale.T(want)) {
					t.Fatalf("terminal row leaked %s state", state)
				}
			}
			if state == "customized" {
				if enabled, ok := o.networkView().TerminalStatus().Toggle.Intent(); enabled || !ok || !hasAction(card.Targets, "terminal.toggle") {
					t.Fatal("customized environment must still allow turning the terminal proxy off")
				}
			}
			if state == "pending" && (hasAction(card.Targets, "terminal.activation") || !hasAction(card.Targets, "network.configure")) {
				t.Fatal("pending activation should be accessed through configuration")
			}
		}
	}
}

func TestLoadedTerminalCanToggleAfterAnotherTerminalUninstallsFiles(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.Service.State, b.snapshot.Service.Active = "active", true
	b.snapshot.TerminalProxy = shellproxy.Status{Shell: "bash", State: "off", Loaded: true}
	m := ready(b.fakeBackend)
	m.backend = b
	defer m.stopRuntime()
	cmd := m.activate("terminal.toggle")
	if m.form != "" || !m.busy || cmd == nil {
		t.Fatal("loaded terminal requested another install")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if b.calls != 1 || m.snapshot.TerminalProxy.Installed {
		t.Fatal("loaded hook was not reused")
	}
}

func TestTerminalSwitchNeedsAnObservedRequestToRecoverFromShellErrors(t *testing.T) {
	o := dashboardOptions{Snapshot: hostTUNBackend().snapshot}
	o.Snapshot.Service.State, o.Snapshot.Service.Active = "active", true
	for _, state := range []string{"", "conflict", "error"} {
		o.Snapshot.TerminalProxy = shellproxy.Status{State: state}
		if _, actionable := o.networkView().TerminalStatus().Toggle.Intent(); actionable {
			t.Fatalf("offered to invert an unread request in state %q", state)
		}
	}
	o.Snapshot.TerminalProxy = shellproxy.Status{State: "error", Loaded: true, Revision: 7, Desired: true}
	if target, ok := o.networkView().TerminalStatus().Toggle.Intent(); !ok || target {
		t.Fatal("a failed shell acknowledgment should still allow cancelling a known request")
	}
}

func TestTerminalAuthAllowsSavedAccountsAndKeepsWaitingCancellable(t *testing.T) {
	o := dashboardOptions{Snapshot: hostTUNBackend().snapshot}
	o.Snapshot.Service.Active = true
	o.Snapshot.TerminalAuthRequired = true
	for _, state := range []string{"off", "waiting"} {
		o.Snapshot.TerminalProxy = shellproxy.Status{State: state, Desired: state == "waiting"}
		sw := o.networkView().TerminalStatus()
		want, canToggle := sw.Toggle.Intent()
		if sw.Message != o.Locale.T("settings.network.authMismatch") || canToggle != (state == "waiting") || want {
			t.Fatalf("incorrect authentication action for %s", state)
		}
	}
	o.Snapshot.RuntimeSettings.ProxyUserCount = 2
	o.Snapshot.TerminalProxy = shellproxy.Status{State: "off", Loaded: true}
	sw := o.networkView().TerminalStatus()
	if want, ok := sw.Toggle.Intent(); !ok || !want || sw.Message != "" {
		t.Fatal("saved proxy accounts should allow enabling an authenticated listener")
	}
}

func (b *terminalBackend) EnsureTerminalProxy(ctx context.Context) (shellproxy.Status, error) {
	b.starts++
	if b.startError != nil {
		return shellproxy.Status{}, b.startError
	}
	b.snapshot.Service.State, b.snapshot.Service.Active, b.snapshot.TerminalPort = "active", true, 7897
	err := b.SetTerminalProxy(ctx, true)
	return b.snapshot.TerminalProxy, err
}

func TestTerminalStartsAfterConfirmationAndOffersActivation(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.TerminalProxy = shellproxy.Status{State: "off", Shell: "bash"}
	m := ready(b.fakeBackend)
	defer m.stopRuntime()
	m.backend = b
	m.focus, m.width, m.height = "terminal.toggle", 120, 32
	m.layout()
	enter := special(tea.KeyEnter)
	m, _ = update(m, enter)
	if m.form != terminalForm || m.terminalPrompt.focus != "terminalPrompt.cancel" || b.starts != 0 {
		t.Fatal("must require explicit confirmation")
	}
	m, _ = update(m, enter)
	if m.form != "" || m.busy {
		t.Fatal("default action must cancel")
	}
	m, _ = update(m, enter)
	m, _ = update(m, special(tea.KeyTab))
	m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
	if m.busy || m.form != terminalForm {
		t.Fatal("repeat started core")
	}
	m, cmd := update(m, enter)
	b.snapshot.TerminalProxy.Pending = true
	b.snapshot.TerminalProxy.ActivationCommand = "source '/home/a b/bash.sh'"
	m, _ = update(m, actionCmd(t, cmd)())
	if b.starts != 1 || b.calls != 1 || m.form != terminalForm || !strings.Contains(ansi.Strip(m.screen), "source '/home/a b/bash.sh'") {
		t.Fatal(m.form, ansi.Strip(m.screen))
	}
	m, _ = update(m, special(tea.KeyEsc))
	if m.form != "" || m.quitting || !m.snapshot.TerminalProxy.Desired {
		t.Fatal("later should retain the request")
	}
	m.offerTerminalActivation()
	m.layout()
	m.snapshot.TerminalProxy.State = "off"
	m, _ = update(m, enter)
	if m.quitting || m.form != "" || m.exitResult.ActivationToPaste != "" {
		t.Fatal("stale command was offered")
	}
}

func TestTerminalActivationExitResult(t *testing.T) {
	const command = "source '/home/a b/bash.sh'"
	for _, tc := range []struct{ action, want string }{
		{"enter", command}, {"click", command}, {"later", ""}, {"quit", ""},
	} {
		t.Run(tc.action, func(t *testing.T) {
			b := hostTUNBackend()
			b.snapshot.TerminalProxy = shellproxy.Status{State: "pending", Pending: true, Desired: true, ActivationCommand: command}
			m := ready(b)
			defer m.stopRuntime()
			m.form = terminalForm
			m.terminalPrompt = terminalPrompt{command: command, focus: "terminalPrompt.confirm"}
			m.layout()
			switch tc.action {
			case "enter":
				m, _ = update(m, special(tea.KeyEnter))
			case "click":
				m, _ = clickTarget(t, m, "terminalPrompt.confirm")
			case "later":
				m, _ = update(m, special(tea.KeyEsc), key("q"))
			case "quit":
				m, _ = update(m, key("q"))
			}
			if !m.quitting || m.exitResult.ActivationToPaste != tc.want {
				t.Fatalf("quitting=%t, activation to paste=%q, want %q", m.quitting, m.exitResult.ActivationToPaste, tc.want)
			}
		})
	}
}

func TestTerminalStartPortRetryKeepsProxyRequest(t *testing.T) {
	conflict := testStartConflict(7897, 7898)
	b := &terminalBackend{fakeBackend: hostTUNBackend(), startError: conflict}
	b.snapshot.TerminalProxy = shellproxy.Status{State: "off", Shell: "bash", Loaded: true}
	b.startWithPort = func(_ context.Context, c *app.StartPortConflict, port int) error {
		if c != conflict || port != 7898 {
			t.Fatal("unexpected retry")
		}
		b.snapshot.Service.State, b.snapshot.Service.Active, b.snapshot.TerminalPort = "active", true, port
		return nil
	}
	m := ready(b.fakeBackend)
	defer m.stopRuntime()
	m.backend = b
	m.width, m.height = 120, 32
	cmd := m.startTerminalProxy(nil, 0)
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.network.Open || !m.network.StartTerminal || b.calls != 0 {
		t.Fatal("missing port review")
	}
	cmd = m.startPortAction("ports.start")
	m, _ = update(m, actionCmd(t, cmd)())
	if b.starts != 1 || b.calls != 1 || !m.snapshot.TerminalProxy.Desired || m.network.Open {
		t.Fatal("retry lost proxy request or tried to restart")
	}
}
