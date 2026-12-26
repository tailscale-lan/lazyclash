package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestTerminalProxyExplicitEnableStartsOnlyOnceAndUsesLivePort(t *testing.T) {
	a, svc := installedApp(t)
	serveConfigReadback(a, `{"mixed-port":18789,"mode":"rule","tun":{"enable":false}}`)
	ctx := t.Context()
	for range 2 {
		err := a.locked(ctx, func() error {
			endpoint, err := a.terminalEndpointLocked(ctx, true)
			if err == nil && endpoint != a.terminalEndpoint(18789) {
				t.Fatalf("unexpected live endpoint: %+v", endpoint)
			}
			return err
		})
		testutil.NoError(t, err)
	}
	if !svc.active || strings.Join(svc.actions, ",") != "start" {
		t.Fatalf("repeated enable changed core lifecycle: %v", svc.actions)
	}
	// A failed listener check is not evidence of a stopped service.
	a.ProbeProxy = func(context.Context, int) error { return errTerminalAuthRequired }
	if _, err := a.terminalEndpointLocked(ctx, true); !errors.Is(err, errTerminalAuthRequired) || len(svc.actions) != 1 {
		t.Fatalf("failed probe caused a restart or was ignored: %v %v", err, svc.actions)
	}
}

func TestTerminalProxyExplicitEnableRejectsUnsafeStarts(t *testing.T) {
	for _, name := range []string{"uninstalled", "foreign", "changing", "supervisor", "disabled", "start failed"} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			a, svc := testApp(t)
			if name != "uninstalled" {
				testutil.NoError(t, installTestCore(ctx, a, ""))
			}
			wantAction := ""
			switch name {
			case "foreign":
				svc.verifyErr = errors.New("foreign service")
			case "changing":
				a.Service = removalService{fakeService: svc, status: service.Status{State: "deactivating"}}
			case "supervisor":
				a.Service = removalService{fakeService: svc, status: service.Status{State: "failed", SupervisorPID: 19}}
			case "disabled":
				current, err := a.GetRuntimeSettings(ctx)
				testutil.NoError(t, err)
				next := current
				next.MixedPort = 0
				plan, err := a.PrepareRuntimeSettingsEdit(ctx, current, next)
				testutil.NoError(t, err)
				applyFixtureSettings(t, ctx, a, plan)
			case "start failed":
				wantAction = "start"
				svc.actionHook = func(context.Context, string) error { return errors.New("start failed") }
			}
			if endpoint, err := a.terminalEndpointLocked(ctx, true); err == nil || endpoint.Port != 0 ||
				strings.Join(svc.actions, ",") != wantAction || svc.active {
				t.Fatalf("endpoint port=%d, err=%v, actions=%v", endpoint.Port, err, svc.actions)
			}
			if name == "uninstalled" {
				assertMissing(t, filepath.Join(a.Home, "installation"))
			}
		})
	}
}

