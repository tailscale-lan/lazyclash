//go:build linux

package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func installBuiltinFixture(t *testing.T) *Builtin {
	t.Helper()
	b := NewBuiltin(t.TempDir(), "lazyclash-builtin-test")
	base := filepath.Join(b.Home, "installation")
	testutil.NoError(t, os.Mkdir(base, 0700))
	id, _ := json.Marshal(InstanceRecord{ID: strings.Repeat("a", 24), Backend: BuiltinBackend})
	testutil.NoError(t, os.WriteFile(filepath.Join(base, InstanceFile), id, 0600))
	testutil.NoError(t, b.Install(t.Context(), b.bin(), b.config(), b.data()))
	return b
}

func TestBuiltinLimitsOnlyAutomaticRetries(t *testing.T) {
	var w builtinWatch
	start := time.Now()
	if !w.allowLaunch(false, start) || w.state.Restarts != 0 {
		t.Fatal("initial launch counted as a retry")
	}
	for i := 1; i <= 5; i++ {
		if !w.allowLaunch(true, start.Add(time.Duration(i)*2*time.Second)) {
			t.Fatalf("retry %d rejected", i)
		}
	}
	if w.allowLaunch(true, start.Add(time.Minute)) || w.state.Restarts != 5 {
		t.Fatal("limit must run from the first retry, not the initial launch")
	}
	if !w.allowLaunch(true, start.Add(time.Minute+2*time.Second)) || w.state.Restarts != 6 {
		t.Fatal("first retry should have expired")
	}
}

func TestBuiltinRegistrationHasNoTUNPolicy(t *testing.T) {
	b := installBuiltinFixture(t)
	_, raw, err := b.registration()
	if err != nil || strings.Contains(string(raw), `"tun":`) {
		t.Fatalf("unexpected builtin permissions: %s %v", raw, err)
	}
	testutil.NoError(t, os.WriteFile(b.registrationPath(), append(raw[:len(raw)-1], []byte(`,"tun":true}`)...), 0600))
	if err := b.Verify(t.Context(), b.bin(), b.config(), b.data()); err == nil {
		t.Fatal("accepted changed registration")
	}
}

func TestBuiltinRefusesForeignRegistrationAndPreservesRuntimeTree(t *testing.T) {
	b := installBuiltinFixture(t)
	testutil.NoError(t, b.Verify(t.Context(), b.bin(), b.config(), b.data()))
	if err := b.Verify(t.Context(), b.bin(), b.config(), b.Home); err == nil {
		t.Fatal("accepted unrelated runtime")
	}
	if err := b.Available(t.Context()); err == nil {
		t.Fatal("existing registration reported available")
	}
	reg, old, err := b.registration()
	testutil.NoError(t, err)
	reg.Instance = strings.Repeat("b", 24)
	foreign, _ := json.Marshal(reg)
	testutil.NoError(t, store.Replace(b.registrationPath(), foreign, old, 0600))
	if err := b.RemoveOwned(t.Context(), b.bin(), b.config(), b.data()); err == nil {
		t.Fatal("removed foreign registration")
	}
	if got, err := b.read(b.registrationPath()); err != nil || string(got) != string(foreign) {
		t.Fatalf("foreign definition changed: %v", err)
	}
}

func TestBuiltinRejectsPIDReuseAndUnownedSupervisor(t *testing.T) {
	cmd := exec.Command("sleep", "30")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	testutil.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	id, err := procIdentity(cmd.Process.Pid)
	testutil.NoError(t, err)
	recycled := id
	recycled.Start++
	fd, err := openIdentity(recycled)
	if fd >= 0 {
		unix.Close(fd)
		t.Fatal("accepted reused PID")
	}
	testutil.NoError(t, err)
	if fd, err = supervisorFD(builtinState{Supervisor: id, Token: newToken()}); fd >= 0 || err == nil {
		if fd >= 0 {
			unix.Close(fd)
		}
		t.Fatal("accepted unrelated process as owned supervisor")
	}
	expired, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := stopOrphan(expired, builtinState{Core: id, Invocation: newToken()}); err == nil {
		t.Fatal("accepted foreign process as orphan")
	}
	if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("foreign process died: %v", err)
	}
}

