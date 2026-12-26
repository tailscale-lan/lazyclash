package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/testutil"
)

const (
	initialSubscription = "mode: rule\nrules: ['MATCH,DIRECT']\n"
	secondSubscription  = "rules: ['MATCH,REJECT']\n"
	thirdSubscription   = "rules: ['DOMAIN,example.org,REJECT', 'MATCH,DIRECT']\n"
)

// Each entry point has its own App but manages the same installation, service,
// and controller. The source pauses the chosen response until the test releases it.
type delayedProfileDownload struct {
	url     string
	started chan struct{}
	release func()
	reloads atomic.Int32
}

func concurrentProfileApps(t *testing.T, blockRequest int32) (*App, *App, *fakeService, *delayedProfileDownload) {
	t.Helper()
	a, svc := installedApp(t)
	peer, err := New(a.Home, a.Name)
	testutil.NoError(t, err)
	peer.Service, peer.PlatformError = svc, nil
	peer.Validate, peer.DownloadGeo = a.Validate, a.DownloadGeo
	peer.ProbeProxy, peer.ProbeUDP = a.ProbeProxy, a.ProbeUDP
	peer.controlClient = fixtureControlClient(peer)

	released := make(chan struct{})
	source := &delayedProfileDownload{started: make(chan struct{}), release: sync.OnceFunc(func() { close(released) })}
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := count.Add(1)
		if n == blockRequest {
			close(source.started)
			select {
			case <-released:
			case <-r.Context().Done():
				return
			}
		}
		bodies := []string{initialSubscription, secondSubscription, thirdSubscription}
		if n > int32(len(bodies)) {
			http.Error(w, "unexpected additional download", http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, bodies[n-1])
	}))
	t.Cleanup(func() {
		source.release()
		server.Close()
	})
	source.url = server.URL + "/subscription"
	control := a.HTTP.Transport
	a.HTTP = &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() == source.url {
			return server.Client().Transport.RoundTrip(req)
		}
		if req.Method == http.MethodPut && req.URL.Path == "/configs" {
			source.reloads.Add(1)
		}
		return control.RoundTrip(req)
	})}
	peer.HTTP = a.HTTP
	return a, peer, svc, source
}

// Wait until the server has the request. The returned function releases the
// response and waits for the operation, even on machines with slow storage.
func (s *delayedProfileDownload) pause(t *testing.T, operation func(context.Context) error) func() error {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	var result error
	go func() {
		defer close(done)
		result = operation(ctx)
	}()
	wait := func() {
		t.Helper()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("subscription operation did not finish")
		}
	}
	t.Cleanup(func() {
		cancel()
		s.release()
		wait()
	})
	select {
	case <-s.started:
	case <-done:
		t.Fatalf("operation finished before requesting its subscription: %v", result)
	case <-time.After(10 * time.Second):
		t.Fatal("subscription did not reach the server")
	}
	return func() error {
		s.release()
		wait()
		return result
	}
}

func TestSlowRefreshPreservesConcurrentStopOrSelection(t *testing.T) {
	for _, action := range []string{"stop", "select"} {
		t.Run(action, func(t *testing.T) {
			a, peer, svc, source := concurrentProfileApps(t, 2)
			testutil.NoError(t, addTestSubscription(t.Context(), a, "remote", source.url))
			addFixtureProfile(t, a, "other")
			svc.active = true
			finish := source.pause(t, func(ctx context.Context) error { return a.Refresh(ctx, "remote") })
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var err error
			if action == "stop" {
				err = peer.Control(ctx, "stop")
			} else {
				err = peer.Apply(ctx, "other")
			}
			if err != nil {
				t.Fatalf("%s did not finish while the download was paused: %v", action, err)
			}
			_, generation, err := peer.load()
			testutil.NoError(t, err)
			reloads := source.reloads.Load()
			testutil.NoError(t, finish())
			lib, _, err := a.library().Load()
			revision := digest([]byte(secondSubscription))
			if err != nil || lib.Profiles[fixtureProfileID(lib, "remote")].Spec.Revision != revision {
				t.Fatal("finished download did not update its saved profile", err)
			}
			m, current, err := a.load()
			if err != nil || source.reloads.Load() != reloads {
				t.Fatal("finishing the download contacted the controller again", err)
			}
			if action == "stop" {
				if svc.active || !slices.Equal(svc.actions, []string{"stop"}) || m.Applied != testProfileID(t, a, "remote") || m.Build == nil || m.Build.Recipe == nil || m.Build.Recipe.Revision != revision {
					t.Fatalf("stopped refresh failed to prepare next start: selected=%q actions=%v", m.Applied, svc.actions)
				}
			} else if !svc.active || len(svc.actions) != 0 || m.Applied != testProfileID(t, a, "other") || current != generation {
				t.Fatalf("finished download displaced the user's selection: selected=%q generation=%q actions=%v", m.Applied, current, svc.actions)
			}
		})
	}
}

