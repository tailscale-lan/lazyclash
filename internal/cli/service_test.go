package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

type lifecycleFixture struct {
	action    string
	autostart *bool
	terminal  *bool
	removed   int
	err       error
}

func (f *lifecycleFixture) Control(_ context.Context, action string) error {
	f.action = action
	return f.err
}
func (f *lifecycleFixture) RemoveCore(context.Context) error { f.removed++; return f.err }
func (f *lifecycleFixture) SetAutostart(_ context.Context, enabled bool) error {
	f.autostart = &enabled
	return f.err
}
func (f *lifecycleFixture) SetTerminalProxy(_ context.Context, enabled bool) error {
	f.terminal = &enabled
	return f.err
}

func TestAutostartSetsExplicitValueWithoutChangingProcess(t *testing.T) {
	for _, action := range []string{"enable", "disable"} {
		f := &lifecycleFixture{}
		cmd := autostartCommand(action, func() serviceBackend { return f })
		cmd.SetArgs([]string{})
		if err := cmd.Execute(); err != nil || f.autostart == nil || *f.autostart != (action == "enable") || f.action != "" {
			t.Fatalf("autostart %s: %+v, %v", action, f, err)
		}
	}
}

func TestOffOnlyStopsAfterSuccessfulDisableRequestAndExplicitFlag(t *testing.T) {
	for _, tc := range []struct {
		args   []string
		err    error
		action string
	}{
		{[]string{}, nil, ""},
		{[]string{"--stop"}, nil, "stop"},
		{[]string{"--stop"}, errors.New("unverified shell"), ""},
	} {
		f := &lifecycleFixture{err: tc.err}
		cmd := offCommand(func() terminalBackend { return f })
		cmd.SetArgs(tc.args)
		var out, stderr bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&stderr)
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		if err := cmd.Execute(); !errors.Is(err, tc.err) || f.terminal == nil || *f.terminal || f.action != tc.action {
			t.Fatalf("off %v: %+v, %v", tc.args, f, err)
		}
		if strings.Contains(stderr.String(), "Mihomo") != (tc.action == "stop") || (out.Len() != 0) != (tc.err == nil) {
			t.Fatalf("off %v: stdout=%q stderr=%q", tc.args, out.String(), stderr.String())
		}
	}
}

func TestUninstallRequiresExplicitNonInteractiveConfirmation(t *testing.T) {
	for _, args := range [][]string{{}, {"--yes=false"}, {"-y=false"}, {"--yes", "extra"}} {
		cmd := uninstallCommand(func() removalBackend {
			t.Fatal("unconfirmed or invalid uninstall accessed the backend")
			return nil
		})
		cmd.SetArgs(args)
		cmd.SetIn(strings.NewReader("y\n"))
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SilenceUsage, cmd.SilenceErrors = true, true
		if err := cmd.ExecuteContext(t.Context()); ExitCode(err) != 2 || out.Len() != 0 {
			t.Fatalf("%v: error=%v output=%q", args, err, out.String())
		}
	}
}

func TestUninstallConfirmationDefaultsToCancel(t *testing.T) {
	for _, tc := range []struct {
		answer    string
		wantCalls int
	}{
		{"\n", 0}, {"n\n", 0}, {"", 0}, {"maybe\ny\n", 0},
		{"y\n", 1}, {" YES \n", 1},
	} {
		f := &lifecycleFixture{}
		cmd := uninstallCommand(func() removalBackend { return f })
		cmd.SetContext(t.Context())
		cmd.SetIn(strings.NewReader(tc.answer))
		var out, stderr bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&stderr)
		// Run the prompt after the terminal check, as in the upgrade tests.
		err := cmd.RunE(cmd, nil)
		if (err == nil) != (tc.wantCalls == 1) || f.removed != tc.wantCalls ||
			out.Len() != 0 || strings.Count(stderr.String(), "[y/N]") != 1 {
			t.Fatalf("answer=%q removed=%d err=%v stdout=%q stderr=%q", tc.answer, f.removed, err, out.String(), stderr.String())
		}
	}
}

func TestUninstallDelegatesLifecycleToSharedRemoval(t *testing.T) {
	for _, flag := range []string{"-y", "--yes"} {
		f := &lifecycleFixture{err: errors.New("stop failed")}
		cmd := uninstallCommand(func() removalBackend { return f })
		cmd.SetArgs([]string{flag})
		cmd.SetIn(strings.NewReader("n\n"))
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SilenceUsage, cmd.SilenceErrors = true, true
		if err := cmd.ExecuteContext(t.Context()); !errors.Is(err, f.err) || f.removed != 1 || f.action != "" || out.Len() != 0 {
			t.Fatalf("%s: unexpected uninstall %+v, error=%v output=%q", flag, f, err, out.String())
		}
	}
}

func TestServiceCommandsUseSharedLifecycle(t *testing.T) {
	for _, action := range []string{"start", "stop", "restart"} {
		t.Run(action, func(t *testing.T) {
			f := &lifecycleFixture{}
			cmd := serviceCommand(action, func() serviceBackend { return f })
			if err := cmd.Execute(); err != nil || f.action != action {
				t.Fatalf("action=%q err=%v", f.action, err)
			}
		})
	}
}