func TestBuiltinNeverLaunchesWithoutCommittedIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ran")
	cmd := exec.Command("/bin/sh", "-c", `dd bs=1 count=1 <&3 2>/dev/null | cmp -s - "$1" && touch "$2"`, "sh", path+".gate", path)
	testutil.NoError(t, os.WriteFile(path+".gate", []byte{1}, 0600))
	denied := errors.New("runtime record could not be saved")
	if err := launchGated(cmd, func(processIdentity) error { return denied }); !errors.Is(err, denied) {
		t.Fatalf("launch failure = %v", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("child ran before commitment")
	}
}

func TestBuiltinCleanRecoveryAfterSupervisorDisappears(t *testing.T) {
	b := installBuiltinFixture(t)
	reg, _, err := b.registration()
	testutil.NoError(t, err)
	boot, pidns, netns, err := namespaceIdentity()
	testutil.NoError(t, err)
	dead := builtinState{Instance: reg.Instance, Boot: boot, PIDNamespace: pidns, NetNamespace: netns, Token: newToken(), Supervisor: processIdentity{PID: 2147483647, Start: 1, Session: 2147483647}, State: "activating"}
	var old []byte
	testutil.NoError(t, b.writeState(dead, &old))
	testutil.NoError(t, b.Recover(context.Background()))
	st, err := b.Inspect(t.Context())
	if err != nil || st.State != "failed" || st.Result != "supervisor-exited" || st.PID != 0 || st.SupervisorPID != 0 {
		t.Fatalf("unexpected recovered state %+v: %v", st, err)
	}
	testutil.NoError(t, b.RemoveOwned(t.Context(), b.bin(), b.config(), b.data()))
	if err := b.RemoveOwned(t.Context(), b.bin(), b.config(), b.data()); err != nil {
		t.Fatalf("retried removal: %v", err)
	}
}

func TestBuiltinPreservesRunInOtherNetworkNamespace(t *testing.T) {
	b := installBuiltinFixture(t)
	reg, _, err := b.registration()
	testutil.NoError(t, err)
	boot, pidns, _, err := namespaceIdentity()
	testutil.NoError(t, err)
	state := builtinState{Instance: reg.Instance, Token: newToken(), Boot: boot, PIDNamespace: pidns, NetNamespace: "net:[0]", State: "activating"}
	var original []byte
	testutil.NoError(t, b.writeState(state, &original))
	if err := b.Recover(t.Context()); err == nil {
		t.Fatal("discarded another namespace's journal")
	}
	raw, err := b.read(b.statePath())
	if err != nil || string(raw) != string(original) {
		t.Fatalf("changed foreign state: %v", err)
	}
}

func TestBuiltinRemovalRechecksRegistrationAfterLock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := installBuiltinFixture(t)
		registration, err := b.Registration()
		testutil.NoError(t, err)
		_, original, err := b.registration()
		testutil.NoError(t, err)
		unlock, err := store.Lock(t.Context(), b.dir())
		testutil.NoError(t, err)
		result := make(chan error, 1)
		go func() {
			result <- b.RemoveRegistered(t.Context(), b.bin(), b.config(), b.data(), registration)
		}()
		synctest.Wait()
		select {
		case err := <-result:
			unlock()
			t.Fatalf("removal bypassed the control lock: %v", err)
		default:
		}
		// Publish an identical registration while removal waits for the lock.
		err = store.Replace(b.registrationPath(), original, original, 0600)
		unlock()
		testutil.NoError(t, err)
		if err := <-result; err == nil {
			t.Fatal("removed the replacement registration")
		}
		testutil.NoError(t, b.Verify(t.Context(), b.bin(), b.config(), b.data()))
	})
}
