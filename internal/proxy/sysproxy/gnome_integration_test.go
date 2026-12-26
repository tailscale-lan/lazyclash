package sysproxy

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// Run with LAZYCLASH_TEST_DESKTOP_PROXY=session in a disposable login using
// the GNOME schema, or "isolated" for a private bus and database.
func TestGnomeSessionIntegration(t *testing.T) {
	mode := os.Getenv("LAZYCLASH_TEST_DESKTOP_PROXY")
	if runtime.GOOS != "linux" || mode != "session" && mode != "isolated" {
		t.Skip("requires an explicitly selected Linux desktop test environment")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	var m manager
	if mode == "session" {
		var err error
		m, err = current(ctx)
		if err != nil {
			t.Fatalf("GNOME local session: %v", err)
		}
	}
	m.dir = t.TempDir()
	if mode == "isolated" && os.Getenv("LAZYCLASH_PRIVATE_DCONF") == "" {
		home := t.TempDir()
		cmd := exec.CommandContext(ctx, "/usr/bin/dbus-run-session", "--", os.Args[0],
			"-test.run", "^TestGnomeSessionIntegration$", "-test.v")
		cmd.Env = []string{"HOME=" + home, "XDG_RUNTIME_DIR=" + home, "XDG_CONFIG_HOME=" + home + "/config",
			"XDG_CURRENT_DESKTOP=GNOME", "PATH=/usr/bin:/bin", "LAZYCLASH_TEST_DESKTOP_PROXY=isolated",
			"LAZYCLASH_PRIVATE_DCONF=1"}
		out, err := cmd.CombinedOutput()
		t.Logf("%s", out)
		testutil.NoError(t, err)
		return
	}
	if mode == "isolated" {
		m.desktopSettings = gsettingsBackend("gnome")
		m.access = func(ctx context.Context, req *change) (snapshot, error) {
			return invokeGio(ctx, os.Environ(), req, "gnome")
		}
		checkDormantDeepinAuthentication(t, ctx, m)
	}
	baseline := prepareGSettingsTest(t, ctx, m)
	client := newDesktopClient(t, ctx)
	client.check(0)

	const resolver = `
import json
from gi.repository import Gio
r = Gio.ProxyResolver.get_default()
uris = ["http://desktop-test.invalid", "https://desktop-test.invalid", "ssh://desktop-test.invalid",
        "ftp://desktop-test.invalid", "http://localhost", "http://127.0.0.1", "https://[::1]"]
print(json.dumps([r.lookup(uri, None)[0] for uri in uris]))
`
	checkResolution := func(port int) {
		t.Helper()
		out, err := exec.CommandContext(ctx, "/usr/bin/python3", "-I", "-c", resolver).Output()
		var got []string
		if err != nil || json.Unmarshal(out, &got) != nil {
			t.Fatalf("GIO client could not resolve test URIs: %v", err)
		}
		if len(got) != 7 {
			t.Fatal("incomplete independent GIO observation")
		}
		// Some libproxy versions use direct FTP when the desktop's native
		// FTP endpoint is empty. Require that exact route when requested.
		directFTP := os.Getenv("LAZYCLASH_TEST_GIO_FTP_DIRECT") == "1"
		for i, raw := range got {
			if port == 0 || i >= 4 || i == 3 && directFTP {
				if raw != "direct://" {
					t.Fatalf("GIO lookup %d did not bypass the proxy", i)
				}
				continue
			}
			u, err := url.Parse(raw)
			if err != nil || u.Host != fmt.Sprintf("127.0.0.1:%d", port) || u.User != nil {
				t.Fatalf("GIO lookup %d used an unexpected endpoint", i)
			}
			isSOCKS := u.Scheme == "socks" || u.Scheme == "socks5"
			// libproxy uses HTTP for FTP and GIO's GNOME resolver uses
			// SOCKS. The verified mixed listener supports either.
			if i < 2 && u.Scheme != "http" || i == 2 && !isSOCKS || i == 3 && !isSOCKS && u.Scheme != "http" {
				t.Fatalf("GIO lookup %d selected an unsupported protocol", i)
			}
		}
		t.Logf("independent GIO client confirmed HTTP, HTTPS, SSH and all three loopback exceptions at port %d", port)
		if port == 0 || directFTP {
			t.Log("independent GIO client confirmed direct FTP")
		} else {
			t.Logf("independent GIO client confirmed proxied FTP at port %d", port)
		}
	}
	set := func(port int, automatic bool) {
		t.Helper()
		testutil.NoError(t, m.update(ctx, "integration-test", port, []string{"localhost", "127.0.0.1", "::1"}, automatic))
	}
	checkGIO := func(port int) {
		t.Helper()
		// Some distributions' default libproxy resolver does not consume
		// this desktop's native settings. Verify that known behavior explicitly.
		if os.Getenv("LAZYCLASH_TEST_GIO_STAYS_DIRECT") == "1" {
			port = 0
		}
		checkResolution(port)
		client.check(port)
	}
	set(client.first, false)
	checkGIO(client.first)
	testutil.NoError(t, m.update(ctx, "integration-test", client.first, []string{"localhost", "127.0.0.1", "::1", "bypass-edit.test"}, true))
	state, err := m.inspect(ctx, "integration-test")
	if err != nil || !state.Applied || !slices.Contains(strings.Split(state.LiveBypass, ","), "bypass-edit.test") {
		t.Fatalf("custom bypass missing from desktop readback: %+v, %v", state, err)
	}
	checkCustom := func(wantDirect bool) {
		t.Helper()
		if os.Getenv("LAZYCLASH_TEST_GIO_STAYS_DIRECT") == "1" {
			return
		}
		out, err := exec.CommandContext(ctx, "/usr/bin/python3", "-I", "-c", "from gi.repository import Gio; print(Gio.ProxyResolver.get_default().lookup('http://bypass-edit.test', None)[0])").Output()
		if err != nil || (strings.TrimSpace(string(out)) == "direct://") != wantDirect {
			t.Fatalf("custom GIO resolution %q, %v", out, err)
		}
	}
	checkCustom(true)
	set(client.first, true)
	checkCustom(false)
	set(client.second, true)
	checkGIO(client.second)
	set(0, false)
	client.check(0)
	checkResolution(0)
	live, err := m.access(ctx, nil)
	if err != nil || !reflect.DeepEqual(baseline, live) {
		t.Fatal("disable did not restore inherited and user-set values")
	}
	checkExternalGSettingsEdit(t, ctx, m, client.first, client.second)
}

func checkExternalGSettingsEdit(t *testing.T, ctx context.Context, m manager, first, second int) {
	t.Helper()
	set := func(port int, automatic bool) {
		t.Helper()
		testutil.NoError(t, m.update(ctx, "external-edit-test", port, []string{"localhost", "127.0.0.1", "::1"}, automatic))
	}
	set(first, false)
	live, err := m.access(ctx, nil)
	testutil.NoError(t, err)
	external := maps.Clone(live)
	external["http.host"] = field{"externally-managed.invalid", true}
	testutil.NoError(t, m.replace(ctx, live, external))
	set(second, true)
	set(0, false)
	live, err = m.access(ctx, nil)
	if err != nil || !reflect.DeepEqual(external, live) {
		t.Fatal("lazyClash replaced an external edit")
	}
	t.Log("external edit survived port reconciliation and release")
}

// Probe a negative case in a dedicated Xfce or LXQt login. Even with the
// GSettings schema installed and writable, its contents need not reach apps.
func TestUnsupportedDesktopGSettingsIntegration(t *testing.T) {
	if runtime.GOOS != "linux" || os.Getenv("LAZYCLASH_TEST_UNSUPPORTED_DESKTOP") != "1" {
		t.Skip("requires an explicitly selected disposable Xfce or LXQt desktop")
	}
	switch strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP")) {
	case "xfce", "lxqt":
	default:
		t.Fatal("this test only runs in a disposable Xfce or LXQt login")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if s, err := Inspect(ctx, "test"); err != nil || s.Available {
		t.Fatalf("unexpected system proxy capability: %v, %v", s.Available, err)
	}
	m := manager{dir: t.TempDir(), desktopSettings: gsettingsBackend("gnome")}
	m.access = func(ctx context.Context, request *change) (snapshot, error) {
		return invokeGio(ctx, os.Environ(), request, "gnome")
	}
	prepareGSettingsTest(t, ctx, m)
	client := newDesktopClient(t, ctx)
	client.check(0)
	testutil.NoError(t, m.update(ctx, "test", client.first, []string{"localhost", "127.0.0.1", "::1"}, false))
	client.check(0)
}

func prepareGSettingsTest(t *testing.T, ctx context.Context, m manager) snapshot {
	t.Helper()
	original, err := m.access(ctx, nil)
	if err != nil || !m.canTakeOver(original) {
		t.Fatalf("requires writable GNOME/dconf and an inactive disposable proxy configuration: %v", err)
	}
	// The explicit integration test owns this disposable configuration,
	// including the one external edit deliberately introduced below.
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		live, err := m.access(ctx, nil)
		if err == nil && !sameOverrides(original, live) {
			err = m.replace(ctx, live, original)
		}
		if err != nil {
			t.Errorf("restoring disposable settings: %v", err)
		}
	})

	// Include a pre-existing bypass in the desktop profile. These distinct
	// loopback addresses let the persistent client test real TCP routes
	// without resolving or reaching anything outside the machine.
	baseline := maps.Clone(original)
	baseline["ignore-hosts"] = field{[]any{"127.0.0.3", "lc-desktop-bypass.test"}, true}
	testutil.NoError(t, m.replace(ctx, original, baseline))
	return baseline
}

