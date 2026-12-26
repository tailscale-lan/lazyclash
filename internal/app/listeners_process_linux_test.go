//go:build linux

package app

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestCheckRuntimePortsTransfersOnlyOwnedRedirUDP(t *testing.T) {
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	testutil.NoError(t, err)
	port := udp.LocalAddr().(*net.UDPAddr).Port
	fd, err := udp.File()
	_ = udp.Close()
	testutil.NoError(t, err)
	// Give the child sole ownership of the outgoing Redir UDP socket.
	core := exec.Command("sleep", "30")
	core.ExtraFiles = []*os.File{fd}
	err = core.Start()
	_ = fd.Close()
	testutil.NoError(t, err)
	t.Cleanup(func() {
		_ = core.Process.Kill()
		_ = core.Wait()
	})
	running := service.Status{Active: true, PID: core.Process.Pid}
	current := manifest{Listeners: mihomo.ListenerOptions{CoreOS: "linux", RedirPort: port}}
	t.Run("IPv6-only wildcard leaves IPv4 handoff available", func(t *testing.T) {
		foreign, err := net.ListenPacket("udp6", net.JoinHostPort("::", strconv.Itoa(port)))
		if errors.Is(err, syscall.EAFNOSUPPORT) {
			t.Skip("IPv6 unavailable")
		}
		testutil.NoError(t, err)
		defer foreign.Close()
		if err := checkRuntimePorts(t.Context(), current, RuntimeSettings{MixedPort: port}, running); err != nil {
			t.Fatalf("IPv6-only socket blocked IPv4 handoff: %v", err)
		}
	})
	for name, next := range map[string]RuntimeSettings{
		"mixed":  {MixedPort: port},
		"socks":  {ListenerOptions: mihomo.ListenerOptions{SOCKSPort: port}},
		"tproxy": {ListenerOptions: mihomo.ListenerOptions{TProxyPort: port}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := checkRuntimePorts(t.Context(), current, next, running); err != nil {
				t.Fatalf("managed Redir UDP prevented port transfer: %v", err)
			}
			var occupied *occupiedListener
			if err := checkRuntimePorts(t.Context(), current, next, service.Status{Active: true, PID: os.Getpid()}); !errors.As(err, &occupied) || occupied.endpoint.Network != "udp" {
				t.Fatalf("foreign UDP bind was not reported: %v", err)
			}
		})
	}
	foreign, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 2), Port: port})
	testutil.NoError(t, err)
	defer foreign.Close()
	widened := RuntimeSettings{ListenerOptions: mihomo.ListenerOptions{AllowLAN: true}, MixedPort: port}
	var occupied *occupiedListener
	if err := checkRuntimePorts(t.Context(), current, widened, running); !errors.As(err, &occupied) || occupied.endpoint.Network != "udp" {
		t.Fatalf("managed Redir UDP masked another process's bind on the new wildcard: %v", err)
	}
}

func TestConfirmListenerSocketsIncludesScopeUDPAndStaleBindings(t *testing.T) {
	a := &App{Service: &service.Systemd{}}
	tcp, err := net.Listen("tcp4", "127.0.0.1:0")
	testutil.NoError(t, err)
	defer tcp.Close()
	addr := tcp.Addr().(*net.TCPAddr)
	m := manifest{Port: addr.Port}
	if err := a.confirmListenerSockets(os.Getpid(), manifest{}, m); err == nil || !strings.Contains(err.Error(), "udp") {
		t.Fatalf("missing UDP listener accepted: %v", err)
	}
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: addr.IP, Port: addr.Port})
	testutil.NoError(t, err)
	defer udp.Close()
	testutil.NoError(t, a.confirmListenerSockets(os.Getpid(), manifest{}, m))
	// A child with the same credentials provides an inspectable PID without
	// these descriptors. The VM's own parent may be a privileged launcher.
	other := exec.Command("sleep", "30")
	testutil.NoError(t, other.Start())
	t.Cleanup(func() {
		_ = other.Process.Kill()
		_ = other.Wait()
	})
	var conflict *occupiedListener
	if err := a.confirmListenerSockets(other.Process.Pid, manifest{}, m); !errors.As(err, &conflict) {
		t.Fatalf("foreign listener was not identified: %v", err)
	}
	lan := m
	lan.Listeners.AllowLAN = true
	if err := a.confirmListenerSockets(os.Getpid(), m, lan); err == nil {
		t.Fatal("loopback socket counted as a wildcard listener")
	}
	_ = tcp.Close()
	if err := a.confirmListenerSockets(os.Getpid(), m, manifest{}); err == nil || !strings.Contains(err.Error(), "udp") {
		t.Fatalf("obsolete UDP listener accepted: %v", err)
	}
	redir := manifest{}
	redir.Listeners.RedirPort = addr.Port
	if err := a.confirmListenerSockets(os.Getpid(), redir, manifest{}); err == nil || !strings.Contains(err.Error(), "udp") {
		t.Fatalf("obsolete optional redir UDP listener accepted: %v", err)
	}
	_ = udp.Close()
	testutil.NoError(t, a.confirmListenerSockets(os.Getpid(), m, manifest{}))
}