func TestLateRefreshCannotOverwriteNewerRefresh(t *testing.T) {
	a, peer, _, source := concurrentProfileApps(t, 2)
	testutil.NoError(t, addTestSubscription(t.Context(), a, "remote", source.url))
	finish := source.pause(t, func(ctx context.Context) error { return a.Refresh(ctx, "remote") })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := peer.Refresh(ctx, "remote"); err != nil {
		t.Fatal("newer refresh could not finish before the old response arrived", err)
	}
	_, latest, err := peer.load()
	testutil.NoError(t, err)
	var conflict *diag.Error
	if err := finish(); !errors.As(err, &conflict) || conflict.Code != "diagnostic.profile.downloadChanged" {
		t.Fatalf("stale refresh returned %v", err)
	}
	lib, _, err := a.library().Load()
	if err != nil || lib.Profiles[fixtureProfileID(lib, "remote")].Spec.Revision != digest([]byte(thirdSubscription)) {
		t.Fatal("late download replaced the newer saved profile", err)
	}
	if m, current, err := a.load(); err != nil || current != latest || m.Build == nil || m.Build.Recipe == nil || m.Build.Recipe.Revision != lib.Profiles[fixtureProfileID(lib, "remote")].Spec.Revision {
		t.Fatal("late download changed the newer applied profile", err)
	}
}

func TestConcurrentFirstImportsSelectOnlyTheFirstSaved(t *testing.T) {
	a, peer, svc, source := concurrentProfileApps(t, 1)
	var slow ProfileImportResult
	finish := source.pause(t, func(ctx context.Context) error {
		var err error
		slow, err = a.ImportProfile(ctx, ProfileDraft{Name: "slow", Address: source.url})
		return err
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	fast, err := peer.ImportProfile(ctx, ProfileDraft{Name: "fast", Address: source.url})
	if err != nil || !fast.Selected {
		t.Fatalf("first saved import was not selected while slow request was pending: %+v %v", fast, err)
	}
	if err := finish(); err != nil || slow.Selected || slow.ID == "" || slow.ID == fast.ID {
		t.Fatalf("slow import did not remain a separate saved profile: %+v %v", slow, err)
	}
	lib, _, err := a.library().Load()
	if err != nil || len(lib.Profiles) != 2 || lib.Profiles[slow.ID].Spec.Revision != digest([]byte(initialSubscription)) || lib.Profiles[fast.ID].Spec.Revision != digest([]byte(secondSubscription)) {
		t.Fatal("concurrent imports lost a downloaded source", err)
	}
	if m, _, err := a.load(); err != nil || m.Applied != fast.ID || svc.active || len(svc.actions) != 0 {
		t.Fatalf("late import changed the selected profile or started the core: selected=%q actions=%v err=%v", m.Applied, svc.actions, err)
	}
}

func TestRefreshAllProfilesRereadsCurrentDocumentsAndBatchTargets(t *testing.T) {
	for _, action := range []string{"rename and edit", "delete next", "replace next address", "reorder"} {
		t.Run(action, func(t *testing.T) {
			a, peer, _, source := concurrentProfileApps(t, 2)
			testutil.NoError(t, addTestSubscription(t.Context(), a, "first", source.url))
			path := filepath.Join(t.TempDir(), "local.yaml")
			write(t, path, []byte(initialSubscription))
			testutil.NoError(t, addTestSubscription(t.Context(), a, "next", path))
			first, next := testProfileID(t, a, "first"), testProfileID(t, a, "next")
			testutil.NoError(t, a.RelocateProfile(t.Context(), first, next, false))
			var summary ProfileRefreshSummary
			finish := source.pause(t, func(ctx context.Context) error {
				var err error
				summary, err = a.RefreshAllProfiles(ctx)
				return err
			})
			const global = "dns:\n  ipv6: true\n"
			const scoped = "log-level: warning\n"
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			want := ProfileRefreshSummary{Updated: 2}
			switch action {
			case "rename and edit":
				testutil.NoError(t, setTestProfileName(ctx, peer, first, "renamed"))
				testutil.NoError(t, editProfileOverrides(t, peer, "", []byte(global)))
				testutil.NoError(t, editProfileOverrides(t, peer, first, []byte(scoped)))
			case "delete next":
				testutil.NoError(t, peer.DeleteProfileWithReplacement(ctx, next, ""))
				want = ProfileRefreshSummary{Updated: 1, Failed: 1}
			case "replace next address":
				path = filepath.Join(t.TempDir(), "replacement.yaml")
				write(t, path, []byte(thirdSubscription))
				testutil.NoError(t, setTestProfileAddress(ctx, peer, next, path))
				want = ProfileRefreshSummary{Updated: 1, Failed: 1}
			case "reorder":
				testutil.NoError(t, peer.RelocateProfile(ctx, next, first, false))
			}
			if err := finish(); (err == nil) != (want.Failed == 0) || summary != want {
				t.Fatalf("batch result: %+v, %v", summary, err)
			}
			lib, _, err := a.library().Load()
			if err != nil || lib.Profiles[first].Spec.Revision != digest([]byte(secondSubscription)) {
				t.Fatal("first download did not commit", err)
			}
			switch action {
			case "rename and edit":
				m, _, err := a.load()
				if err != nil || lib.Profiles[first].Name != "renamed" || m.Applied != first ||
					m.Build == nil || m.Build.GlobalOverride != global || m.Build.Recipe == nil || m.Build.Recipe.Overrides != scoped ||
					m.Build.Recipe.Revision != lib.Profiles[first].Spec.Revision {
					t.Fatal("download overwrote concurrent metadata or used old overrides", err)
				}
			case "delete next":
				if _, ok := lib.Profiles[next]; ok {
					t.Fatal("batch resurrected a deleted profile")
				}
			case "replace next address":
				if record := lib.Profiles[next]; record.Address != path || record.Spec.Revision != digest([]byte(thirdSubscription)) {
					t.Fatal("batch replaced a concurrent source change")
				}
			case "reorder":
				if !slices.Equal(lib.OrderedProfileIDs(), []string{next, first}) {
					t.Fatal("batch restored the old order")
				}
			}
		})
	}
}