// Firefox reads the Unix desktop proxy itself. Distributions using libproxy
// can select a different resolver for GIO applications in the same session.
func TestDesktopFirefoxIntegration(t *testing.T) {
	if runtime.GOOS != "linux" || os.Getenv("LAZYCLASH_TEST_DESKTOP_FIREFOX") == "" {
		t.Skip("requires Firefox and a disposable desktop with the two test hosts")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	t.Cleanup(cancel)
	m, err := current(ctx)
	if err != nil || m.database != "gnome" {
		t.Fatalf("requires a local desktop using the proxy GSettings schema: %v", err)
	}
	m.dir = t.TempDir()
	baseline := prepareGSettingsTest(t, ctx, m)
	client := startDesktopClient(t, ctx, firefoxClientProgram)
	client.check(0)
	for _, port := range []int{client.first, client.second, 0} {
		testutil.NoError(t, m.update(ctx, "firefox-integration", port, []string{"localhost", "127.0.0.1", "::1"}, port == client.second))
		client.check(port)
	}
	live, err := m.access(ctx, nil)
	if err != nil || !reflect.DeepEqual(live, baseline) {
		t.Fatal("Firefox integration did not restore the original field values and inherited settings")
	}
	checkExternalGSettingsEdit(t, ctx, m, client.first, client.second)
}