func TestTerminalProxyEndpointRequiresOwnedRunningCoreAndObservedPort(t *testing.T) {
	for _, tc := range []struct {
		name, port            string
		active, foreign, want bool
	}{
		{"actual port differs from manifest", `,"mixed-port":18789`, true, false, true},
		{"missing port", "", true, false, false},
		{"disabled mixed listener", `,"mixed-port":0`, true, false, false},
		{"stopped core", `,"mixed-port":18789`, false, false, false},
		{"foreign service", `,"mixed-port":18789`, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, svc := installedApp(t)
			svc.active = tc.active
			if tc.foreign {
				svc.verifyErr = errors.New("foreign service")
			}
			monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"mode":"rule","tun":{"enable":false}%s}`, tc.port)
			})
			probed := 0
			a.ProbeProxy = func(_ context.Context, port int) error { probed = port; return nil }
			err := a.locked(t.Context(), func() error {
				e, err := a.terminalEndpointLocked(t.Context(), false)
				if err == nil && (e.Port != 18789 || e.Host != "127.0.0.1" || e.Namespace == "") {
					t.Fatal(e)
				}
				return err
			})
			if (err == nil) != tc.want {
				t.Fatal(err)
			}
			if tc.want && probed != 18789 {
				t.Fatal("manifest port was used instead of actual port", probed)
			}
			if !tc.want && probed != 0 {
				t.Fatal("unverified endpoint probed", probed)
			}
		})
	}
}

// A slow shell-state write must not let another application operation commit
// newer ports before this observation publishes its old port.
func TestTerminalProxyObservationPublishesBeforeReleasingApplicationLock(t *testing.T) {
	checkTerminalPublicationLock(t, false)
}

func TestCancelledSnapshotReleasesInstanceWhileWaitingForShell(t *testing.T) {
	checkTerminalPublicationLock(t, true)
}

func checkTerminalPublicationLock(t *testing.T, cancelWaiting bool) {
	t.Helper()
	cache, err := filepath.EvalSymlinks(t.TempDir())
	testutil.NoError(t, err)
	t.Setenv("XDG_CACHE_HOME", cache)
	state := filepath.Join(cache, "lazyclash", "shell")
	testutil.NoError(t, os.MkdirAll(filepath.Join(state, "sessions"), 0700))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	readCtx, stopRead := context.WithCancel(ctx)
	defer stopRead()
	unlock, err := store.Lock(ctx, state)
	testutil.NoError(t, err)
	defer func() {
		if unlock != nil {
			unlock()
		}
	}()
	a, _ := runningApp(t)
	observed := make(chan struct{})
	a.ProbeProxy = func(context.Context, int) error {
		// HTTP is outside the instance lock. The endpoint probe and publish
		// form its final, serialized section.
		close(observed)
		return nil
	}
	monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/configs":
			fmt.Fprint(w, `{"mode":"rule","tun":{"enable":false},"mixed-port":18789}`)
		case "/proxies":
			fmt.Fprint(w, `{"proxies":{}}`)
		default:
			monitorResponse(w, r, controller.ConnectionSnapshot{})
		}
	})
	done := make(chan error, 1)
	go func() { _, err := a.Snapshot(readCtx); done <- err }()
	select {
	case <-observed:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	acquired := make(chan struct{})
	writer := make(chan error, 1)
	go func() { writer <- a.locked(ctx, func() error { close(acquired); return nil }) }()
	select {
	case <-acquired:
		t.Fatal("observation released application lock before publishing endpoint")
	case <-time.After(150 * time.Millisecond):
	}
	if cancelWaiting {
		stopRead()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("cancelled publication: %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("cancelled snapshot kept waiting for the shell lock")
		}
		testutil.NoError(t, <-writer)
		return
	}
	unlock()
	unlock = nil
	testutil.NoError(t, <-done)
	testutil.NoError(t, <-writer)
}

func pendingTerminalSave(t *testing.T, original bool) []byte {
	t.Helper()
	raw, err := json.Marshal(pending{
		Old: "generations/g-aaaaaaaaaaaaaaaaaaaaaaaa", New: "generations/g-bbbbbbbbbbbbbbbbbbbbbbbb",
		OldGuard: strings.Repeat("a", 64), NewGuard: strings.Repeat("b", 64), PreviousTerminalDefault: &original,
	})
	testutil.NoError(t, err)
	return raw
}

func TestNewShellInheritsCommittedDefaultDuringPortSave(t *testing.T) {
	for _, original := range []bool{false, true} {
		t.Run(fmt.Sprint(original), func(t *testing.T) {
			a, _ := installedApp(t)
			a.SettingsDir = t.TempDir()
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			journal := filepath.Join(a.Home, "apply-pending.json")
			unlock, err := store.Lock(ctx, a.Home)
			testutil.NoError(t, err)
			defer unlock()
			check := func(want bool) {
				t.Helper()
				if got := a.TerminalDefaultNamespace(ctx) != ""; got != want || ctx.Err() != nil {
					t.Fatalf("new shell inherited enabled=%t, want %t (context %v)", got, want, ctx.Err())
				}
			}
			save := func(value bool) {
				t.Helper()
				testutil.NoError(t, a.saveTerminalDefaultLocked(ctx, &value))
			}
			// An unrelated manager holding the lock must not stall attachment.
			save(original)
			check(original)
			raw := pendingTerminalSave(t, original)
			write(t, journal, raw)
			save(!original)
			check(original)
			testutil.NoError(t, store.Remove(journal, raw))
			check(!original)
			save(true)
			write(t, journal, []byte("{"))
			check(false)
		})
	}
}

func TestNewShellNeverAdoptsRepeatedlyRolledBackDefault(t *testing.T) {
	a, _ := installedApp(t)
	a.SettingsDir = t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			if a.TerminalDefaultNamespace(ctx) != "" {
				t.Error("new shell inherited a rolled back default")
				return
			}
		}
	}()
	defer func() { cancel(); <-done }()

	journal := filepath.Join(a.Home, "apply-pending.json")
	raw := pendingTerminalSave(t, false)
	for range 20 {
		testutil.NoError(t, store.Replace(journal, raw, nil, 0600))
		testutil.NoError(t, a.saveTerminalDefaultLocked(ctx, new(true)))
		testutil.NoError(t, a.saveTerminalDefaultLocked(ctx, new(false)))
		testutil.NoError(t, store.Remove(journal, raw))
	}
}

func TestTerminalDefaultProbeYieldsToWriterAndLeavesRecoveryToManager(t *testing.T) {
	a, _ := installedApp(t)
	var shell shellproxy.Manager
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	unlock, err := store.Lock(ctx, a.Home)
	testutil.NoError(t, err)
	err = a.ResolveTerminalDefault(ctx, &shell)
	unlock()
	if !errors.Is(err, unix.EWOULDBLOCK) {
		t.Fatalf("busy instance should immediately defer the probe: %v", err)
	}
	// Recovery belongs to explicit management operations.
	journal := filepath.Join(a.Home, "install-pending.json")
	write(t, journal, []byte(`{"ID":"keep"}`))
	if err := a.ResolveTerminalDefault(ctx, &shell); err == nil {
		t.Fatal("default accepted a generation with pending recovery")
	}
	if got := string(read(t, journal)); got != `{"ID":"keep"}` {
		t.Fatalf("prompt changed the installation journal: %s", got)
	}
}

func TestAuthenticatedTerminalUsesFirstAccountAndManualCopyUsesSelectedAccount(t *testing.T) {
	a, svc := installedApp(t)
	seedDeployedAccess(t, a, []string{"first:secret", "name@:p'@ss"}, mihomo.AccessRules{LANAllowedIPs: mihomo.DefaultLANAllowedIPs})
	svc.active = true
	const port = 18813
	serveConfigReadback(a, fmt.Sprintf(`{"mode":"rule","tun":{"enable":false},"mixed-port":%d}`, port))
	a.ProbeProxy = func(context.Context, int) error { return errTerminalAuthRequired }
	ctx := t.Context()
	endpoint, err := a.terminalEndpointLocked(ctx, false)
	expected := a.terminalEndpoint(port)
	_, config, _ := a.paths()
	expected.UseCredentials(config, url.UserPassword("first", "secret"))
	if err != nil || endpoint != expected {
		t.Fatal("automatic hook did not select the first account for the verified loopback listener")
	}
	if _, err := a.probeTerminalEndpoint(ctx, port, nil, ""); !errors.Is(err, errTerminalAuthRequired) {
		t.Fatal("enabled a listener with no matching account")
	}
	snapshot, err := a.Snapshot(ctx)
	if err != nil || !snapshot.TerminalAuthRequired || snapshot.TerminalPort != port {
		t.Fatalf("authenticated manual port missing: port=%d required=%t err=%v", snapshot.TerminalPort, snapshot.TerminalAuthRequired, err)
	}
	accounts, err := a.GetProxyAuth(ctx)
	testutil.NoError(t, err)
	address, err := a.GetTerminalProxyAddress(ctx, accounts, "name@", port)
	u, parseErr := url.Parse(address)
	if err != nil || parseErr != nil || u.Host != fmt.Sprintf("127.0.0.1:%d", port) || u.User == nil || u.User.Username() != "name@" {
		t.Fatal("selected terminal account or live endpoint is incorrect")
	}
	if pass, _ := u.User.Password(); pass != "p'@ss" {
		t.Fatal("credential was not encoded correctly")
	}
	for _, tc := range []struct {
		user string
		port int
		auth bool
	}{
		{"name@", port + 1, true}, {"unknown", port, true}, {"name@", port, false},
	} {
		if !tc.auth {
			a.ProbeProxy = func(context.Context, int) error { return nil }
		}
		got, err := a.GetTerminalProxyAddress(ctx, accounts, tc.user, tc.port)
		if got != "" || err == nil || strings.Contains(err.Error(), "p'@ss") {
			t.Fatal("stale account, port, or authentication decision returned a credential")
		}
	}
	endpoint, err = a.terminalEndpointLocked(ctx, false)
	if err != nil || endpoint != a.terminalEndpoint(port) {
		t.Fatal("exempt loopback should use an anonymous endpoint")
	}
}
