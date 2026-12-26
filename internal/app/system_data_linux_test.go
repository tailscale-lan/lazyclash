//go:build linux

package app

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestRootAppSelectsIndependentSystemDefaults(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires root to select system defaults")
	}
	t.Setenv("XDG_DATA_HOME", "/tmp/inherited-user-data")
	for _, name := range []string{"", "lazyclash-explicit-scope"} {
		a, err := New("", name)
		testutil.NoError(t, err)
		wantName := name
		if wantName == "" {
			wantName = DefaultService
		}
		if a.Name != wantName || a.Home != filepath.Join("/var/lib/lazyclash", wantName) {
			t.Fatalf("name/home inherited user environment: %q / %q", a.Name, a.Home)
		}
		s, ok := a.Service.(*service.Systemd)
		if !ok || s.Scope != service.System || s.Lifecycle != filepath.Join(a.Home, "installation", "lazyclash") || s.Home != a.Home {
			t.Fatalf("incorrect system service configuration: %+v", a.Service)
		}
	}
}

func rootSystemDirectory(t *testing.T) string {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("requires root to verify system data ownership")
	}
	dir, err := os.MkdirTemp("/tmp", "lazyclash-system-data-*")
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestSystemHomeRejectsWritableAndSymlinkAncestors(t *testing.T) {
	dir := rootSystemDirectory(t)
	home := filepath.Join(dir, "instance")
	testutil.NoError(t, os.Mkdir(home, 0700))
	testutil.NoError(t, trustedRootAncestors(home))
	testutil.NoError(t, os.Chmod(dir, 0777))
	if err := trustedRootAncestors(home); err == nil {
		t.Fatal("accepted a writable non-sticky ancestor")
	}
	testutil.NoError(t, os.Chmod(dir, 0700))
	link := filepath.Join(dir, "link")
	testutil.NoError(t, os.Symlink(home, link))
	if err := trustedRootAncestors(link); err == nil {
		t.Fatal("accepted a symbolic link as a system data directory")
	}
	testutil.NoError(t, os.Chmod(home, 0777|os.ModeSticky))
	if err := trustedRootAncestors(home); err == nil {
		t.Fatal("accepted a writable system home with the sticky bit")
	}
}

func TestSystemDataSeparatesRuntimeOwnershipFromProtectedFiles(t *testing.T) {
	dir := rootSystemDirectory(t)
	bin := filepath.Join(dir, "mihomo")
	testutil.NoError(t, os.WriteFile(bin, []byte("binary"), 0600))
	testutil.NoError(t, setOwnership(bin, 0, 65534, 0750, false))
	testutil.NoError(t, trustedRootFile(bin))
	runtime := filepath.Join(dir, "runtime")
	testutil.NoError(t, os.Mkdir(runtime, 0700))
	testutil.NoError(t, setOwnership(runtime, 65534, 65534, 0700, true))
	info, err := os.Stat(runtime)
	testutil.NoError(t, err)
	if stat := info.Sys().(*syscall.Stat_t); stat.Uid != 65534 || stat.Gid != 65534 || info.Mode().Perm() != 0700 {
		t.Fatalf("runtime ownership/mode = %v / %v", stat, info.Mode())
	}
	testutil.NoError(t, os.Chmod(bin, 0770))
	if err := trustedRootFile(bin); err == nil {
		t.Fatal("accepted a service-writable executable")
	}
}

func TestRootLifecycleIdentitySurvivesDamagedCurrent(t *testing.T) {
	dir := rootSystemDirectory(t)
	installation := filepath.Join(dir, "installation")
	testutil.NoError(t, os.Mkdir(installation, 0700))
	id := "0123456789abcdef01234567"
	path := filepath.Join(installation, service.InstanceFile)
	testutil.NoError(t, os.WriteFile(path, []byte(`{"id":"`+id+`","backend":"systemd"}`), 0600))
	a := &App{Home: dir}
	if actual, err := a.lifecycleIdentity(); err != nil || actual != id {
		t.Fatalf("stable cleanup identity: %q %v", actual, err)
	}
	testutil.NoError(t, os.Chmod(path, 0660))
	if _, err := a.lifecycleIdentity(); err == nil {
		t.Fatal("mutable cleanup identity accepted")
	}
}
func TestSystemHomeRejectsSandboxHiddenLocations(t *testing.T) {
	for _, path := range []string{"/tmp/root-data", "/var/tmp/root-data", "/root/lazyclash", "/home/alice/lazyclash", "/run/user/0/lazyclash"} {
		if err := systemHomeVisible(path); err == nil {
			t.Fatalf("hidden system home accepted: %s", path)
		}
	}
	testutil.NoError(t, systemHomeVisible("/var/lib/lazyclash/example"))
}

func TestControlSocketWhileServiceIsActivating(t *testing.T) {
	a := &App{Home: t.TempDir()}
	socket := a.controlSocket()
	testutil.NoError(t, os.MkdirAll(filepath.Dir(socket), 0700))
	listener, err := net.Listen("unix", socket)
	testutil.NoError(t, err)
	defer listener.Close()
	svc := &profileLifecycleService{status: service.Status{State: "activating", PID: os.Getpid()}}
	a.Service = svc
	if err := a.checkControlSocket(t.Context()); err != nil {
		t.Fatalf("managed socket during systemd start-post: %v", err)
	}
	svc.status.PID = os.Getppid()
	if err := a.checkControlSocket(t.Context()); err == nil {
		t.Fatal("accepted a socket owned by a different process")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := a.checkControlSocket(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("socket check after cancellation: %v", err)
	}
}
