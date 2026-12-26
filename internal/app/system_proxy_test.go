package app

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/proxy/sysproxy"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestDesktopProxyRequiresCredentialFreeListener(t *testing.T) {
	for _, method := range []byte{0, 2, 255} {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		testutil.NoError(t, err)
		done := make(chan error, 1)
		go func() {
			conn, err := listener.Accept()
			if err == nil {
				defer conn.Close()
				var request [4]byte
				_, err = io.ReadFull(conn, request[:])
				if err == nil && request != [4]byte{5, 2, 0, 2} {
					err = errors.New("unexpected SOCKS methods")
				}
				if err == nil {
					_, err = conn.Write([]byte{5, method})
				}
			}
			done <- err
		}()
		err = checkAnonymousListener(t.Context(), listener.Addr().(*net.TCPAddr).Port)
		listener.Close()
		if serverErr := <-done; serverErr != nil {
			t.Fatal(serverErr)
		}
		if (err == nil) != (method == 0) || errors.Is(err, errTerminalAuthRequired) != (method == 2) {
			t.Fatalf("SOCKS method %d: %v", method, err)
		}
	}
}

func TestSystemProxyStatusRequiresDesktopAndCoreReadback(t *testing.T) {
	live := sysproxy.Status{Desktop: "KDE Plasma", Available: true, Owned: true, Applied: true, Port: 18900}
	if s := systemProxyStatus(live, 18900, nil); s.State != "on" || !s.CanDisable || s.Desktop != live.Desktop {
		t.Fatal(s)
	}
	for _, port := range []int{-1, 0, 18901} {
		if s := systemProxyStatus(live, port, nil); s.State != "unavailable" || !s.CanDisable || s.CanEnable {
			t.Fatal(s)
		}
	}
	live.RefreshPending = true
	if s := systemProxyStatus(live, 18900, nil); s.State != "error" || s.Detail == "" || !s.CanDisable {
		t.Fatal(s)
	}
	live.RefreshPending = false
	live.Applied = false
	if s := systemProxyStatus(live, 18900, nil); s.State != "unapplied" || !s.CanDisable || s.CanEnable {
		t.Fatal(s)
	}
	live.Conflict = true
	if s := systemProxyStatus(live, 18900, nil); s.State != "conflict" || !s.CanDisable || s.CanEnable {
		t.Fatal(s)
	}
	live.Owned = false
	if s := systemProxyStatus(live, 18900, nil); s.State != "conflict" || s.CanDisable || s.CanEnable {
		t.Fatal(s)
	}
	live.Conflict = false
	if s := systemProxyStatus(live, 18900, nil); s.State != "off" || s.CanDisable || !s.CanEnable {
		t.Fatal(s)
	}
	if s := systemProxyStatus(live, 18900, errors.New("read failed")); s.State != "error" || s.Detail == "" {
		t.Fatal(s)
	}
}

// Opt in only from a disposable user's local graphical login. This exercises the
// real user unit, Mihomo, desktop settings and persistent ownership across App instances.
func TestLiveDesktopSystemProxy(t *testing.T) {
	if runtime.GOOS != "linux" || os.Getenv("LAZYCLASH_TEST_DESKTOP_PROXY") != "session" {
		t.Skip("requires a disposable desktop session and LAZYCLASH_TEST_DESKTOP_PROXY=session")
	}
	binary := os.Getenv("LAZYCLASH_TEST_MIHOMO")
	if !filepath.IsAbs(binary) {
		t.Fatal("requires LAZYCLASH_TEST_MIHOMO pointing to an absolute executable path")
	}
	runLiveDesktopSystemProxy(t, binary, nil)
}

func runLiveDesktopSystemProxy(t *testing.T, binary string, traffic func(*App, int)) {
	t.Helper()
	if os.Getuid() == 0 {
		t.Fatal("requires an ordinary user's desktop")
	}
	ctx := t.Context()
	home, name := t.TempDir(), "lazyclash-desktop-"+randomID()
	a, err := New(home, name)
	testutil.NoError(t, err)
	plan, err := a.PrepareInstall(ctx, release.Info{}, binary, false)
	testutil.NoError(t, err)
	if _, err = a.InstallCore(ctx, plan, download.Config{}, nil); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Control(ctx, "stop"); err != nil {
			t.Error(err)
		}
		if err := a.RemoveCore(ctx); err != nil {
			t.Error(err)
		}
	}()
	configure := func() int {
		t.Helper()
		port, err := a.GetRuntimeSettings(ctx)
		testutil.NoError(t, err)
		available := availableSettings(t)
		port.MixedPort, port.ControllerPort = available.MixedPort, available.ControllerPort
		plan, err := a.PrepareRuntimeSettings(ctx, port)
		testutil.NoError(t, err)
		applyFixtureSettings(t, ctx, a, plan)
		return port.MixedPort
	}
	check := func(want string, port int) {
		t.Helper()
		s, err := a.Snapshot(ctx)
		if err != nil || !s.Capabilities.SystemProxy.Supported || s.SystemProxy.State != want || s.SystemProxy.Port != port {
			t.Fatalf("system proxy = %+v, capability = %+v, error = %v", s.SystemProxy, s.Capabilities.SystemProxy, err)
		}
	}
	port := configure()
	check("off", 0)
	if err := a.SetSystemProxy(ctx, true); err == nil {
		t.Fatal("stopped endpoint was accepted")
	}
	testutil.NoError(t, a.Control(ctx, "start"))
	if traffic != nil {
		traffic(a, 0)
	}
	testutil.NoError(t, a.SetSystemProxy(ctx, true))
	defer func() {
		if err := a.SetSystemProxy(ctx, false); err != nil {
			t.Error(err)
		}
	}()
	check("on", port)
	if traffic != nil {
		traffic(a, port)
	}
	a, err = New(home, name)
	testutil.NoError(t, err)
	testutil.NoError(t, a.Control(ctx, "restart"))
	check("on", port)
	port = configure()
	live, err := sysproxy.Inspect(ctx, a.proxyNamespace())
	if err != nil || !live.Applied || live.Port != port {
		t.Fatalf("port commit: %+v %v", live, err)
	}
	config := filepath.Join(t.TempDir(), "profile.yaml")
	testutil.NoError(t, os.WriteFile(config, []byte("rules: ['MATCH,DIRECT']\n"), 0600))
	testutil.NoError(t, addTestSubscription(ctx, a, "desktop-e2e", config))
	testutil.NoError(t, a.Apply(ctx, "desktop-e2e"))
	check("on", port)
	if traffic != nil {
		traffic(a, port)
		testutil.NoError(t, a.SetSystemProxy(ctx, false))
		traffic(a, 0) // The same controller is running while the client connects directly.
		testutil.NoError(t, a.SetSystemProxy(ctx, true))
	}
	testutil.NoError(t, a.Control(ctx, "stop"))
	live, err = sysproxy.Inspect(ctx, a.proxyNamespace())
	if err != nil || live.Owned || live.Applied || live.Conflict {
		t.Fatalf("stop: %+v %v", live, err)
	}
	check("off", 0)
}
