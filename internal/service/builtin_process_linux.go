//go:build linux

package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/process"
)

type processIdentity struct {
	PID     int    `json:"pid"`
	Start   uint64 `json:"start_ticks"`
	Session int    `json:"session"`
}

func builtinPlatformCheck() error {
	fd, err := unix.PidfdOpen(os.Getpid(), 0)
	if err != nil {
		return fmt.Errorf("builtin service needs Linux pidfd support: %w", err)
	}
	defer unix.Close(fd)
	if err := unix.PidfdSendSignal(fd, 0, nil, 0); err != nil {
		return fmt.Errorf("builtin service cannot verify process identity: %w", err)
	}
	if CurrentScope() == System {
		// An invalid descriptor cannot name a mount. A working syscall reaches
		// path lookup and reports EBADF; old kernels or seccomp can deny it.
		err := unix.MountSetattr(-1, "", unix.AT_EMPTY_PATH, &unix.MountAttr{Attr_set: unix.MOUNT_ATTR_RDONLY})
		if !errors.Is(err, unix.EBADF) {
			return fmt.Errorf("builtin system scope requires permission to use mount_setattr (Linux 5.12 or newer): %v", err)
		}
	}
	return nil
}

func procIdentity(pid int) (processIdentity, error) {
	stat, err := process.ReadStat(pid)
	if err != nil {
		return processIdentity{}, err
	}
	if stat.State == 'Z' || stat.State == 'X' {
		return processIdentity{}, unix.ESRCH
	}
	return processIdentity{PID: pid, Start: stat.StartTicks, Session: stat.SessionID}, nil
}

// Open a pidfd BEFORE checking procfs. If the numeric PID is reused during
// validation, the fd still refers to its original process; signaling cannot
// cross into a new lifetime. A different start tick/session is stale state.
func openIdentity(id processIdentity) (int, error) {
	if id.PID <= 0 {
		return -1, nil
	}
	fd, err := unix.PidfdOpen(id.PID, 0)
	if errors.Is(err, unix.ESRCH) {
		return -1, nil
	}
	if err != nil {
		return -1, err
	}
	current, err := procIdentity(id.PID)
	switch {
	case errors.Is(err, os.ErrNotExist), errors.Is(err, unix.ESRCH), err == nil && current != id:
		unix.Close(fd)
		return -1, nil
	case err != nil:
		unix.Close(fd)
		return -1, err
	default:
		return fd, nil
	}
}
func identityAlive(id processIdentity) (bool, error) {
	fd, err := openIdentity(id)
	if fd >= 0 {
		_ = unix.Close(fd)
		return true, nil
	}
	return false, err
}
func waitProcessFD(ctx context.Context, fd int) error {
	poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := unix.Poll(poll, 50)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
	}
}

// verify the process chosen by identity before a management process sends any
// signal. The supervisor token is distinct from the per-core TUN invocation.
func supervisorFD(s builtinState) (int, error) {
	fd, err := openIdentity(s.Supervisor)
	if fd < 0 {
		return fd, err
	}
	found, err := processToken(s.Supervisor.PID, "LAZYCLASH_WATCH_ID="+s.Token)
	if err != nil {
		unix.Close(fd)
		if errors.Is(err, os.ErrNotExist) {
			return -1, nil
		}
		return -1, err
	}
	if found {
		return fd, nil
	}
	unix.Close(fd)
	stillAlive, err := identityAlive(s.Supervisor)
	if !stillAlive || err != nil {
		return -1, err
	}
	return -1, errors.New("running process does not match the recorded supervisor")
}

func supervisorAlive(state builtinState) (bool, error) {
	fd, err := supervisorFD(state)
	if fd >= 0 {
		_ = unix.Close(fd)
		return true, nil
	}
	return false, err
}

func processToken(pid int, token string) (bool, error) {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
	if err != nil {
		return false, err
	}
	for _, v := range strings.Split(string(raw), "\x00") {
		if v == token {
			return true, nil
		}
	}
	return false, nil
}

func stopOrphan(ctx context.Context, s builtinState) error {
	fd, err := openIdentity(s.Core)
	if fd < 0 {
		return err
	}
	defer unix.Close(fd)
	// Credential transitions or procfs policy can prevent examination of an
	// orphan's environment. The launcher independently armed SIGKILL on parent
	// death. Wait for that path, and preserve the claim if it cannot be proved
	// dead; never send a signal based only on a stale PID.
	owned, inspectErr := processToken(s.Core.PID, "LAZYCLASH_RUN_ID="+s.Invocation)
	if !owned {
		short, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if err := waitProcessFD(short, fd); err == nil {
			return nil
		}
		return errors.Join(inspectErr, errors.New("orphan core is still alive and its invocation cannot be verified"))
	}
	if err := unix.PidfdSendSignal(fd, unix.SIGTERM, nil, 0); err != nil && !errors.Is(err, unix.ESRCH) {
		return err
	}
	grace, cancel := context.WithTimeout(ctx, 3*time.Second)
	err = waitProcessFD(grace, fd)
	cancel()
	if err != nil && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		if err = unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0); err != nil && !errors.Is(err, unix.ESRCH) {
			return err
		}
		return waitProcessFD(ctx, fd)
	}
	return err
}

func namespaceIdentity() (boot, pidns, netns string, err error) {
	boot, err = process.BootID()
	if err != nil {
		return
	}
	pidns, err = process.NamespaceID(0, process.PIDNamespace)
	if err != nil {
		return
	}
	netns, err = process.NamespaceID(0, process.NetworkNamespace)
	return
}
