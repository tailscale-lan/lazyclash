package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

const monitorConnectionID = "4c87089e-0cbc-4a18-bb08-35e0bd073324"
const monitorOtherID = "218f06f1-e157-4ce0-bf7c-d218c1fb06d8"

// Route the private controller requests to a real, randomly allocated HTTP
// fixture. The installation's controller and all host services remain intact.
func monitorFixture(t *testing.T, a *App, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	target, err := url.Parse(server.URL)
	testutil.NoError(t, err)
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	t.Cleanup(transport.CloseIdleConnections)
	a.HTTP = &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		copy := req.Clone(req.Context())
		destination := *req.URL
		destination.Scheme, destination.Host = target.Scheme, target.Host
		copy.URL = &destination
		return transport.RoundTrip(copy)
	})}
}

func monitorConnection(id string) controller.Connection {
	return controller.Connection{ID: id, Metadata: controller.ConnectionMetadata{Network: "tcp", Type: "HTTP", SourceIP: "127.0.0.1", SourcePort: "42123", DestinationIP: "192.0.2.1", DestinationPort: "443", Host: "example.invalid"}, Upload: 7, Download: 11, Start: time.Date(2026, 10, 29, 0, 0, 0, 0, time.UTC), Chains: []string{"DIRECT"}}
}

func monitorResponse(w http.ResponseWriter, r *http.Request, connections controller.ConnectionSnapshot) {
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/version":
		_, _ = fmt.Fprint(w, `{"version":"v1.19.33"}`)
	case "/connections":
		_ = json.NewEncoder(w).Encode(connections)
	case "/traffic":
		_, _ = fmt.Fprintln(w, `{"up":123,"down":456}`)
	case "/memory":
		_, _ = fmt.Fprintln(w, "{\"inuse\":0}\n{\"inuse\":65536}")
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// Each reader gets a fresh instance for every service state. A failed
// ownership check must keep both stopped and active instances off the API.
func checkUnavailable(t *testing.T, check func(*testing.T, *App, string)) {
	t.Helper()
	for _, scenario := range []string{"uninstalled", "stopped", "unsupported", "unavailable", "unavailable/stopped"} {
		t.Run(scenario, func(t *testing.T) {
			state, _, _ := strings.Cut(scenario, "/")
			a, svc := testApp(t)
			if state != "uninstalled" {
				testutil.NoError(t, installTestCore(t.Context(), a, ""))
			}
			switch state {
			case "unsupported":
				a.Service, a.PlatformError = nil, errors.New("unsupported fixture platform")
			case "unavailable":
				svc.active = scenario == "unavailable"
				svc.verifyErr = errors.New("private-service-error")
			}
			var calls atomic.Int32
			monitorFixture(t, a, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); w.WriteHeader(500) })
			check(t, a, state)
			if calls.Load() != 0 || len(svc.actions) != 0 {
				t.Fatalf("unavailable service received %d controller requests and %v actions", calls.Load(), svc.actions)
			}
		})
	}
}

func TestRuntimeUnavailableStatesNeverContactController(t *testing.T) {
	checkUnavailable(t, func(t *testing.T, a *App, state string) {
		got, err := a.Runtime(t.Context())
		if err != nil || got.State != state || got.Traffic != nil || got.Connections != nil || got.Memory != nil {
			t.Fatalf("state=%+v error=%v", got, err)
		}
		if _, err := a.Connections(t.Context()); err == nil {
			t.Fatal("connections accepted an unavailable owned service")
		}
		if err := a.CloseConnection(t.Context(), monitorConnectionID); err == nil {
			t.Fatal("close accepted an unavailable owned service")
		}
		if err := a.CloseAllConnections(t.Context(), ConfigSource{}); err == nil {
			t.Fatal("bulk close accepted an unavailable or unowned service")
		}

	})
}

