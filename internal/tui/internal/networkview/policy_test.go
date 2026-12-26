package networkview

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestTerminalIssuesSeparateOverviewFromReason(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		v := State{Locale: i18n.New(lang)}
		v.Snapshot.Installed, v.Snapshot.Service.Active = true, true
		for _, tc := range []struct {
			shell            shellproxy.Status
			port             app.TerminalPortIssue
			overview, reason string
		}{
			{shellproxy.Status{State: "conflict", Diagnostic: fs.ErrPermission}, 0, "dashboard.network.error", "settings.network.fileDenied"},
			{shellproxy.Status{State: "conflict", Diagnostic: diag.New("diagnostic.shell.referenceConflict", "check the existing lazyclash startup reference in %s for edits or duplicates, then retry", "rc")}, 0, "dashboard.network.error", "settings.network.hookConflict"},
			{shellproxy.Status{State: "error", HookConfirmed: true}, 0, "dashboard.network.error", "settings.network.syncFailed"},
			{shellproxy.Status{State: "error"}, 0, "dashboard.status.unknown", "settings.network.syncUnknown"},
			{shellproxy.Status{State: "unsupported"}, app.TerminalPortDisabled, "dashboard.status.unavailable", "settings.network.portDisabled"},
			{shellproxy.Status{State: "unsupported"}, app.TerminalBindExcluded, "dashboard.status.unavailable", "settings.network.bindExcluded"},
			{shellproxy.Status{State: "unsupported"}, app.TerminalAccessDenied, "dashboard.status.unavailable", "settings.network.accessDenied"},
			{shellproxy.Status{State: "unsupported"}, app.TerminalProbeFailed, "dashboard.status.unknown", "settings.network.probeFailed"},
			{shellproxy.Status{State: "unsupported"}, 0, "dashboard.status.unknown", "network.manualConfig.noPort"},
		} {
			v.Snapshot.TerminalProxy, v.Snapshot.TerminalPortIssue = tc.shell, tc.port
			for _, overview := range []bool{true, false} {
				v.Overview = overview
				want := tc.reason
				if overview {
					want = tc.overview
				}
				c := v.TerminalStatus()
				if c.Label() != v.Locale.T(want) || c.Waiting || c.Toggle.Enabled() || (c.Color == theme.Error) != (tc.overview == "dashboard.network.error") {
					t.Fatalf("%s: want %s, got %+v", lang, want, c)
				}
			}
		}
	}
}

func TestTerminalDiagnosticKeepsPathsAndRejectsStaleDetails(t *testing.T) {
	v := State{Locale: i18n.New(i18n.Chinese)}
	path := &fs.PathError{Op: "open", Path: "/home/demo/.bashrc", Err: fs.ErrPermission}
	tm := &v.Snapshot.TerminalProxy
	tm.State, tm.Diagnostic, tm.Detail = "conflict", path, path.Error()
	if v.TerminalDiagnostic() != v.Locale.T("network.terminalConfig.readDenied", path.Path) {
		t.Fatal("missing localized file access diagnostic")
	}
	tm.Detail = "new issue"
	if v.TerminalDiagnostic() != tm.Detail {
		t.Fatal("an old file diagnostic replaced a newer issue")
	}
	tm.State = "error"
	for code, reason := range map[string]string{"diagnostic.shell.ackInvalid": "settings.network.ackInvalid", "diagnostic.shell.ackRead": "settings.network.ackRead"} {
		tm.Diagnostic = diag.New(code, "receipt error")
		tm.Detail = tm.Diagnostic.Error()
		if issue := v.TerminalIssue(); issue.Summary != "dashboard.status.unknown" || issue.Reason != reason {
			t.Fatalf("receipt error %s: got %+v", code, issue)
		}
	}
	v.StateUnavailable = true
	if v.TerminalDiagnostic() != "" || v.TerminalIssue().Reason != "" {
		t.Fatal("expired snapshot retained a specific cause")
	}
}

func TestRouteCheckFailureRequiresReviewWithoutChangingPolicy(t *testing.T) {
	for _, saved := range []bool{true, false} {
		v := State{Overview: true}
		s := &v.Snapshot
		s.Installed, s.Capabilities.TUN.Supported, s.Service.Active = true, true, true
		s.TUN, s.TUNError = saved, "route lookup failed"
		c := v.TUNStatus()
		if c.Label() != v.Locale.T("dashboard.status.unknown") || c.Toggle.On != saved || c.Toggle.Enabled() || !v.CanReviewTUN() {
			t.Fatalf("uncertain routes with saved policy %v: %+v", saved, c)
		}
		v.Overview = false
		if v.TUNStatus().Label() != v.Locale.T("settings.network.routesUnknown") {
			t.Fatal("settings lost the cause of the unknown state")
		}
		s.TUNError = ""
		if v.CanReviewTUN() || !v.TUNStatus().Toggle.Enabled() {
			t.Fatal("an unobserved snapshot with no routing failure should retain normal controls")
		}
	}
}

func TestDetailsRemainDistinctFromNetworkControl(t *testing.T) {
	var v State
	if v.CanConfigure() || v.FirstDetail() != "" {
		t.Fatal("no core or managed desktop should leave no settings entry")
	}
	v.Snapshot.Installed = true
	rows := []Detail{{"network.terminalDetails", "terminal"}, {"network.systemDetails", "system"}, {"network.tunDetails", "tun"}, {"network.bypassDetails", "bypass"}}
	if !slices.Equal(v.Details(), rows) || v.FirstDetail() != rows[0].ID || !v.CanConfigure() ||
		v.HasDesktop() || v.DesktopAction() != "" || v.CanEditTUN() {
		t.Fatal("a headless user needs offline bypass settings and read-only TUN help, not live controls")
	}
	v.Snapshot.Installed = false
	v.Snapshot.Capabilities.SystemProxy.Supported = true
	v.Snapshot.SystemProxy = app.SystemProxyStatus{State: "conflict", CanDisable: true}
	if !slices.Equal(v.Details(), rows[1:2]) || v.FirstDetail() != rows[1].ID || v.DesktopAction() != "system.release" {
		t.Fatal("only the owned desktop may be released after uninstall")
	}
}

