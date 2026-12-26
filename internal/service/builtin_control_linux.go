//go:build linux

package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/store"
)

type builtinState struct {
	Instance     string          `json:"instance"`
	Boot         string          `json:"boot"`
	PIDNamespace string          `json:"pid_namespace"`
	NetNamespace string          `json:"net_namespace"`
	Token        string          `json:"supervisor_token"`
	Supervisor   processIdentity `json:"supervisor"`
	Core         processIdentity `json:"core"`
	Invocation   string          `json:"invocation,omitempty"`
	State        string          `json:"state"`
	Result       string          `json:"result,omitempty"`
	ExitCode     int             `json:"exit_code,omitempty"`
	Restarts     uint64          `json:"restarts,omitempty"`
	StartMicros  uint64          `json:"start_monotonic_us,omitempty"`
}

var runToken = regexp.MustCompile("^[0-9a-f]{32}$")

func newToken() string {
	var id [16]byte
	_, _ = rand.Read(id[:])
	return hex.EncodeToString(id[:])
}

func (s builtinState) sameNamespace() (bool, error) {
	boot, pidns, netns, err := namespaceIdentity()
	if err != nil {
		return false, err
	}
	if s.Boot != boot {
		return false, nil
	}
	if s.PIDNamespace != pidns || s.NetNamespace != netns {
		return false, errors.New("builtin service state belongs to another PID or network namespace")
	}
	return true, nil
}

func (b *Builtin) state(reg builtinRegistration) (builtinState, []byte, error) {
	raw, err := b.read(b.statePath())
	if errors.Is(err, os.ErrNotExist) {
		return builtinState{}, nil, nil
	}
	if err != nil {
		return builtinState{}, nil, err
	}
	var s builtinState
	if json.Unmarshal(raw, &s) != nil || s.Instance != reg.Instance || !runToken.MatchString(s.Token) || s.Boot == "" || s.PIDNamespace == "" || s.NetNamespace == "" || (s.Invocation != "" && !runToken.MatchString(s.Invocation)) {
		return builtinState{}, nil, errors.New("unverified or foreign builtin supervisor record")
	}
	if s.Supervisor.PID != 0 && (s.Supervisor.PID != s.Supervisor.Session || s.Supervisor.Start == 0) || s.Core.PID != 0 && (s.Supervisor.PID == 0 || s.Core.PID == s.Supervisor.PID || s.Core.Start == 0 || s.Core.Session != s.Supervisor.Session || s.Invocation == "") {
		return builtinState{}, nil, errors.New("invalid builtin service process ownership")
	}
	return s, raw, nil
}

func (b *Builtin) writeState(s builtinState, old *[]byte) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err = store.Replace(b.statePath(), raw, *old, 0600); err == nil {
		*old = raw
	}
	return err
}

func (b *Builtin) Inspect(ctx context.Context) (Status, error) {
	st := Status{Scope: b.ServiceScope(), State: "not-found", EnableState: "unsupported"}
	if err := ctx.Err(); err != nil {
		return st, err
	}
	if _, err := b.read(b.registrationPath()); errors.Is(err, os.ErrNotExist) {
		return st, nil
	} else if err != nil {
		return st, err
	}
	reg, _, err := b.registration()
	if err != nil {
		return st, err
	}
	st.State, st.SubState = "inactive", "dead"
	s, raw, err := b.state(reg)
	if err != nil || raw == nil {
		return st, err
	}
	same, err := s.sameNamespace()
	if err != nil || !same {
		return st, err
	}
	st.State, st.Result, st.ExitCode, st.Restarts = s.State, s.Result, s.ExitCode, s.Restarts
	watch, err := supervisorAlive(s)
	if err != nil {
		return st, err
	}
	core, err := identityAlive(s.Core)
	if err != nil {
		return st, err
	}
	if watch {
		st.SupervisorPID = s.Supervisor.PID
	}
	if core {
		st.PID = s.Core.PID
	}
	if !watch && (s.Supervisor.PID != 0 || s.Invocation != "") {
		st.State, st.SubState, st.Result = "failed", "failed", "supervisor-exited"
		return st, nil
	}
	if st.State == "active" && !core {
		st.State = "activating"
	}
	st.Active = st.State == "active" && watch && core
	if st.Active {
		st.SubState = "running"
		now, mono, err := processClock()
		if err == nil {
			st.StartTimestampMonotonic = s.StartMicros
			st.StartedAt = processStartedAt(s.StartMicros, now, mono)
		}
	} else if st.State == "activating" {
		st.SubState = "start"
	} else if st.State == "failed" {
		st.SubState = "failed"
	}
	return st, nil
}

func (b *Builtin) actionCmd(action string) *exec.Cmd {
	path := "/proc/self/exe"
	if b.ServiceScope() == System {
		path = filepath.Join(b.Home, "installation", "lazyclash")
	}
	cmd := exec.Command(path, "__service", action, "--home", b.Home, "--service-name", b.Name)
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C"}
	if b.ServiceScope() == User {
		home := os.Getenv("HOME")
		if home == "" {
			if u, err := user.Current(); err == nil {
				home = u.HomeDir
			}
		}
		cmd.Env = append(cmd.Env, "HOME="+home)
	}
	return cmd
}

func (b *Builtin) runHook(ctx context.Context, action, token string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	cmd := b.actionCmd(action)
	cmd.Env = append(cmd.Env, "INVOCATION_ID="+token)
	// Parent-death signaling prevents a discarded ready/prepare hook from
	// changing the coordination record after its supervisor dies.
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	ctxCmd := exec.CommandContext(ctx, cmd.Path, cmd.Args[1:]...)
	ctxCmd.Env = cmd.Env
	ctxCmd.SysProcAttr = cmd.SysProcAttr
	if err := ctxCmd.Run(); err != nil {
		return fmt.Errorf("builtin service %s hook failed: %w", action, err)
	}
	return nil
}

