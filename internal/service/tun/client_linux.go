package tun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"time"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/process"
	"github.com/nelvko/lazyclash/internal/service/internal/syscmd"
)

func peerUID(conn *net.UnixConn) (int, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0, err
	}
	var cred *unix.Ucred
	var sockErr error
	if err := raw.Control(func(fd uintptr) { cred, sockErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED) }); err != nil {
		return 0, err
	}
	if sockErr != nil {
		return 0, sockErr
	}
	return int(cred.Uid), nil
}

func wake(ctx context.Context) error {
	if err := trustedFile(helperPath, true); err != nil {
		return err
	}
	if os.Geteuid() == 0 {
		return startBuiltinWorker(ctx, 0)
	}
	sudo, err := syscmd.LookPath("sudo")
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, sudo, "-n", "--", helperPath, "__tun", "wake")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("start user TUN worker with its saved authorization: %w", err)
	}
	return nil
}

func dial(ctx context.Context) (*net.UnixConn, error) {
	path := socketPath(os.Geteuid())
	d := net.Dialer{}
	conn, err := d.DialContext(ctx, "unix", path)
	if err != nil && !usingSystemd() && (errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ECONNREFUSED)) {
		if err := wake(ctx); err != nil {
			return nil, err
		}
		conn, err = d.DialContext(ctx, "unix", path)
	}
	if err != nil {
		return nil, fmt.Errorf("connect to TUN worker: %w", err)
	}
	sock := conn.(*net.UnixConn)
	uid, err := peerUID(sock)
	if err != nil || uid != 0 {
		sock.Close()
		return nil, errors.New("untrusted TUN worker socket")
	}
	return sock, nil
}

func (c Client) call(ctx context.Context, verb string, pid int) (response, error) {
	var result response
	if !c.valid() {
		return result, errors.New("invalid TUN installation or operation identity")
	}
	if !c.Authorized() {
		return result, errors.New("user TUN authorization is missing or expired")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if os.Geteuid() == 0 && (verb == "check" || verb == "prepare") {
		if err := c.ensureRoot(ctx); err != nil {
			return result, err
		}
	}
	r := c.identity()
	r.Verb = verb
	if pid != 0 {
		stat, err := process.ReadStat(pid)
		if err != nil {
			return result, err
		}
		r.PID, r.StartTicks = pid, stat.StartTicks
	}
	sock, err := dial(ctx)
	if err != nil {
		return result, err
	}
	defer sock.Close()
	stop := context.AfterFunc(ctx, func() { sock.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err := sock.SetDeadline(deadline); err != nil {
		return result, err
	}
	if err := json.NewEncoder(sock).Encode(r); err != nil {
		return result, err
	}
	if err := json.NewDecoder(io.LimitReader(sock, 4096)).Decode(&result); err != nil {
		return result, fmt.Errorf("read TUN worker response: %w", err)
	}
	if result.Error != "" {
		return result, errors.New(result.Error)
	}
	return result, nil
}

func (c Client) Check(ctx context.Context) error {
	_, err := c.call(ctx, "check", 0)
	return err
}
func (c Client) Prepare(ctx context.Context) error {
	_, err := c.call(ctx, "prepare", 0)
	return err
}
func (c Client) Commit(ctx context.Context, pid int) error {
	out, err := c.call(ctx, "commit", pid)
	if err != nil {
		return err
	}
	if !out.Active {
		return errors.New("TUN worker did not publish the routes")
	}
	// Test the actual caller's route and the gVisor stack. This TCP DNS
	// handshake sends no name or DNS payload to an external resolver.
	d := net.Dialer{Timeout: 2 * time.Second}
	conn, err := d.DialContext(ctx, "tcp4", net.JoinHostPort(subnet4.Addr().Next().String(), "53"))
	if err != nil {
		return fmt.Errorf("TUN TCP handshake failed: %w", err)
	}
	defer conn.Close()
	if !conn.LocalAddr().(*net.TCPAddr).IP.Equal(net.IP(subnet4.Addr().AsSlice())) {
		return errors.New("TUN probe did not use the managed route")
	}
	return nil
}
func (c Client) Active(ctx context.Context, pid int) (bool, error) {
	out, err := c.call(ctx, "status", pid)
	return out.Active, err
}
func (c Client) Withdraw(ctx context.Context) error {
	_, err := c.call(ctx, "withdraw", 0)
	return err
}
func (c Client) Release(ctx context.Context) error {
	_, err := c.call(ctx, "release", 0)
	return err
}

// Avoid activating a worker for an ordinary stop. Prepared operations also
// have a bounded lifetime and a dead core is independently detected by pidfd.
func (c Client) Cleanup(ctx context.Context) error {
	r, err := mihomo.ManagedTUN(c.Service)
	if err != nil {
		return err
	}
	if _, err := net.InterfaceByName(r.Device); err != nil || !c.Authorized() {
		return nil
	}
	return c.Release(ctx)
}
