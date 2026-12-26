package tun

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/store"
)

// Run dispatches only the fixed, noninteractive worker interface and the
// sudo-approved grant operations. It never initializes the app or loads YAML.
func Run(ctx context.Context, args []string) error {
	if os.Geteuid() != 0 {
		return errors.New("TUN administration requires root")
	}
	switch {
	case len(args) == 4 && (args[0] == "grant" || args[0] == "revoke"):
		return manageGrant(ctx, args[0], args[1], args[2], args[3])
	case len(args) == 1 && args[0] == "wake":
		uid, err := sudoUID()
		if err != nil {
			return err
		}
		if usingSystemd() {
			return errors.New("use the system TUN socket")
		}
		if _, err := readGrant(uid); err != nil {
			return err
		}
		return startBuiltinWorker(ctx, uid)
	case len(args) == 2:
		uid, err := parseUID(args[1])
		if err != nil {
			return err
		}
		switch args[0] {
		case "serve":
			if usingSystemd() && (os.Getenv("LISTEN_PID") != strconv.Itoa(os.Getpid()) || os.Getenv("LISTEN_FDS") != "1") {
				return errors.New("missing TUN socket activation")
			}
			if err := checkWorkerPrivileges(); err != nil {
				return err
			}
			return serveFD(ctx, uid)
		case "cleanup":
			if err := checkWorkerPrivileges(); err != nil {
				return err
			}
			return cleanupUID(ctx, uid)
		case "watch":
			if !usingSystemd() {
				return watchBuiltin(ctx, uid)
			}
		}
	}
	return errors.New("invalid TUN worker invocation")
}

// Verify the actual execution environment before reading any client data.
// Global unit drop-ins can override NoNewPrivileges even when the template
// on disk is unchanged. prctl is per-thread, including for future ip/nft
// subprocesses, so setting it only on the current goroutine is insufficient.
func checkWorkerPrivileges() error {
	h := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var caps [2]unix.CapUserData
	if err := unix.Capget(&h, &caps[0]); err != nil {
		return err
	}
	const admin = 1 << unix.CAP_NET_ADMIN
	if caps != [2]unix.CapUserData{{Effective: admin, Permitted: admin}} {
		return errors.New("TUN worker requires only CAP_NET_ADMIN")
	}
	nnp, err := unix.PrctlRetInt(unix.PR_GET_NO_NEW_PRIVS, 0, 0, 0, 0)
	if err != nil {
		return err
	}
	if nnp == 0 {
		if _, _, errno := syscall.AllThreadsSyscall6(unix.SYS_PRCTL, unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0, 0); errno != 0 {
			return fmt.Errorf("restrict TUN worker privileges: %w", errno)
		}
	}
	return nil
}

func serveFD(ctx context.Context, uid int) error {
	file := os.NewFile(3, "TUN control")
	if file == nil {
		return errors.New("missing TUN socket")
	}
	ln, err := net.FileListener(file)
	file.Close()
	if err != nil {
		return err
	}
	sock, ok := ln.(*net.UnixListener)
	if !ok || ln.Addr().String() != socketPath(uid) {
		ln.Close()
		return errors.New("unexpected TUN socket")
	}
	return serve(ctx, sock, uid)
}

// Non-systemd hosts keep a small parent while TUN is in use. It owns the
// activation lock and repeats cleanup if its network worker is killed.
func startBuiltinWorker(ctx context.Context, uid int) error {
	if err := PrepareRuntime(); err != nil {
		return err
	}
	if err := trustedDir(socketDir, true); err != nil {
		return err
	}
	if err := trustedFile(helperPath, true); err != nil {
		return err
	}
	unlock, err := store.LockFile(ctx, "/run/lazyclash", "wake-"+strconv.Itoa(uid))
	if err != nil {
		return err
	}
	defer unlock()
	if conn, err := net.DialTimeout("unix", socketPath(uid), time.Second); err == nil {
		conn.Close()
		return nil
	}
	cmd := exec.Command(helperPath, "__tun", "watch", strconv.Itoa(uid))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Env, cmd.Dir = adminEnv, "/"
	if err := cmd.Start(); err != nil {
		return err
	}
	defer cmd.Process.Release()
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	for {
		if conn, err := net.DialTimeout("unix", socketPath(uid), time.Second); err == nil {
			conn.Close()
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("start TUN worker: %w", ctx.Err())
		case <-time.After(30 * time.Millisecond):
		}
	}
}

func watchBuiltin(ctx context.Context, uid int) error {
	unlock, err := store.LockFile(ctx, "/run/lazyclash", "watch-"+strconv.Itoa(uid))
	if err != nil {
		return err
	}
	defer unlock()
	path := socketPath(uid)
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSocket == 0 || fi.Sys().(*syscall.Stat_t).Uid != uint32(uid) {
			return errors.New("unsafe TUN socket")
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return err
	}
	defer ln.Close()
	if err := os.Chmod(path, 0600); err != nil {
		return err
	}
	if err := os.Chown(path, uid, -1); err != nil {
		return err
	}
	fd, err := ln.File()
	if err != nil {
		return err
	}
	defer fd.Close()
	cmd := exec.CommandContext(ctx, helperPath, "__tun", "serve", strconv.Itoa(uid))
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	cmd.Env, cmd.Dir = adminEnv, "/"
	cmd.ExtraFiles = []*os.File{fd}
	// prctl applies to the calling OS thread. Fork the child from that
	// thread and keep it alive until the child exits (PR_SET_PDEATHSIG).
	runtime.LockOSThread()
	for cap := uintptr(0); ; cap++ {
		present, err := unix.PrctlRetInt(unix.PR_CAPBSET_READ, cap, 0, 0, 0)
		if errors.Is(err, unix.EINVAL) {
			break
		}
		if err != nil {
			return err
		}
		if present != 0 && cap != unix.CAP_NET_ADMIN {
			if err := unix.Prctl(unix.PR_CAPBSET_DROP, cap, 0, 0, 0); err != nil {
				return err
			}
		}
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	err = cmd.Run()
	cleanup, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	return errors.Join(err, cleanupUID(cleanup, uid))
}