// Called with the management lock, never the app lock held by CLI callers.
// Once the original supervisor is gone, wait for proven-owned orphan death
// before touching its TUN claim. Unknown/foreign resources keep the journal.
func (b *Builtin) recoverLocked(ctx context.Context, reg builtinRegistration) error {
	s, raw, err := b.state(reg)
	if err != nil || raw == nil {
		return err
	}
	same, err := s.sameNamespace()
	if err != nil {
		return err
	}
	if !same {
		return store.Remove(b.statePath(), raw)
	}
	alive, err := supervisorAlive(s)
	if err != nil || alive || (s.Supervisor.PID == 0 && s.Invocation == "") {
		return err
	}
	if s.Core.PID != 0 {
		if err := stopOrphan(ctx, s); err != nil {
			return fmt.Errorf("stop orphaned builtin core: %w", err)
		}
	}
	if s.Invocation != "" {
		cleanup, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if err := b.runHook(cleanup, "cleanup", s.Invocation); err != nil {
			return err
		}
	}
	s.Core, s.Supervisor = processIdentity{}, processIdentity{}
	s.Invocation, s.State, s.Result = "", "failed", "supervisor-exited"
	return b.writeState(s, &raw)
}

// A helper receives permission to run only after its exact PID identity and
// invocation are durable. Parent death before publication delivers pipe EOF.
func awaitLaunchFD() error {
	f := os.NewFile(3, "lazyclash startup gate")
	if f == nil {
		return errors.New("missing builtin startup gate")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		return errors.New("invalid builtin startup gate")
	}
	var goByte [1]byte
	if _, err := io.ReadFull(f, goByte[:]); err != nil || goByte[0] != 1 {
		return errors.New("builtin startup was not committed")
	}
	return nil
}

func AwaitCoreLaunch() error { return awaitLaunchFD() }

// Spawn behind the gate. cmd.Wait/Process.Release is the caller's
// responsibility after the byte has successfully crossed the boundary.
func launchGated(cmd *exec.Cmd, publish func(processIdentity) error) error {
	reader, writer, err := os.Pipe()
	if err != nil {
		return err
	}
	defer reader.Close()
	defer writer.Close()
	cmd.ExtraFiles = []*os.File{reader}
	if err := cmd.Start(); err != nil {
		return err
	}
	id, err := procIdentity(cmd.Process.Pid)
	if err == nil {
		err = publish(id)
	}
	if err == nil {
		_, err = writer.Write([]byte{1})
	}
	if err != nil {
		_ = writer.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	return err
}

func (b *Builtin) startLocked(ctx context.Context, reg builtinRegistration) error {
	previous, old, err := b.state(reg)
	if err != nil {
		return err
	}
	if alive, err := supervisorAlive(previous); err != nil || alive {
		return err
	}
	boot, pidns, netns, err := namespaceIdentity()
	if err != nil {
		return err
	}
	s := builtinState{Instance: reg.Instance, Token: newToken(), Boot: boot, PIDNamespace: pidns, NetNamespace: netns, State: "activating"}
	cmd := b.actionCmd("supervise")
	cmd.Args[0] = "lazyclash-watch"
	cmd.Env = append(cmd.Env, "LAZYCLASH_WATCH_ID="+s.Token)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := launchGated(cmd, func(id processIdentity) error { s.Supervisor = id; return b.writeState(s, &old) }); err != nil {
		return err
	}
	// Reap while a long-lived TUI remains open. If the caller exits,
	// Linux reparents the detached supervisor to the configured subreaper.
	go func() { _ = cmd.Wait() }()
	return nil
}

func (b *Builtin) stopLocked(ctx context.Context, reg builtinRegistration) error {
	s, raw, err := b.state(reg)
	if err != nil || raw == nil {
		return err
	}
	fd, err := supervisorFD(s)
	if err != nil {
		return err
	}
	if fd >= 0 {
		defer unix.Close(fd)
		if err := unix.PidfdSendSignal(fd, unix.SIGTERM, nil, 0); err != nil && !errors.Is(err, unix.ESRCH) {
			return err
		}
		wait, cancel := context.WithTimeout(ctx, 40*time.Second)
		defer cancel()
		if err := waitProcessFD(wait, fd); err != nil {
			return fmt.Errorf("wait for builtin supervisor to stop: %w", err)
		}
	}
	return b.recoverLocked(ctx, reg)
}

func (b *Builtin) Action(ctx context.Context, action string) error {
	if action != "start" && action != "stop" && action != "restart" && action != "try-restart" {
		return errors.New("unknown builtin service action")
	}
	if err := b.privateDir(false); err != nil {
		return err
	}
	unlock, err := store.Lock(ctx, b.dir())
	if err != nil {
		return err
	}
	defer unlock()
	reg, _, err := b.registration()
	if err != nil {
		return err
	}
	if err := b.recoverLocked(ctx, reg); err != nil {
		return err
	}
	if action == "try-restart" {
		st, err := b.Inspect(ctx)
		if err != nil || !st.Active {
			return err
		}
	}
	if action != "start" {
		if err := b.stopLocked(ctx, reg); err != nil {
			return err
		}
	}
	if action == "stop" {
		return nil
	}
	return b.startLocked(ctx, reg)
}