func TestRuntimeUsesCoreTotalsIncludingClosedConnectionsAndCounterReset(t *testing.T) {
	a, _ := runningApp(t)
	var phase atomic.Int32
	monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
		snapshot := controller.ConnectionSnapshot{UploadTotal: 1000, DownloadTotal: 2000, Connections: []controller.Connection{monitorConnection(monitorConnectionID)}}
		if phase.Load() == 1 {
			snapshot.Connections = []controller.Connection{}
		}
		if phase.Load() == 2 {
			snapshot.UploadTotal, snapshot.DownloadTotal = 3, 4
			snapshot.Connections = []controller.Connection{}
		}
		monitorResponse(w, r, snapshot)
	})
	var preferences []byte
	for p := int32(0); p < 3; p++ {
		phase.Store(p)
		got, err := a.Runtime(t.Context())
		if err != nil || got.State != "ready" || got.RunningVersion != "v1.19.33" || got.ObservedAt.IsZero() {
			t.Fatalf("phase=%d state=%+v error=%v", p, got, err)
		}
		if got.Traffic == nil || got.Traffic.Up != 123 || got.Traffic.Down != 456 || got.Memory == nil || *got.Memory != 65536 || got.Connections == nil {
			t.Fatalf("missing actual fixture metrics: %+v", got)
		}
		wantUpload, wantDownload := int64(1000), int64(2000)
		if p == 2 {
			wantUpload, wantDownload = 3, 4
		}
		if got.Connections.UploadTotal != wantUpload || got.Connections.DownloadTotal != wantDownload || (p > 0 && len(got.Connections.Connections) != 0) {
			t.Fatalf("totals were integrated or derived from active rows: %+v", got.Connections)
		}
		current := read(t, filepath.Join(a.SettingsDir, "settings.json"))
		if p == 0 {
			preferences = current
		} else if !bytes.Equal(current, preferences) {
			t.Fatal("runtime counters were persisted between observations")
		}
	}
	prefs, err := a.ReadPreferences(t.Context())
	if err != nil || !prefs.HasRun {
		t.Fatalf("observed successful external start was not remembered: %+v %v", prefs, err)
	}
}

func TestRuntimeMetricFailuresRemainIndependentAndRedacted(t *testing.T) {
	for _, failed := range []string{"traffic", "memory", "connections", "version"} {
		t.Run(failed, func(t *testing.T) {
			a, _ := runningApp(t)
			monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/"+failed {
					w.WriteHeader(http.StatusBadGateway)
					_, _ = fmt.Fprint(w, "private-controller-token")
					return
				}
				monitorResponse(w, r, controller.ConnectionSnapshot{UploadTotal: 100, DownloadTotal: 200, Connections: []controller.Connection{}})
			})
			got, err := a.Runtime(t.Context())
			testutil.NoError(t, err)
			want := "ready"
			if failed == "version" {
				want = "unavailable"
			}
			if got.State != want || (got.Traffic == nil) != (failed == "traffic" || failed == "version") || (got.Memory == nil) != (failed == "memory" || failed == "version") || (got.Connections == nil) != (failed == "connections" || failed == "version") {
				t.Fatalf("independent source states lost: %+v", got)
			}
			raw, _ := json.Marshal(got)
			if !strings.Contains(string(raw), "502") || strings.Contains(string(raw), "private-controller-token") {
				t.Fatalf("unsafe or unhelpful runtime error: %s", raw)
			}
		})
	}
}

