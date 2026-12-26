//go:build linux

package service

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/mihomo"
)

func coreEnvironment(scope Scope) ([]string, error) {
	home := "/nonexistent"
	if scope == User {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return nil, err
		}
	}
	return []string{"PATH=/usr/bin:/bin", "HOME=" + home, "LANG=C"}, nil
}

// ConfigureCoreLauncher sets up the trusted lazyclash re-exec which will
// become Mihomo after the supervisor records its PID and opens the gate.
func ConfigureCoreLauncher(cmd *exec.Cmd, scope Scope) error {
	env, err := coreEnvironment(scope)
	if err != nil {
		return err
	}
	cmd.Env, cmd.Dir = env, "/"
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Pdeathsig = syscall.SIGKILL
	return nil
}

// ExecSupervisedCore is called in the disposable launch process. Linux mount,
// capability and parent-death settings are per thread, so this goroutine must
// stay on its OS thread through exec. On error that thread exits with it.
func ExecSupervisedCore(scope Scope, uid, gid int, bin, config, data string) error {
	parent, err := strconv.Atoi(os.Getenv("LAZYCLASH_SUPERVISOR_PID"))
	if err != nil || parent <= 1 || os.Getppid() != parent {
		return errors.New("core launcher lost its supervisor")
	}
	invocation := os.Getenv("LAZYCLASH_RUN_ID")
	if !runToken.MatchString(invocation) {
		return errors.New("invalid supervised core invocation")
	}
	if scope != CurrentScope() || !dedicatedID(uid) || (scope == System && !dedicatedID(gid)) {
		return errors.New("invalid core execution identity")
	}
	if scope == User && (uid != os.Geteuid() || gid != os.Getegid()) {
		return errors.New("user proxy requires the current identity")
	}
	if err := mihomo.SafeExecutable(bin); err != nil {
		return err
	}
	env, err := coreEnvironment(scope)
	if err != nil {
		return err
	}
	env = append(env, "LAZYCLASH_RUN_ID="+invocation)
	runtime.LockOSThread()
	if scope == System {
		if err := isolateCoreFilesystem(data); err != nil {
			return fmt.Errorf("protect the core filesystem in a private mount namespace: %w", err)
		}
		if err := dropCorePrivileges(uid, gid); err != nil {
			return fmt.Errorf("enter the dedicated core identity: %w", err)
		}
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("set no_new_privs: %w", err)
	}
	// Linux clears the parent-death signal on credential changes. Reinstall it
	// before checking for a death which occurred while it was cleared.
	if err := unix.Prctl(unix.PR_SET_PDEATHSIG, uintptr(unix.SIGKILL), 0, 0, 0); err != nil {
		return err
	}
	if os.Getppid() != parent {
		return errors.New("core launcher lost its supervisor")
	}
	unix.Umask(0077)
	if err := os.Chdir(data); err != nil {
		return err
	}
	return unix.Exec(bin, []string{bin, "-d", data, "-f", config}, env)
}

func dropCorePrivileges(uid, gid int) error {
	// Probe the kernel's capability range rather than assuming a fixed upper
	// bound from the headers used to build this executable.
	for cap := uintptr(0); ; cap++ {
		present, err := unix.PrctlRetInt(unix.PR_CAPBSET_READ, cap, 0, 0, 0)
		if errors.Is(err, unix.EINVAL) {
			break
		}
		if err != nil {
			return err
		}
		if present != 0 {
			if err := unix.Prctl(unix.PR_CAPBSET_DROP, cap, 0, 0, 0); err != nil {
				return err
			}
		}
	}
	if err := unix.Setgroups(nil); err != nil {
		return err
	}
	if err := unix.Setresgid(gid, gid, gid); err != nil {
		return err
	}
	if err := unix.Setresuid(uid, uid, uid); err != nil {
		return err
	}
	header := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var caps [2]unix.CapUserData
	if err := unix.Capset(&header, &caps[0]); err != nil {
		return err
	}
	return nil
}

func isolateCoreFilesystem(data string) error {
	if err := unix.Unshare(unix.CLONE_NEWNS); err != nil {
		return err
	}
	if err := unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		return err
	}
	// Give runtime its own mount so clearing read-only on it cannot reopen
	// any part of its parent (including manager state and executable files).
	if err := unix.Mount(data, data, "", unix.MS_BIND, ""); err != nil {
		return err
	}
	if err := unix.MountSetattr(unix.AT_FDCWD, "/", unix.AT_RECURSIVE, &unix.MountAttr{Attr_set: unix.MOUNT_ATTR_RDONLY}); err != nil {
		return fmt.Errorf("builtin system scope requires recursive read-only mount_setattr (Linux 5.12 or newer): %w", err)
	}
	if err := unix.MountSetattr(unix.AT_FDCWD, data, 0, &unix.MountAttr{Attr_clr: unix.MOUNT_ATTR_RDONLY}); err != nil {
		return fmt.Errorf("make the core runtime directory writable: %w", err)
	}
	for _, dir := range []string{"/home", "/root", "/run/user", "/tmp", "/var/tmp"} {
		fi, err := os.Stat(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !fi.IsDir() {
			return fmt.Errorf("cannot isolate directory %s", dir)
		}
		mode := "mode=000"
		if dir == "/tmp" || dir == "/var/tmp" {
			mode = "mode=1777"
		}
		if err := unix.Mount("tmpfs", dir, "tmpfs", unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, mode); err != nil {
			return fmt.Errorf("isolate %s: %w", dir, err)
		}
	}
	return nil
}
