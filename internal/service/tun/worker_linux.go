package tun

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/process"
	"github.com/nelvko/lazyclash/internal/service"
)

// Only one worker may run per authorized UID. The network namespace claim
// separately excludes competing workers, including other UIDs and root.
type worker struct {
	uid                int
	lease              *Lifecycle
	operation          string
	pidfd, pid         int
	firewallFD         int
	start              uint64
	expires, downSince time.Time
}

func (w *worker) identity(r request) (Lifecycle, error) {
	t := Lifecycle{Name: r.Service, InstanceID: r.Instance, ownerUID: w.uid, coreUID: w.uid, invocation: NewOperation()}
	if !validName(r.Service) || !validID.MatchString(r.Instance) || !validInvocation.MatchString(r.Operation) || !validKey.MatchString(r.Key) {
		return t, errors.New("invalid TUN request")
	}
	if w.uid == 0 {
		uid, _, err := service.ServiceIdentity(r.Service)
		if err != nil {
			return t, err
		}
		t.coreUID = uid
	} else {
		g, err := readGrant(w.uid)
		if err != nil || !g.matches(r) {
			return t, errors.New("TUN authorization is missing or expired")
		}
		t.grant = g.Key
		t.authorized = func() bool {
			current, err := readGrant(w.uid)
			return err == nil && current == g
		}
	}
	return t, nil
}

func pinCore(pid, uid int, start uint64) (int, error) {
	if pid <= 1 || start == 0 {
		return -1, errors.New("invalid TUN core process")
	}
	fd, err := unix.PidfdOpen(pid, 0)
	if err != nil {
		return -1, fmt.Errorf("TUN requires pidfd support: %w", err)
	}
	stat, err := process.ReadStat(pid)
	if err != nil || stat.StartTicks != start || stat.State == 'Z' {
		unix.Close(fd)
		return -1, errors.New("TUN core process changed")
	}
	file, err := os.Open("/proc/" + strconv.Itoa(pid) + "/status")
	if err == nil {
		defer file.Close()
		scan := bufio.NewScanner(file)
		for scan.Scan() {
			fields := strings.Fields(scan.Text())
			if len(fields) == 5 && fields[0] == "Uid:" {
				id := strconv.Itoa(uid)
				if fields[1] == id && fields[2] == id && fields[3] == id && fields[4] == id && alive(fd) {
					return fd, nil
				}
				break
			}
		}
	}
	unix.Close(fd)
	return -1, errors.New("cannot authenticate TUN core process identity")
}

func alive(fd int) bool {
	if fd < 0 {
		return false
	}
	p := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	for {
		n, err := unix.Poll(p, 0)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		return err == nil && n == 0
	}
}

func (w *worker) release(ctx context.Context) error {
	if w.lease == nil {
		return nil
	}
	if err := w.lease.Cleanup(ctx); err != nil {
		return err
	}
	if w.pidfd >= 0 {
		unix.Close(w.pidfd)
	}
	w.lease = nil
	w.pidfd, w.pid, w.start = -1, 0, 0
	w.downSince = time.Time{}
	return nil
}

func (w *worker) handle(ctx context.Context, r request) (bool, error) {
	t, err := w.identity(r)
	if err != nil {
		return false, err
	}
	if w.lease != nil {
		if w.lease.InstanceID != t.InstanceID || w.lease.Name != t.Name || w.lease.grant != t.grant || w.lease.coreUID != t.coreUID {
			if r.Verb == "release" || r.Verb == "withdraw" || r.Verb == "status" {
				return false, nil
			}
			return false, errors.New("TUN conflict: another installation owns the network session")
		}
		t = *w.lease
	}
	switch r.Verb {
	case "check":
		return false, t.CheckConflict(ctx)
	case "prepare":
		if w.lease != nil && w.pidfd < 0 && w.operation != r.Operation {
			if err := w.release(ctx); err != nil {
				return false, err
			}
			t.invocation = NewOperation()
		}
		if w.lease == nil {
			w.lease = &t
			w.expires = time.Now().Add(45 * time.Second)
			w.operation = r.Operation
			if err := t.Prepare(ctx); err != nil {
				return false, errors.Join(err, w.release(ctx))
			}
		}
		return false, nil
	case "commit", "status":
		if w.lease == nil {
			return false, errors.New("no prepared TUN session")
		}
		if w.pidfd < 0 {
			if r.Verb != "commit" || w.operation != r.Operation || time.Now().After(w.expires) {
				return false, errors.New("TUN preparation is not current")
			}
			fd, err := pinCore(r.PID, t.coreUID, r.StartTicks)
			if err != nil {
				return false, errors.Join(err, w.release(ctx))
			}
			w.pidfd, w.pid, w.start = fd, r.PID, r.StartTicks
		}
		if r.PID != w.pid || r.StartTicks != w.start || !alive(w.pidfd) {
			return false, errors.New("the TUN session belongs to a different process")
		}
		if r.Verb == "status" {
			err := t.Verify(ctx)
			return err == nil, err
		}
		if err := t.Commit(ctx); err != nil {
			return false, errors.Join(err, w.release(ctx))
		}
		return true, nil
	case "withdraw":
		if w.lease == nil {
			return false, nil
		}
		if err := w.lease.Withdraw(ctx); err != nil {
			return false, err
		}
		if w.pidfd >= 0 {
			unix.Close(w.pidfd)
		}
		w.pidfd, w.pid, w.start = -1, 0, 0
		// A rollback can reattach to this guarded queue without deleting
		// the listener that the previous generation is still using.
		w.operation = r.Operation
		w.expires = time.Now().Add(30 * time.Second)
		return false, nil
	case "release":
		return false, w.release(ctx)
	default:
		return false, errors.New("unknown TUN operation")
	}
}