func TestConfirmListenerSocketsRejectsWildcardAtLoopbackPort(t *testing.T) {
	tcp, err := net.Listen("tcp4", "0.0.0.0:0")
	testutil.NoError(t, err)
	defer tcp.Close()
	_, port, _ := net.SplitHostPort(tcp.Addr().String())
	var target manifest
	target.Listeners.HTTPPort, _ = strconv.Atoi(port)
	a := &App{Service: &service.Systemd{}}
	if err := a.confirmListenerSockets(os.Getpid(), manifest{}, target); err == nil {
		t.Fatal("broad bind accepted for loopback-only configuration")
	}
	target.Listeners.AllowLAN = true
	testutil.NoError(t, a.confirmListenerSockets(os.Getpid(), manifest{}, target))
}

func TestConfirmListenerSocketsDiagnosesOverlappingForeignBinds(t *testing.T) {
	other := exec.Command("sleep", "30")
	testutil.NoError(t, other.Start())
	t.Cleanup(func() {
		_ = other.Process.Kill()
		_ = other.Wait()
	})
	a := &App{Service: &service.Systemd{}}
	for _, tt := range []struct {
		name, network, occupied, wanted string
		conflict                        bool
	}{
		{"wildcard blocked by specific", "tcp4", "127.0.0.1", "*", true},
		{"specific blocked by wildcard", "tcp4", "0.0.0.0", "127.0.0.1", true},
		{"different specific addresses", "tcp4", "127.0.0.2", "127.0.0.1", false},
		{"IPv6-only wildcard leaves IPv4 free", "tcp6", "::", "127.0.0.1", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			foreign, err := net.Listen(tt.network, net.JoinHostPort(tt.occupied, "0"))
			if err != nil {
				if tt.network == "tcp6" {
					t.Skipf("IPv6 unavailable: %v", err)
				}
				t.Fatal(err)
			}
			defer foreign.Close()
			var next manifest
			next.Listeners.HTTPPort = foreign.Addr().(*net.TCPAddr).Port
			next.Listeners.AllowLAN = true
			next.Listeners.BindAddress = tt.wanted
			err = a.confirmListenerSockets(other.Process.Pid, manifest{}, next)
			var conflict *occupiedListener
			if err == nil || errors.As(err, &conflict) != tt.conflict {
				t.Fatalf("want missing listener, conflict=%t, got %v", tt.conflict, err)
			}
		})
	}
	t.Run("missing mixed listener reports conflict on UDP", func(t *testing.T) {
		foreign, err := net.ListenPacket("udp6", "[::]:0")
		if errors.Is(err, syscall.EAFNOSUPPORT) {
			t.Skip("IPv6 unavailable")
		}
		testutil.NoError(t, err)
		defer foreign.Close()
		mixed := manifest{Port: foreign.LocalAddr().(*net.UDPAddr).Port}
		// With both endpoints missing, IPv4 is still free and a dual-stack UDP
		// wildcard is occupied. Only the latter should report a bind conflict.
		err = a.confirmListenerSockets(other.Process.Pid, manifest{}, mixed)
		var conflict *occupiedListener
		if err == nil || errors.As(err, &conflict) {
			t.Fatalf("expected a missing IPv4 listener, got %v", err)
		}
		mixed.Listeners.AllowLAN = true
		err = a.confirmListenerSockets(other.Process.Pid, manifest{}, mixed)
		if !errors.As(err, &conflict) || conflict.endpoint.Network != "udp" || !strings.Contains(err.Error(), "already in use") {
			t.Fatalf("expected a UDP bind conflict, got %v", err)
		}
	})
}