func TestRuntimeSamplingReleasesLockAndRejectsLateStoppedSample(t *testing.T) {
	a, _ := runningApp(t)
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/memory" {
			_, _ = fmt.Fprintln(w, `{"inuse":0}`)
			w.(http.Flusher).Flush()
			close(started)
			select {
			case <-release:
				_, _ = fmt.Fprintln(w, `{"inuse":65536}`)
			case <-r.Context().Done():
			}
			return
		}
		monitorResponse(w, r, controller.ConnectionSnapshot{UploadTotal: 10, DownloadTotal: 20, Connections: []controller.Connection{}})
	})
	type observation struct {
		value RuntimeSnapshot
		err   error
	}
	done := make(chan observation, 1)
	go func() { value, err := a.Runtime(t.Context()); done <- observation{value, err} }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("metric sources were not requested concurrently")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	if err := a.Control(ctx, "stop"); err != nil {
		t.Fatalf("metric stream blocked service stop: %v", err)
	}
	once.Do(func() { close(release) })
	select {
	case got := <-done:
		if got.err == nil && (got.value.State == "ready" || got.value.Service.Active || got.value.Traffic != nil || got.value.Connections != nil || got.value.Memory != nil) {
			t.Fatalf("late sample advertised a stopped service as live: %+v", got.value)
		}
	case <-time.After(time.Second):
		t.Fatal("runtime did not finish after releasing its fixture stream")
	}
}

func TestRuntimeCancellationClosesAllMetricStreams(t *testing.T) {
	a, _ := runningApp(t)
	started, finished := make(chan string, 2), make(chan string, 2)
	monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/memory" || r.URL.Path == "/traffic" {
			started <- r.URL.Path
			<-r.Context().Done()
			finished <- r.URL.Path
			return
		}
		monitorResponse(w, r, controller.ConnectionSnapshot{UploadTotal: 0, DownloadTotal: 0, Connections: []controller.Connection{}})
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := a.Runtime(ctx); done <- err }()
	for range 2 {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("metric stream did not start")
		}
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation lost: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled runtime did not finish")
	}
	for range 2 {
		select {
		case <-finished:
		case <-time.After(time.Second):
			t.Fatal("cancelled request remained open")
		}
	}
}

type monitorService struct {
	Services
	inspect func(context.Context) (service.Status, error)
}

func (s monitorService) Inspect(ctx context.Context) (service.Status, error) {
	return s.inspect(ctx)
}

func TestRuntimeRejectsSamplesSpanningDifferentCoreProcesses(t *testing.T) {
	for _, tc := range []struct {
		name string
		pid  int
	}{
		{"new PID", 202},
		{"reused PID", 101},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, svc := installedApp(t)
			var inspections atomic.Int32
			a.Service = monitorService{Services: svc, inspect: func(ctx context.Context) (service.Status, error) {
				status := service.Status{Active: true, State: "active", PID: 101, StartTimestampMonotonic: 10}
				if inspections.Add(1) > 1 {
					status.PID, status.StartTimestampMonotonic = tc.pid, 20
				}
				return status, ctx.Err()
			}}
			monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
				monitorResponse(w, r, controller.ConnectionSnapshot{UploadTotal: 1000, DownloadTotal: 2000})
			})
			got, err := a.Runtime(t.Context())
			if err != nil || got.State != "unavailable" || got.RunningVersion != "" || got.Traffic != nil || got.Connections != nil || got.Memory != nil {
				t.Fatalf("stale runtime sample: %+v, err=%v", got, err)
			}
			prefs, err := a.ReadPreferences(t.Context())
			if err != nil || prefs.HasRun {
				t.Fatalf("recorded a start using a stale observation: HasRun=%v, err=%v", prefs.HasRun, err)
			}
		})
	}
}

func TestRuntimeRechecksServiceOwnershipAfterSampling(t *testing.T) {
	a, svc := runningApp(t)
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/memory" {
			_, _ = fmt.Fprintln(w, `{"inuse":0}`)
			w.(http.Flusher).Flush()
			close(started)
			select {
			case <-release:
				_, _ = fmt.Fprintln(w, `{"inuse":65536}`)
			case <-r.Context().Done():
			}
			return
		}
		monitorResponse(w, r, controller.ConnectionSnapshot{UploadTotal: 100, DownloadTotal: 200, Connections: []controller.Connection{}})
	})
	type observation struct {
		value RuntimeSnapshot
		err   error
	}
	done := make(chan observation, 1)
	go func() { value, err := a.Runtime(t.Context()); done <- observation{value, err} }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("memory stream did not start")
	}
	svc.verifyErr = errors.New("loaded service was replaced during the observation")
	once.Do(func() { close(release) })
	select {
	case got := <-done:
		if got.err == nil && (got.value.State == "ready" || got.value.Traffic != nil || got.value.Connections != nil || got.value.Memory != nil) {
			t.Fatalf("metrics survived failed ownership revalidation: %+v", got.value)
		}
	case <-time.After(time.Second):
		t.Fatal("runtime did not finish after releasing its stream")
	}
}