func TestNetworkActionsFollowCurrentObservation(t *testing.T) {
	var v State
	v.Snapshot.Installed, v.Snapshot.Service.Active = true, true
	v.Snapshot.Capabilities.SystemProxy.Supported = true
	v.Snapshot.Capabilities.TUN.Supported = true
	v.Snapshot.SystemProxy = app.SystemProxyStatus{State: "off", CanEnable: true}
	v.Snapshot.TerminalProxy = shellproxy.Status{State: "off"}
	for _, test := range []struct {
		state             string
		busy, stale       bool
		terminal, desktop string
		tun               bool
	}{
		{"ready", false, false, "terminal.toggle", "system.enable", true},
		{"busy", true, false, "", "", false},
		{"stale", false, true, "", "", false},
	} {
		v.Busy, v.StateUnavailable = test.busy, test.stale
		if v.TerminalAction() != test.terminal || v.DesktopAction() != test.desktop || v.CanEditTUN() != test.tun {
			t.Fatalf("%s: unexpected network policy", test.state)
		}
		if v.TerminalStatus().Toggle.Enabled() != (test.terminal != "") ||
			v.DesktopStatus().Toggle.Enabled() != (test.desktop != "") || v.TUNStatus().Toggle.Enabled() != test.tun {
			t.Fatalf("%s: switch could dispatch a different action", test.state)
		}
	}
}

func TestStaleNetworkStatePreservesDisabledSwitchPositions(t *testing.T) {
	v := State{StateUnavailable: true}
	v.Snapshot.Installed, v.Snapshot.TUN = true, true
	v.Snapshot.Capabilities.SystemProxy.Supported = true
	v.Snapshot.SystemProxy = app.SystemProxyStatus{State: "on", CanDisable: true}
	v.Snapshot.TerminalProxy = shellproxy.Status{State: "on", Desired: true}
	for _, id := range []string{"terminal.toggle", "system.toggle", "tun.toggle"} {
		if on, enabled := v.SliderValue(id); !on || enabled {
			t.Fatalf("%s lost the last known position or accepted input", id)
		}
	}
}

func TestTerminalAuthMismatchOnlyBlocksEnabling(t *testing.T) {
	v := State{Overview: true}
	s := &v.Snapshot
	s.Installed, s.Service.Active, s.TerminalAuthRequired, s.TerminalPort = true, true, true, 7890
	for _, tc := range []struct {
		state string
		on    bool
	}{
		{"off", false}, {"uninstalled", false}, {"incomplete", false},
		{"disabling", false}, {"error", false}, {"waiting", true}, {"on", true},
	} {
		s.TerminalProxy = shellproxy.Status{State: tc.state, Desired: tc.on, Revision: 1}
		c := v.TerminalStatus()
		if c.Label() != v.Locale.T("dashboard.network.error") || c.Color != theme.Error || c.Waiting {
			t.Fatalf("%s: expected a visible error without a waiting indicator", tc.state)
		}
		if next, ok := c.Toggle.Intent(); c.Toggle.On != tc.on || ok != tc.on || next {
			t.Fatalf("%s: only an existing request can be cancelled", tc.state)
		}
	}
	v.PendingOperation = "terminal-proxy"
	if c := v.TerminalStatus(); !c.Toggle.Pending || c.Label() != v.Locale.T("dashboard.network.updating") {
		t.Fatal("a cancellation should show its progress")
	}
	v.StateUnavailable = true
	if c := v.TerminalStatus(); c.Toggle.Enabled() || c.Label() != v.Locale.T("dashboard.status.unknown") {
		t.Fatal("a stale observation cannot establish a mismatch")
	}
}

func TestTerminalAvailabilityAndBypassKeepReleaseAvailable(t *testing.T) {
	v := State{Overview: true, Locale: i18n.New(i18n.Chinese)}
	s := &v.Snapshot
	s.Installed = true
	s.Service.State = "inactive"
	s.TerminalProxy = shellproxy.Status{State: "off"}
	if on, ok := v.TerminalStatus().Toggle.Intent(); !ok || !on {
		t.Fatal("confirmed stop should allow starting")
	}
	s.Service.SupervisorPID = 123
	if v.TerminalStatus().Toggle.Enabled() {
		t.Fatal("cannot start while supervisor still owns instance")
	}
	s.Service.SupervisorPID = 0
	s.TerminalProxy = shellproxy.Status{State: "on", Desired: true, Applied: true, MixedPort: 7897}
	check := func(label string) {
		t.Helper()
		control := v.TerminalStatus()
		if on, ok := control.Toggle.Intent(); !ok || on || control.Label() != v.Locale.T(label) {
			t.Fatalf("%s: %+v", label, control)
		}
	}
	check("network.manualConfig.stopped")
	s.Service.State, s.Service.Active = "active", true
	s.TerminalPortIssue = app.TerminalProbeFailed
	check("dashboard.status.unknown")
	s.TerminalPortIssue = app.TerminalPortDisabled
	check("dashboard.status.unavailable")
	s.TerminalPortIssue, s.TerminalPort = 0, 7898
	check("dashboard.status.unknown")
	s.TerminalPort = 7897
	check("dashboard.network.on")
	s.TerminalBypass.Current = "*"
	check("terminal.allBypassed")
	s.TerminalProxy.State = "syncing"
	check("dashboard.network.syncing")
}
