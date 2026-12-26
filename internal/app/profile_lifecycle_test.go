package app

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

type profileLifecycleService struct {
	Services
	status service.Status
}

// Observe or reject the load at the point Mihomo would reread current/config.yaml.
// Leave readiness checks and other controller requests to the installed fixture.
func onProfileReload(t *testing.T, a *App, handle func() int) {
	t.Helper()
	transport := a.HTTP.Transport
	a.HTTP.Transport = fixtureTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPut {
			return transport.RoundTrip(req)
		}
		if req.URL.RequestURI() != "/configs?force=true" {
			t.Fatalf("unexpected PUT %s", req.URL.RequestURI())
		}
		response := proxyTestResponse(req, "")
		response.StatusCode = handle()
		return response, nil
	})
}

func TestRunningProfileSwitchAndDeactivationHotReload(t *testing.T) {
	a, svc := installedApp(t)
	addFixtureProfile(t, a, "one")
	addFixtureProfile(t, a, "two")
	testutil.NoError(t, a.Apply(t.Context(), "one"))
	// The two profiles have identical bytes. An explicit selection must still
	// validate and load the newly selected generation in the observed process.
	unit := &profileLifecycleService{Services: svc, status: service.Status{State: "active", Active: true, PID: 42, StartTimestampMonotonic: 1234}}
	a.Service = unit
	validations, reloads := 0, 0
	a.Validate = func(context.Context, string, string, string) error {
		validations++
		return nil
	}
	want := testProfileID(t, a, "two")
	onProfileReload(t, a, func() int {
		m, _, err := a.load()
		if err != nil || m.Applied != want || m.Build.Profile != want {
			t.Fatalf("reload observed selection %q, want %q: %v", m.Applied, want, err)
		}
		reloads++
		return http.StatusNoContent
	})
	testutil.NoError(t, a.Apply(t.Context(), "two"))
	want = "default"
	testutil.NoError(t, a.DeactivateProfile(t.Context(), testProfileID(t, a, "two")))
	if len(svc.actions) != 0 || reloads != 2 || validations != 2 {
		t.Fatalf("switch and deactivate: actions=%v reloads=%d validations=%d", svc.actions, reloads, validations)
	}
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
}

func TestRunningProfileSwitchRestartsWhenPublishingGeoFiles(t *testing.T) {
	a, svc := installedApp(t)
	addFixtureProfile(t, a, "geo")
	svc.active = true
	_, _, live := a.paths()
	a.Validate = func(_ context.Context, _, _, data string) error {
		return os.WriteFile(filepath.Join(data, "GeoSite.dat"), geotest.GeoSite(), 0600)
	}
	onProfileReload(t, a, func() int {
		t.Fatal("sent hot reload while replacing a GEO database")
		return http.StatusBadRequest
	})
	testutil.NoError(t, a.Apply(t.Context(), "geo"))
	if !svc.active || !slices.Equal(svc.actions, []string{"stop", "restart"}) ||
		!slices.Equal(read(t, filepath.Join(live, "GeoSite.dat")), geotest.GeoSite()) {
		t.Fatalf("GEO data was not published with a controlled restart: %v", svc.actions)
	}
}

func (s *profileLifecycleService) Inspect(ctx context.Context) (service.Status, error) {
	return s.status, ctx.Err()
}

func TestProfileApplyRejectsServiceTransitionsBeforeValidation(t *testing.T) {
	for _, state := range []string{"activating", "deactivating", "reloading"} {
		t.Run(state, func(t *testing.T) {
			a, s := installedApp(t)
			addFixtureProfile(t, a, "test")
			a.Service = &profileLifecycleService{Services: s, status: service.Status{State: state}}
			a.Validate = func(context.Context, string, string, string) error {
				t.Fatal("profile validation began during a service transition")
				return nil
			}
			_, before, err := a.load()
			testutil.NoError(t, err)
			generations := profileGenerationNames(t, a)
			if err := a.Apply(t.Context(), "test"); err == nil || !strings.Contains(err.Error(), "changing state") {
				t.Fatalf("transition accepted: %v", err)
			}
			assertProfileApplyUntouched(t, a, s, before, generations)
		})
	}
}

func TestProfileApplyRejectsLifecycleChangesDuringValidation(t *testing.T) {
	for _, tc := range []struct {
		name          string
		before, after service.Status
	}{
		{name: "external stop", before: service.Status{State: "active", Active: true, PID: 100}, after: service.Status{State: "inactive"}},
		{name: "automatic restart pending", before: service.Status{State: "active", Active: true, PID: 100}, after: service.Status{State: "activating", SubState: "auto-restart"}},
		{name: "automatic restart completed", before: service.Status{State: "active", Active: true, PID: 100}, after: service.Status{State: "active", Active: true, PID: 101}},
		{name: "external start", before: service.Status{State: "inactive"}, after: service.Status{State: "active", Active: true, PID: 100}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, s := installedApp(t)
			addFixtureProfile(t, a, "test")
			svc := &profileLifecycleService{Services: s, status: tc.before}
			a.Service = svc
			a.Validate = func(context.Context, string, string, string) error {
				svc.status = tc.after
				return nil
			}
			_, before, err := a.load()
			testutil.NoError(t, err)
			generations := profileGenerationNames(t, a)
			if err := a.Apply(t.Context(), "test"); err == nil || !strings.Contains(err.Error(), "service changed") {
				t.Fatalf("stale service observation accepted: %v", err)
			}
			assertProfileApplyUntouched(t, a, s, before, generations)
		})
	}
}

func profileGenerationNames(t *testing.T, a *App) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(a.Home, "installation", "generations"))
	testutil.NoError(t, err)
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func assertProfileApplyUntouched(t *testing.T, a *App, s *fakeService, before string, generations []string) {
	t.Helper()
	_, after, err := a.load()
	if err != nil || after != before {
		t.Fatalf("rejected apply changed the active configuration: %s %v", after, err)
	}
	if len(s.actions) != 0 {
		t.Fatalf("rejected apply changed service lifecycle: %v", s.actions)
	}
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
	if current := profileGenerationNames(t, a); !slices.Equal(current, generations) {
		t.Fatalf("rejected apply changed the set of generations: %v => %v", generations, current)
	}
}

func TestProfileApplyJournalGuardsBothGenerations(t *testing.T) {
	a, s := installedApp(t)
	addFixtureProfile(t, a, "test")
	s.active = true
	_, old, err := a.load()
	testutil.NoError(t, err)
	oldGuard, err := a.generationGuard(old)
	testutil.NoError(t, err)
	checked := false
	onProfileReload(t, a, func() int {
		if checked {
			return http.StatusNoContent // allow rollback to restore the prior running generation
		}
		checked = true
		var journal pending
		if json.Unmarshal(read(t, filepath.Join(a.Home, "apply-pending.json")), &journal) != nil {
			t.Fatal("invalid profile apply journal")
		}
		newGuard, err := a.generationGuard(journal.New)
		if err != nil || journal.Old != old || journal.OldGuard != oldGuard || journal.NewGuard != newGuard || !journal.Active || !journal.HotReload || journal.Reloading == nil {
			t.Fatalf("profile apply did not guard its transaction: %+v %v", journal, err)
		}
		return http.StatusBadRequest
	})
	if err := a.Apply(t.Context(), "test"); err == nil || !checked {
		t.Fatalf("failed apply did not expose guarded recovery: %v", err)
	}
	_, restored, err := a.load()
	if err != nil || restored != old {
		t.Fatalf("guarded profile apply did not restore its old generation: %s %v", restored, err)
	}
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
}
