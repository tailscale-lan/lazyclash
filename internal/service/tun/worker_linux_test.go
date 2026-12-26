package tun

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/process"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestGrantIsBoundToTheCallingAccountAndInstallation(t *testing.T) {
	for _, id := range []string{"", "-1", "+3", "0x10", "01", "4294967295", "4294967296"} {
		if _, err := parseUID(id); err == nil {
			t.Fatalf("accepted invalid UID %q", id)
		}
	}
	for _, id := range []string{"0", "501", "65534"} {
		uid, err := parseUID(id)
		if err != nil || strconv.Itoa(uid) != id {
			t.Fatalf("rejected UID %q: %v", id, err)
		}
	}
	t.Setenv("SUDO_UID", "0")
	t.Setenv("SUDO_USER", "root")
	if _, err := sudoUID(); err == nil {
		t.Fatal("root cannot authorize a user TUN on behalf of another account")
	}
	t.Setenv("SUDO_UID", "65534")
	if _, err := sudoUID(); err == nil {
		t.Fatal("trusted mismatched sudo credentials")
	}
	client := NewClient("lazyclash-test", strings.Repeat("a", 24), strings.Repeat("e", 48))
	g := grantRecord{Service: client.Service, Instance: client.Instance, Key: hash(client.Key)}
	if !client.valid() || !g.matches(client.identity()) {
		t.Fatal("valid installation refused")
	}
	for _, field := range []string{"service", "instance", "key"} {
		r := client.identity()
		switch field {
		case "service":
			r.Service += "-other"
		case "instance":
			r.Instance = strings.Repeat("b", 24)
		case "key":
			r.Key = g.Key
		}
		if g.matches(r) {
			t.Fatal("grant accepted changed " + field)
		}
	}
	if trustedDir("relative", false) == nil || trustedFile(filepath.Join(t.TempDir(), "binary"), true) == nil {
		t.Fatal("untrusted binary path accepted")
	}
}

func TestWorkerRejectsUntrustedRequestsBeforeDispatch(t *testing.T) {
	// Exercise SO_PEERCRED and the decoder without creating a real worker,
	// nft table or route. A decoded request would produce an error response.
	for _, tc := range []struct {
		name      string
		wrongPeer bool
		payload   string
	}{
		{"peer", true, "{}"},
		{"uid", false, `{"Verb":"prepare","UID":0}`},
		{"command", false, `{"Verb":"prepare","Command":"ignored"}`},
		{"oversize", false, `{"Service":"` + strings.Repeat("a", 2049) + `"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addr := &net.UnixAddr{Name: filepath.Join(t.TempDir(), "s"), Net: "unix"}
			ln, err := net.ListenUnix("unix", addr)
			testutil.NoError(t, err)
			defer ln.Close()
			client, err := net.DialUnix("unix", nil, addr)
			testutil.NoError(t, err)
			defer client.Close()
			server, err := ln.AcceptUnix()
			testutil.NoError(t, err)
			defer server.Close()
			uid, err := peerUID(server)
			if err != nil || uid != os.Geteuid() {
				t.Fatal(uid, err)
			}
			if tc.wrongPeer {
				uid++
			}
			if _, err := client.Write([]byte(tc.payload)); err != nil {
				t.Fatal(err)
			}
			w := worker{uid: uid, pidfd: -1}
			w.accept(t.Context(), server)
			if n, _ := client.Read(make([]byte, 1)); n != 0 || w.lease != nil {
				t.Fatal("invalid client reached the TUN dispatcher")
			}
		})
	}
}

func TestTUNPidfdTracksOnlyTheOriginalProcess(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cmd := exec.CommandContext(ctx, "sleep", "10")
	testutil.NoError(t, cmd.Start())
	defer func() {
		cancel()
		if cmd.ProcessState == nil {
			_ = cmd.Wait()
		}
	}()
	pid, uid := cmd.Process.Pid, os.Geteuid()
	stat, err := process.ReadStat(pid)
	testutil.NoError(t, err)
	if _, err := pinCore(pid, uid+1, stat.StartTicks); err == nil {
		t.Fatal("wrong UID")
	}
	if _, err := pinCore(pid, uid, stat.StartTicks+1); err == nil {
		t.Fatal("wrong start time")
	}
	fd, err := pinCore(pid, uid, stat.StartTicks)
	testutil.NoError(t, err)
	defer unix.Close(fd)
	if !alive(fd) || alive(-1) {
		t.Fatal("bad initial pidfd state")
	}
	cancel()
	_ = cmd.Wait()
	if alive(fd) {
		t.Fatal("dead core retained a lease")
	}
	w := worker{lease: &Lifecycle{}, pidfd: fd}
	if !w.expired(time.Now()) {
		t.Fatal("worker did not release exited core")
	}
}