func TestCloseConnectionRechecksExactIDWithoutCloseAll(t *testing.T) {
	a, _ := runningApp(t)
	var mu sync.Mutex
	closed := false
	var requests, deletes atomic.Int32
	monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodDelete {
			if r.URL.Path != "/connections/"+monitorConnectionID || r.URL.RawQuery != "" {
				t.Errorf("wrong connection or close-all route used: %s", r.URL.Path)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			deletes.Add(1)
			closed = true
			w.WriteHeader(http.StatusNoContent)
			return
		}
		rows := []controller.Connection{monitorConnection(monitorOtherID)}
		if !closed {
			rows = append(rows, monitorConnection(monitorConnectionID))
		}
		monitorResponse(w, r, controller.ConnectionSnapshot{UploadTotal: 100, DownloadTotal: 200, Connections: rows})
	})
	for _, id := range []string{"", "../connections", "id/other", "id?query=token"} {
		if err := a.CloseConnection(t.Context(), id); err == nil {
			t.Fatalf("unsafe ID accepted: %q", id)
		}
	}
	if requests.Load() != 0 {
		t.Fatal("unsafe ID reached the controller")
	}
	testutil.NoError(t, a.CloseConnection(t.Context(), monitorConnectionID))
	if err := a.CloseConnection(t.Context(), monitorConnectionID); err == nil || !strings.Contains(err.Error(), "no longer active") {
		t.Fatalf("stale ID was not explicitly rejected: %v", err)
	}
	snapshot, err := a.Connections(t.Context())
	if err != nil || deletes.Load() != 1 || len(snapshot.Connections) != 1 || snapshot.Connections[0].ID != monitorOtherID || snapshot.UploadTotal != 100 {
		t.Fatalf("unrelated connection or counters changed: %+v, deletes=%d, err=%v", snapshot, deletes.Load(), err)
	}
}

func observedConnectionsSource(t *testing.T, a *App) ConfigSource {
	t.Helper()
	current, err := a.inspectConfigRuntime(t.Context())
	if err != nil || current.State != "ready" {
		t.Fatalf("expected live service, state=%s err=%v", current.State, err)
	}
	return current.source
}

func TestObservedConnectionCommandsRecheckProcessBeforeControllerAccess(t *testing.T) {
	a, _ := runningApp(t)
	var requests atomic.Int32
	monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})
	source := observedConnectionsSource(t, a)
	otherInstall, otherPID, otherStart := source, source, source
	otherInstall.Installation += "-new"
	otherPID.PID++
	otherStart.Started++
	for _, stale := range []ConfigSource{otherInstall, otherPID, otherStart} {
		if err := a.CloseAllConnections(t.Context(), stale); err == nil {
			t.Error("bulk close accepted a different process")
		}
		if err := a.CloseObservedConnection(t.Context(), monitorConnectionID, time.Now(), stale); err == nil {
			t.Error("single close accepted a different process")
		}
	}
	if requests.Load() != 0 {
		t.Fatal("stale actions contacted a replacement process")
	}
	source.Generation += "-before-reload"
	if err := a.CloseAllConnections(t.Context(), source); err != nil || requests.Load() != 1 {
		t.Fatalf("hot reload of the same process prevented close: %v", err)
	}
}