func (w *worker) accept(ctx context.Context, conn *net.UnixConn) {
	defer conn.Close()
	uid, err := peerUID(conn)
	if err != nil || uid != w.uid {
		return
	}
	conn.SetReadDeadline(time.Now().Add(time.Second))
	decoder := json.NewDecoder(io.LimitReader(conn, 2048))
	decoder.DisallowUnknownFields()
	var r request
	if decoder.Decode(&r) != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	out := response{}
	out.Active, err = w.handle(ctx, r)
	if err != nil {
		out.Error = err.Error()
	}
	conn.SetWriteDeadline(time.Now().Add(time.Second))
	_ = json.NewEncoder(conn).Encode(out)
}

// Listen for changes instead of periodically forking nft to inspect a quiet
// machine. Notifications are hints only. Lost datagrams also trigger a full
// readback of our protected table and checks for conflicting zone assignments.
func watchFirewall() (int, error) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, unix.NETLINK_NETFILTER)
	if err != nil {
		return -1, err
	}
	addr := &unix.SockaddrNetlink{Family: unix.AF_NETLINK, Groups: 1 << (unix.NFNLGRP_NFTABLES - 1)}
	if err := unix.Bind(fd, addr); err != nil {
		unix.Close(fd)
		return -1, err
	}
	return fd, nil
}

func firewallChanged(fd int) bool {
	var buf [1]byte
	for i := 0; i < 256; i++ {
		_, _, err := unix.Recvfrom(fd, buf[:], unix.MSG_DONTWAIT)
		if errors.Is(err, unix.EAGAIN) {
			return i != 0
		}
		if err != nil {
			return true
		}
	}
	return true
}

func (w *worker) expired(now time.Time) bool {
	if w.lease == nil {
		return now.After(w.expires)
	}
	if w.lease.authorized != nil && !w.lease.authorized() {
		return true
	}
	if w.pidfd >= 0 && !alive(w.pidfd) {
		return true
	}
	// A listener can be detached independently of the core (e.g. reload).
	// Allow a brief reattachment, but never leave a dead queue routing traffic.
	c, _, err := w.lease.claim()
	if err != nil || !w.lease.owns(c) {
		return true
	}
	if firewallChanged(w.firewallFD) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if _, err := w.lease.verifyFilter(ctx, c, false); err != nil {
			return true
		}
	}
	if w.pidfd < 0 {
		return now.After(w.expires)
	}
	raw, err := os.ReadFile("/sys/class/net/" + c.Resources.Device + "/carrier")
	if err == nil && strings.TrimSpace(string(raw)) == "1" {
		w.downSince = time.Time{}
		return false
	}
	if w.downSince.IsZero() {
		w.downSince = now
	}
	return now.Sub(w.downSince) > 3*time.Second
}

func serve(ctx context.Context, ln *net.UnixListener, uid int) (result error) {
	defer ln.Close()
	if err := cleanupUID(ctx, uid); err != nil {
		return err
	}
	fd, err := watchFirewall()
	if err != nil {
		return fmt.Errorf("cannot monitor the TUN firewall: %w", err)
	}
	defer unix.Close(fd)
	w := worker{uid: uid, pidfd: -1, firewallFD: fd, expires: time.Now().Add(3 * time.Second)}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		result = errors.Join(result, w.release(cleanup))
	}()
	for ctx.Err() == nil && !w.expired(time.Now()) {
		if err := ln.SetDeadline(time.Now().Add(400 * time.Millisecond)); err != nil {
			return err
		}
		conn, err := ln.AcceptUnix()
		if errors.Is(err, os.ErrDeadlineExceeded) {
			continue
		}
		if err != nil {
			return err
		}
		hadLease := w.lease != nil
		w.accept(ctx, conn)
		if hadLease && w.lease == nil {
			// A compensating request may follow a failed reload immediately.
			w.expires = time.Now().Add(500 * time.Millisecond)
		}
	}
	return nil
}

// Used by systemd ExecStopPost and the builtin parent even after SIGKILL.
// Revalidate the invocation under the lock in Cleanup before deleting anything.
func cleanupUID(ctx context.Context, uid int) error {
	t := Lifecycle{}
	c, _, err := t.claim()
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if c.OwnerUID != uid {
		return nil
	}
	t = Lifecycle{Name: c.Service, InstanceID: c.Instance, ownerUID: c.OwnerUID, coreUID: c.CoreUID, invocation: c.Invocation, grant: c.Grant}
	return t.Cleanup(ctx)
}
