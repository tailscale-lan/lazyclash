package sysproxy

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

// dconf retains these keys when Deepin is uninstalled. They must still block
// acquisition from another desktop sharing /system/proxy/.
func checkDormantDeepinAuthentication(t *testing.T, ctx context.Context, m manager) {
	t.Helper()
	const key = "/system/proxy/https/use-authentication"
	testutil.NoError(t, exec.CommandContext(ctx, "dconf", "write", key, "true").Run())
	state, err := m.access(ctx, nil)
	if err != nil || state["https.use-authentication"] != (field{true, true}) || m.canTakeOver(state) {
		t.Fatalf("shared dconf authentication flag failed to prevent acquisition: %v", err)
	}
	testutil.NoError(t, exec.CommandContext(ctx, "dconf", "reset", key).Run())
}

// Opt in only from a disposable Deepin graphical account. Exercise the same
// Network1 interface as the DDE control center for the independent external edit.
func TestDeepinSessionIntegration(t *testing.T) {
	mode := os.Getenv("LAZYCLASH_TEST_DESKTOP_PROXY")
	if mode != "deepin-session" && mode != "deepin-no-service" {
		t.Skip("requires a disposable Deepin login")
	}
	ctx := t.Context()
	m, err := current(ctx)
	if err != nil || m.desktop != "Deepin" {
		t.Fatalf("requires the caller's local Deepin login: %v", err)
	}
	m.dir = t.TempDir()
	if mode == "deepin-no-service" {
		writable, err := exec.CommandContext(ctx, "gsettings", "writable", "com.deepin.wrap.gnome.system.proxy", "mode").Output()
		if err != nil || strings.TrimSpace(string(writable)) != "true" {
			t.Fatal("negative test requires the installed, writable DDE proxy schema")
		}
		owner, err := exec.CommandContext(ctx, "gdbus", "call", "--session", "--dest", "org.freedesktop.DBus", "--object-path", "/org/freedesktop/DBus", "--method", "org.freedesktop.DBus.NameHasOwner", "org.deepin.dde.Network1").Output()
		if err != nil || strings.TrimSpace(string(owner)) != "(false,)" {
			t.Fatal("negative test requires a live bus without a Network1 owner")
		}
		s, err := m.inspect(ctx, "missing-service-test")
		if err != nil || s.Available {
			t.Fatalf("Deepin without Network1 exposed desktop proxy control: available=%t, error=%v", s.Available, err)
		}
		return
	}
	original, err := m.access(ctx, nil)
	if err != nil || !m.canTakeOver(original) {
		t.Fatalf("requires inactive, credential-free, writable DDE settings: %v", err)
	}
	const owner = "deepin-desktop-integration"
	const authFlag = "/system/proxy/https/use-authentication"
	command := func(name string, args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(ctx, name, args...).Output()
		if err != nil {
			t.Fatalf("%s failed: %v", name, err)
		}
		return strings.TrimSpace(string(out))
	}
	authOverride := command("dconf", "read", authFlag)
	defer func() {
		if authOverride == "" {
			command("dconf", "reset", authFlag)
		} else {
			command("dconf", "write", authFlag, authOverride)
		}
		cur, err := m.access(ctx, nil)
		if err == nil && !sameOverrides(original, cur) {
			err = m.replace(ctx, cur, original)
		}
		if err != nil {
			t.Errorf("restoring the disposable Deepin configuration: %v", err)
		}
	}()
	testutil.NoError(t, m.update(ctx, owner, 18321, []string{"127.0.0.1"}, false))
	command("gdbus", "call", "--session", "--dest", "org.deepin.dde.Network1", "--object-path",
		"/org/deepin/dde/Network1", "--method", "org.deepin.dde.Network1.SetProxy", "https",
		"external-control-center.invalid", "18444")
	command("dconf", "write", authFlag, "true")
	// Both desktops read the same database. Neither may send stored DDE
	// credentials to a new endpoint by acquiring or reconciling this profile.
	shared := m
	shared.desktopSettings = gsettingsBackend("gnome")
	shared.access = func(ctx context.Context, c *change) (snapshot, error) {
		return invokeGio(ctx, os.Environ(), c, "gnome")
	}
	external, err := m.access(ctx, nil)
	if err != nil || external["https.use-authentication"].Value != true ||
		external["https.host"].Value != "external-control-center.invalid" {
		t.Fatalf("external DDE edits were not observed: %v", err)
	}
	for _, viewer := range []manager{m, shared} {
		s, err := viewer.inspect(ctx, owner)
		if err != nil || !s.Owned || !s.Conflict || s.Applied {
			t.Fatalf("expected an externally changed owned proxy, error = %v", err)
		}
		testutil.NoError(t, viewer.update(ctx, owner, 18322, nil, true))
	}
	testutil.NoError(t, m.update(ctx, owner, 0, nil, false))
	live, err := m.access(ctx, nil)
	if err != nil || !reflect.DeepEqual(live, external) {
		t.Fatalf("release replaced DDE's external edits: %v", err)
	}
	rec, _, err := m.load()
	if err != nil || rec != nil {
		t.Fatalf("release retained the ownership journal: %v", err)
	}
	command("gsettings", "set", "com.deepin.wrap.gnome.system.proxy", "mode", "none")
	for _, viewer := range []manager{m, shared} {
		err := viewer.update(ctx, owner, 18322, nil, false)
		if err == nil || errors.Is(err, errUnavailable) {
			t.Fatalf("expected a conflict on dormant DDE authentication: %v", err)
		}
	}
	t.Log("DDE Network1 external edit and extra protocol authentication survived reconciliation and explicit release")
}