func TestCloseObservedConnectionRechecksStartBeforeDeleting(t *testing.T) {
	current := monitorConnection(monitorConnectionID)
	for _, test := range []struct {
		name           string
		observed, live time.Time
		wantDelete     bool
	}{
		{"same lifetime", current.Start.In(time.FixedZone("UTC+8", 8*3600)), current.Start, true},
		{"reused ID", current.Start, current.Start.Add(time.Nanosecond), false},
		{"unknown observed start", time.Time{}, current.Start, false},
		{"unknown live start", current.Start, time.Time{}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, _ := runningApp(t)
			var reads, deletes atomic.Int32
			monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/connections":
					reads.Add(1)
					connection := current
					connection.Start = test.live
					monitorResponse(w, r, controller.ConnectionSnapshot{Connections: []controller.Connection{connection}})
				case r.Method == http.MethodDelete && r.URL.Path == "/connections/"+current.ID:
					deletes.Add(1)
					w.WriteHeader(http.StatusNoContent)
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
					w.WriteHeader(http.StatusBadRequest)
				}
			})
			err := a.CloseObservedConnection(t.Context(), current.ID, test.observed, observedConnectionsSource(t, a))
			if reads.Load() != 1 || (err == nil) != test.wantDelete || deletes.Load() > 1 || (deletes.Load() == 1) != test.wantDelete {
				t.Fatalf("observed=%v live=%v: reads=%d deletes=%d err=%v", test.observed, test.live, reads.Load(), deletes.Load(), err)
			}
		})
	}
}

func TestCloseAllConnectionsUsesBulkEndpointWithoutListingRows(t *testing.T) {
	a, _ := runningApp(t)
	var calls atomic.Int32
	monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodDelete || r.URL.Path != "/connections" || r.URL.RawQuery != "" {
			t.Errorf("unexpected bulk close request: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	testutil.NoError(t, a.CloseAllConnections(t.Context(), observedConnectionsSource(t, a)))
	if calls.Load() != 1 {
		t.Fatalf("bulk close made %d controller requests, want one", calls.Load())
	}
}

func TestCloseAllConnectionsHoldsManagementLockUntilCancellation(t *testing.T) {
	a, _ := runningApp(t)
	started, canceled := make(chan struct{}), make(chan struct{})
	monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/connections" {
			t.Errorf("unexpected bulk close request: %s %s", r.Method, r.URL.Path)
		}
		close(started)
		<-r.Context().Done()
		close(canceled)
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	source := observedConnectionsSource(t, a)
	go func() { done <- a.CloseAllConnections(ctx, source) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("bulk close did not reach the fixture")
	}
	acquired := make(chan struct{})
	lockDone := make(chan error, 1)
	go func() { lockDone <- a.locked(t.Context(), func() error { close(acquired); return nil }) }()
	select {
	case <-acquired:
		t.Fatal("bulk close released management lock before request completed")
	case <-time.After(30 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("bulk close lost cancellation: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled bulk close remained blocked")
	}
	select {
	case err := <-lockDone:
		testutil.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("bulk close did not release management lock after cancellation")
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("canceled bulk close retained its HTTP request")
	}
}

func TestCloseAllConnectionsHTTPFailureDoesNotExposeResponse(t *testing.T) {
	for _, code := range []int{http.StatusUnauthorized, http.StatusInternalServerError, http.StatusFound} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			a, _ := runningApp(t)
			var calls atomic.Int32
			monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Location", "https://example.invalid/private-location-secret")
				w.WriteHeader(code)
				_, _ = w.Write([]byte("private-response-secret"))
			})
			err := a.CloseAllConnections(t.Context(), observedConnectionsSource(t, a))
			if err == nil || strings.Contains(err.Error(), "private-") {
				t.Fatalf("unsafe bulk close HTTP error: %v", err)
			}
			if calls.Load() != 1 {
				t.Fatalf("HTTP failure retried or redirected bulk close: %d requests", calls.Load())
			}
		})
	}
}
