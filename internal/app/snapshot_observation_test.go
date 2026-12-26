package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

// Pause only the first read. A retry sees a distinct proxy directory and port.
func interleaveControllerRead[T any](t *testing.T, a *App, path string, read func(context.Context) (T, error), change func(context.Context)) (T, error) {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_CURRENT_DESKTOP", "")
	started, release := make(chan struct{}), make(chan struct{})
	var reads atomic.Int32
	monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == path && reads.Add(1) == 1 {
			close(started)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		name, port := "old", 18789
		if reads.Load() > 1 {
			name, port = "new", 18790
		}
		switch r.URL.Path {
		case "/proxies":
			fmt.Fprintf(w, `{"proxies":{"%s":{"type":"Direct"}}}`, name)
		case "/configs":
			fmt.Fprintf(w, `{"mode":"rule","tun":{"enable":false},"mixed-port":%d}`, port)
		default:
			monitorResponse(w, r, controller.ConnectionSnapshot{UploadTotal: 100, DownloadTotal: 45, Connections: []controller.Connection{monitorConnection(monitorConnectionID)}})
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	var value T
	var err error
	done := make(chan struct{})
	defer func() {
		cancel()
		// A failed change may call t.Fatal while the read is pending.
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("controller read did not stop on cancellation")
		}
	}()
	go func() {
		defer close(done)
		value, err = read(ctx)
	}()
	select {
	case <-started:
	case <-done:
		t.Fatalf("read completed before GET %s: %v", path, err)
	case <-ctx.Done():
		t.Fatalf("waiting for GET %s: %v", path, ctx.Err())
	}
	func() {
		defer close(release)
		writeCtx, stop := context.WithTimeout(ctx, time.Second)
		defer stop()
		change(writeCtx)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatalf("read did not finish after releasing GET %s: %v", path, ctx.Err())
	}
	return value, err
}

func TestSnapshotAndConnectionsRejectReadAcrossStop(t *testing.T) {
	for _, path := range []string{"/proxies", "/connections"} {
		t.Run(path[1:], func(t *testing.T) {
			a, svc := runningApp(t)
			a.ProbeProxy = func(_ context.Context, port int) error {
				t.Errorf("probed stale terminal port %d after stop", port)
				return nil
			}
			stop := func(ctx context.Context) {
				if err := a.Control(ctx, "stop"); err != nil || svc.active {
					t.Fatalf("pending GET %s blocked stop: %v", path, err)
				}
			}
			if path == "/connections" {
				c, err := interleaveControllerRead(t, a, path, a.Connections, stop)
				if err == nil || c.UploadTotal != 0 || c.DownloadTotal != 0 || len(c.Connections) != 0 {
					t.Fatalf("accepted stale connections: count=%d up=%d down=%d err=%v", len(c.Connections), c.UploadTotal, c.DownloadTotal, err)
				}
				return
			}
			s, err := interleaveControllerRead(t, a, path, a.Snapshot, stop)
			if s.Service.Active || s.RunningVersion != "" || s.Proxies != nil || s.TerminalPort != 0 || s.TUNActual != nil {
				t.Fatalf("accepted running data after stop: active=%v version=%q port=%d err=%v", s.Service.Active, s.RunningVersion, s.TerminalPort, err)
			}
			if err == nil && (!s.Installed || !s.Desired.Known || s.Desired.Running) {
				t.Fatalf("missing current stopped state: installed=%v desired=%+v", s.Installed, s.Desired)
			}
		})
	}
}

func TestSnapshotRejectsChangedControllerSource(t *testing.T) {
	for _, change := range []string{"reused PID", "generation", "core revision", "provider revision", "selection revision"} {
		t.Run(change, func(t *testing.T) {
			a, svc := installedApp(t)
			var started atomic.Uint64
			started.Store(10)
			a.Service = monitorService{Services: svc, inspect: func(ctx context.Context) (service.Status, error) {
				return service.Status{Active: true, State: "active", PID: 101, StartTimestampMonotonic: started.Load()}, ctx.Err()
			}}
			a.ProbeProxy = func(_ context.Context, port int) error {
				if port == 18789 {
					t.Error("probed endpoint from stale controller response")
				}
				return nil
			}
			_, generation, err := a.load()
			testutil.NoError(t, err)
			s, err := interleaveControllerRead(t, a, "/proxies", a.Snapshot, func(context.Context) {
				switch change {
				case "generation":
					generation = switchRuntimeGeneration(t, a)
				case "reused PID":
					started.Store(20)
				case "core revision":
					// A rollback may have restored the original generation.
					a.beginProxyChange(proxyCoreScope)()
				case "provider revision":
					a.beginProxyChange(proxyScope{"provider", "remote"})()
				case "selection revision":
					a.beginProxyChange(proxyScope{"selection", "PROXY"})()
				}
			})
			if _, stale := s.Proxies["old"]; stale || s.TerminalPort == 18789 {
				t.Fatalf("accepted stale directory or port: source=%+v port=%d err=%v", s.Source, s.TerminalPort, err)
			}
			if err == nil && (s.Source.Started != started.Load() || s.Source.Generation != generation || s.Proxies["new"].Name != "new" || s.TerminalPort != 18790) {
				t.Fatalf("inconsistent retry: source=%+v port=%d", s.Source, s.TerminalPort)
			}
		})
	}
}

func TestSnapshotDiscardsUnverifiedReadsBeforePublication(t *testing.T) {
	for _, change := range []string{"external stop", "ownership lost", "binary replaced", "recovery blocked", "cancelled"} {
		t.Run(change, func(t *testing.T) {
			a, svc := runningApp(t)
			a.ProbeProxy = func(context.Context, int) error {
				t.Error("probed an unverified endpoint")
				return nil
			}
			cancel := make(chan context.CancelFunc, 1)
			read := func(ctx context.Context) (Snapshot, error) {
				queryCtx, stop := context.WithCancel(ctx)
				defer stop()
				cancel <- stop
				return a.Snapshot(queryCtx)
			}
			s, err := interleaveControllerRead(t, a, "/proxies", read, func(ctx context.Context) {
				if err := a.locked(ctx, func() error {
					switch change {
					case "external stop":
						// Unlike Control(stop), this does not mark a first run.
						svc.active = false
					case "ownership lost":
						svc.verifyErr = errors.New("unit replaced")
					case "binary replaced":
						bin, _, _ := a.paths()
						write(t, bin, []byte("changed"))
					case "recovery blocked":
						write(t, filepath.Join(a.Home, "apply-pending.json"), []byte("{}"))
					case "cancelled":
						(<-cancel)()
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			})
			if s.RunningVersion != "" || s.Proxies != nil || s.TerminalPort != 0 || s.TUNActual != nil || s.HasRun {
				t.Fatal("published unverified controller data")
			}
			switch change {
			case "external stop":
				if err != nil || !s.Installed || s.Service.Active {
					t.Fatalf("missing stopped snapshot: %v", err)
				}
			case "ownership lost":
				if err != nil || !errors.Is(s.ServiceDiagnostic, svc.verifyErr) {
					t.Fatalf("missing ownership diagnostic: %v", err)
				}
			case "cancelled":
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("lost cancellation: %v", err)
				}
			default:
				if err == nil {
					t.Fatal("missing verification error")
				}
			}
			if saved, _, err := prefs.Read(a.SettingsDir); err != nil || saved.HasRun {
				t.Fatalf("recorded unverified first run: hasRun=%v err=%v", saved.HasRun, err)
			}
		})
	}
}

// Another CLI can change live listeners and roll back without changing the
// generation, PID, or the first App's in-memory proxy counters.
func TestSnapshotRejectsListenerRollbackByAnotherApp(t *testing.T) {
	a, svc := installedApp(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_CURRENT_DESKTOP", "")
	initial, err := a.PrepareRuntimeSettings(t.Context(), availableSettings(t))
	testutil.NoError(t, err)
	applyFixtureSettings(t, t.Context(), a, initial)
	svc.active = true
	other, _ := testApp(t)
	other.Home, other.SettingsDir, other.Service = a.Home, a.SettingsDir, svc
	before, generation, err := other.load()
	testutil.NoError(t, err)
	next := manifestSettings(before)
	next.MixedPort = 0
	plan, err := other.PrepareRuntimeSettingsEdit(t.Context(), manifestSettings(before), next)
	testutil.NoError(t, err)
	var patched map[string]json.RawMessage
	patches, reads := 0, 0
	api := other.HTTP.Transport
	other.HTTP.Transport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/configs" {
			return api.RoundTrip(r)
		}
		if r.Method == http.MethodPatch {
			patches++
			if err := json.NewDecoder(r.Body).Decode(&patched); err != nil {
				return nil, err
			}
			if patches == 1 {
				// Readback fails after a completed write, forcing an in-place undo.
				delete(patched, "mixed-port")
			}
		}
		raw, _ := json.Marshal(patched)
		return proxyTestResponse(r, string(raw)), nil
	})
	original := a.HTTP.Transport
	a.HTTP.Transport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/configs" {
			return original.RoundTrip(r)
		}
		reads++
		port := before.Port
		if reads == 1 {
			if _, err := other.ApplyRuntimeSettings(r.Context(), plan); err == nil || patches != 2 {
				t.Fatalf("expected a failed change and its rollback, patches=%d err=%v", patches, err)
			}
			port = 0 // Response sampled between the two writes.
		}
		return proxyTestResponse(r, fmt.Sprintf(`{"mode":"rule","tun":{"enable":false},"mixed-port":%d}`, port)), nil
	})
	s, err := a.Snapshot(t.Context())
	if err != nil || reads != 2 || s.Generation != generation || s.TerminalPort != before.Port || len(svc.actions) > 0 {
		t.Fatalf("reads=%d port=%d want=%d actions=%v err=%v", reads, s.TerminalPort, before.Port, svc.actions, err)
	}
}

