//go:build linux

package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"
)

type builtinWatch struct {
	service *Builtin
	state   builtinState
	raw     []byte
	retries []time.Time
}

func (w *builtinWatch) save() error { return w.service.writeState(w.state, &w.raw) }

func (b *Builtin) Supervise(ctx context.Context) error {
	if err := awaitLaunchFD(); err != nil {
		return err
	}
	reg, _, err := b.registration()
	if err != nil {
		return err
	}
	s, raw, err := b.state(reg)
	if err != nil {
		return err
	}
	self, err := procIdentity(os.Getpid())
	if err != nil {
		return err
	}
	if raw == nil || s.Supervisor != self || s.Token != os.Getenv("LAZYCLASH_WATCH_ID") {
		return errors.New("supervisor did not receive an owned startup request")
	}
	if same, err := s.sameNamespace(); err != nil || !same {
		return errors.Join(err, errors.New("supervisor namespace changed"))
	}

	// Linux PR_SET_PDEATHSIG is tied to the creating OS thread, not just its
	// process. Keep that thread alive through every child launch, reap and hook.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// comm is per thread. Also name the thread-group leader for ps/top and
	// process inspectors which read /proc/PID/comm.
	if err := os.WriteFile(fmt.Sprintf("/proc/self/task/%d/comm", os.Getpid()), []byte("lazyclash-watch"), 0); err != nil {
		return err
	}
	w := builtinWatch{service: b, state: s, raw: raw}
	return w.run(ctx)
}

// Each watch starts with a manual launch. Only retries after a failed
// attempt count towards the limit, even if all launches happen in a minute.
func (w *builtinWatch) allowLaunch(retry bool, now time.Time) bool {
	if !retry {
		return true
	}
	for len(w.retries) > 0 && now.Sub(w.retries[0]) >= time.Minute {
		w.retries = w.retries[1:]
	}
	if len(w.retries) >= 5 {
		return false
	}
	w.retries = append(w.retries, now)
	w.state.Restarts++
	return true
}

func (w *builtinWatch) run(ctx context.Context) error {
	var lastError error
	for {
		if ctx.Err() != nil {
			break
		}
		if _, err := os.Lstat(filepath.Join(w.service.Home, "stop-intent.json")); err == nil {
			lastError = nil
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			lastError = err
			break
		}
		if !w.allowLaunch(lastError != nil, time.Now()) {
			w.state.Result = "start-limit-hit"
			break
		}
		w.state.Invocation = newToken()
		w.state.State = "activating"
		if err := w.save(); err != nil {
			return err
		}

		lastError = w.attempt(ctx)
		// Stop and reap the core before the hook runs. Keep the token published
		// until cleanup succeeds, including if the supervisor is killed here.
		w.state.Core = processIdentity{}
		w.state.StartMicros = 0
		if err := w.save(); err != nil {
			return err
		}
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err := w.service.runHook(cleanup, "cleanup", w.state.Invocation)
		cancel()
		if err != nil {
			w.state.State, w.state.Result = "failed", "cleanup-failed"
			return errors.Join(err, w.save())
		}
		w.state.Invocation = ""
		if ctx.Err() != nil || lastError == nil {
			break
		}
		w.state.State, w.state.Result = "activating", "auto-restart"
		if err := w.save(); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
	w.state.Supervisor = processIdentity{}
	if ctx.Err() != nil || lastError == nil {
		w.state.State, w.state.Result = "inactive", "success"
	} else {
		w.state.State = "failed"
		if w.state.Result != "start-limit-hit" {
			w.state.Result = "exit-code"
		}
	}
	return errors.Join(lastError, w.save())
}

func (w *builtinWatch) attempt(ctx context.Context) error {
	if err := w.service.runHook(ctx, "prepare", w.state.Invocation); err != nil {
		return err
	}
	cmd := w.service.actionCmd("exec-core")
	if err := ConfigureCoreLauncher(cmd, w.service.ServiceScope()); err != nil {
		return err
	}
	cmd.Env = append(cmd.Env, "LAZYCLASH_SUPERVISOR_PID="+strconv.Itoa(os.Getpid()), "LAZYCLASH_RUN_ID="+w.state.Invocation)
	err := launchGated(cmd, func(id processIdentity) error {
		w.state.Core = id
		_, mono, err := processClock()
		if err != nil {
			return err
		}
		w.state.StartMicros = uint64(mono / time.Microsecond)
		return w.save()
	})
	if err != nil {
		return err
	}

	ready, cancel := context.WithCancel(ctx)
	defer cancel()
	exited := make(chan error, 1)
	go func() { err := cmd.Wait(); exited <- err; cancel() }()
	// Readiness may use Inspect to authenticate the control socket peer. The
	// fsynced core PID is visible before the helper is allowed to exec Mihomo.
	err = w.service.runHook(ready, "ready", w.state.Invocation)
	if err != nil || ctx.Err() != nil {
		waitErr := stopChild(cmd, exited)
		w.recordExit(cmd)
		return errors.Join(err, waitErr)
	}
	w.state.State, w.state.Result = "active", "success"
	if err = w.save(); err != nil {
		return errors.Join(err, stopChild(cmd, exited))
	}
	select {
	case err = <-exited:
	case <-ctx.Done():
		err = stopChild(cmd, exited)
	}
	w.recordExit(cmd)
	return err
}

// cmd owns this direct child. Wait is called exactly once by the reaper above.
func stopChild(cmd *exec.Cmd, exited <-chan error) error {
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case err := <-exited:
		return err
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		return <-exited
	}
}
func (w *builtinWatch) recordExit(cmd *exec.Cmd) {
	if cmd.ProcessState == nil {
		return
	}
	w.state.ExitCode = cmd.ProcessState.ExitCode()
	if st, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && st.Signaled() {
		w.state.ExitCode = 128 + int(st.Signal())
	}
}
