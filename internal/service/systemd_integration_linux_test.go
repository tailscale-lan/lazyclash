package service

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Explicitly opt in on a dedicated Linux VM. These queries use the real
// manager and logind, without installing a unit or changing linger.
func TestSystemdManagerIntegration(t *testing.T) {
	if os.Getenv("LAZYCLASH_TEST_SYSTEMD") != "1" {
		t.Skip("set LAZYCLASH_TEST_SYSTEMD=1 on a dedicated systemd test machine")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	s, err := NewSystemd(fmt.Sprintf("lazyclash-property-check-%d-%d", os.Getpid(), time.Now().UnixNano()))
	testutil.NoError(t, err)
	testutil.NoError(t, s.CheckPersistent(ctx))
	testutil.NoError(t, s.Available(ctx))
	status, err := s.Inspect(ctx)
	if err != nil || status.State != "not-found" || status.Active || status.PID != 0 || status.Scope != CurrentScope() {
		t.Fatalf("unexpected absent service status: %+v, error: %v", status, err)
	}
	if s.Scope == User && (!status.LingerKnown || !status.Linger) || s.Scope == System && status.LingerKnown {
		t.Fatalf("incorrect scope-specific linger state: %+v", status)
	}
	t.Logf("actual manager queries passed: scope=%s, state=%s, lingerKnown=%t, linger=%t", status.Scope, status.State, status.LingerKnown, status.Linger)
}

// This opt-in experiment owns only a uniquely named, short-lived transient
// sleep service. It never starts or changes a user's Mihomo unit.
func TestSystemdProcessUptimeIntegration(t *testing.T) {
	if os.Getenv("LAZYCLASH_TEST_SYSTEMD_UPTIME") != "1" {
		t.Skip("set LAZYCLASH_TEST_SYSTEMD_UPTIME=1 on a dedicated systemd test machine")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	s, err := NewSystemd(fmt.Sprintf("lazyclash-uptime-check-%d-%d", os.Getpid(), time.Now().UnixNano()))
	testutil.NoError(t, err)
	sleep, err := exec.LookPath("sleep")
	testutil.NoError(t, err)
	name := s.Name + ".service"
	args := []string{"--unit=" + name, "--collect", "--property=Type=exec", "--property=RuntimeMaxSec=45s", sleep, "45"}
	if s.Scope != System {
		args = append([]string{"--user"}, args...)
	}
	stoppedCleanly := false
	t.Cleanup(func() {
		if stoppedCleanly {
			return
		}
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		if _, err := s.command(cleanupCtx, "systemctl", "--user", "stop", name); err != nil {
			t.Errorf("clean up isolated transient service: %v", err)
		}
	})
	if _, err := s.command(ctx, "systemd-run", args...); err != nil {
		t.Fatal(err)
	}
	inspectRunning := func() Status {
		t.Helper()
		for {
			status, err := s.Inspect(ctx)
			testutil.NoError(t, err)
			if status.Active && status.PID > 0 && !status.StartedAt.IsZero() && status.StartTimestampMonotonic > 0 {
				return status
			}
			select {
			case <-time.After(50 * time.Millisecond):
			case <-ctx.Done():
				t.Fatal("real systemd process did not expose its start time")
				return Status{}
			}
		}
	}
	initial := inspectRunning()
	startUptime := time.Since(initial.StartedAt)
	select {
	case <-time.After(1200 * time.Millisecond):
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// A completely new adapter has no TUI or service-manager memory to reuse.
	reopened, err := NewSystemd(s.Name)
	testutil.NoError(t, err)
	current, err := reopened.Inspect(ctx)
	if err != nil || current.PID != initial.PID || current.StartTimestampMonotonic != initial.StartTimestampMonotonic ||
		current.StartedAt.IsZero() || time.Since(current.StartedAt)-startUptime < time.Second {
		t.Fatalf("reopening reset real uptime: initial=%+v current=%+v err=%v", initial, current, err)
	}
	beforeRestart := time.Now()
	testutil.NoError(t, s.Action(ctx, "restart"))
	restarted := inspectRunning()
	if restarted.PID == initial.PID || restarted.StartTimestampMonotonic <= initial.StartTimestampMonotonic ||
		restarted.StartedAt.Before(beforeRestart.Add(-100*time.Millisecond)) {
		t.Fatalf("real restart retained previous process timing: initial=%+v restarted=%+v", initial, restarted)
	}
	testutil.NoError(t, s.Action(ctx, "stop"))
	stoppedCleanly = true
	stopped, err := s.Inspect(ctx)
	if err != nil || stopped.Active || stopped.PID != 0 || !stopped.StartedAt.IsZero() || stopped.StartTimestampMonotonic != 0 {
		t.Fatalf("real stop retained uptime: %+v err=%v", stopped, err)
	}
	t.Logf("actual process timing passed: initial PID=%d uptime=%s, reopened uptime=%s, restarted PID=%d uptime=%s, stopped state=%s",
		initial.PID, startUptime, time.Since(current.StartedAt), restarted.PID, time.Since(restarted.StartedAt), stopped.State)
}

func TestNewIgnoresRelativeXDGConfigWithoutRegisteringService(t *testing.T) {
	if CurrentScope() != User {
		t.Skip("user-scoped systemd paths")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	custom := filepath.Join(home, "config-custom")
	for value, want := range map[string]string{"": filepath.Join(home, ".config"), "../relative": filepath.Join(home, ".config"), custom: custom} {
		t.Setenv("XDG_CONFIG_HOME", value)
		got, err := NewSystemd("lazyclash-synthetic-path-test")
		if err != nil || got.UnitDir != filepath.Join(want, "systemd", "user") {
			t.Fatalf("XDG_CONFIG_HOME=%q: systemd=%+v, %v", value, got, err)
		}
	}
}