func TestSnapshotPreservesForeignRevisionAndAllowsStop(t *testing.T) {
	a, svc := runningApp(t)
	path := filepath.Join(a.Home, controllerRevisionFile)
	if _, err := a.Snapshot(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertMissing(t, path) // Ordinary reads never advance the revision.
	write(t, path, []byte("unrelated"))
	if _, err := a.Snapshot(t.Context()); err == nil {
		t.Fatal("trusted a foreign controller revision")
	}
	if err := a.Control(t.Context(), "stop"); err != nil || svc.active {
		t.Fatalf("controller observation blocked stop: %v", err)
	}
	if string(read(t, path)) != "unrelated" {
		t.Fatal("foreign revision was changed")
	}
}

func TestSnapshotRetriesChangedSourceOnlyOnce(t *testing.T) {
	a, _ := runningApp(t)
	var queries atomic.Int32
	monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/proxies" {
			queries.Add(1)
			a.beginProxyChange(proxyCoreScope)()
			fmt.Fprint(w, `{"proxies":{}}`)
			return
		}
		monitorResponse(w, r, controller.ConnectionSnapshot{})
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	s, err := a.Snapshot(ctx)
	if err == nil || ctx.Err() != nil || queries.Load() != 2 || s.HasRun || s.RunningVersion != "" {
		t.Fatalf("queries=%d version=%q err=%v", queries.Load(), s.RunningVersion, err)
	}
}

func TestSnapshotReadsSharedBypassAfterProbe(t *testing.T) {
	a, _ := runningApp(t)
	other := t.TempDir()
	a.ProbeProxy = func(ctx context.Context, port int) error {
		return prefs.Edit(ctx, other, a.SettingsDir, func(p *prefs.Values) error {
			p.TerminalBypass, p.SystemBypass = "terminal.test", "system.test"
			return nil
		})
	}
	s, err := interleaveControllerRead(t, a, "/proxies", a.Snapshot, func(context.Context) {})
	if err != nil || s.TerminalPort != 18789 || s.TerminalBypass.Custom != "terminal.test" || s.SystemProxy.Bypass.Custom != "system.test" {
		t.Fatalf("observed terminal=%q desktop=%q, err=%v", s.TerminalBypass.Custom, s.SystemProxy.Bypass.Custom, err)
	}
}

func TestSnapshotUsesCurrentTerminalPreferencesAfterRead(t *testing.T) {
	a, _ := runningApp(t)
	// Another instance can share the settings directory but own a separate lock.
	other := t.TempDir()
	s, err := interleaveControllerRead(t, a, "/proxies", a.Snapshot, func(ctx context.Context) {
		if err := prefs.Edit(ctx, other, a.SettingsDir, func(p *prefs.Values) error {
			p.TerminalDefault, p.TerminalBypass = true, "new.test"
			return nil
		}); err != nil {
			t.Error(err)
		}
	})
	if err != nil || !s.TerminalDefault || s.TerminalBypass.Custom != "new.test" {
		t.Fatalf("terminal default=%v bypass=%q err=%v", s.TerminalDefault, s.TerminalBypass.Custom, err)
	}
}
