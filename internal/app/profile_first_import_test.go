package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestFirstImportSelectsValidatedCandidateAndPreservesServiceState(t *testing.T) {
	for _, state := range []string{"stopped", "running"} {
		t.Run(state, func(t *testing.T) {
			a, svc := installedApp(t)
			reloads := observeActiveRefresh(t, a, svc, nil)
			svc.active = state == "running"
			initial, err := a.Service.Inspect(t.Context())
			testutil.NoError(t, err)
			source := fixtureFile(t, "first.yaml", []byte("rules: ['MATCH,REJECT']"))
			validations := 0
			a.Validate = func(ctx context.Context, _, _, _ string) error {
				validations++
				return ctx.Err()
			}

			got, err := a.ImportProfile(t.Context(), ProfileDraft{Name: "First", Address: source})
			if err != nil || got != (ProfileImportResult{ID: testProfileID(t, a, "First"), Name: "First", Selected: true}) {
				t.Fatalf("first import = %+v, %v", got, err)
			}
			m, target, err := a.load()
			if err != nil || m.Applied != got.ID || m.Build == nil || m.Build.Profile != got.ID || validations != 1 {
				t.Fatalf("first import deployed %q, build %+v, validations %d: %v", m.Applied, m.Build, validations, err)
			}
			wantReloads := 0
			if initial.Active {
				wantReloads = 1
			}
			afterImport, err := a.Service.Inspect(t.Context())
			if err != nil || *reloads != wantReloads || len(svc.actions) != 0 || afterImport.Active != initial.Active || afterImport.PID != initial.PID {
				t.Fatalf("service status=%+v, reloads=%d, actions=%v: %v", afterImport, *reloads, svc.actions, err)
			}

			got, err = a.ImportProfile(t.Context(), ProfileDraft{Name: "Second", Address: source})
			if err != nil || got != (ProfileImportResult{ID: testProfileID(t, a, "Second"), Name: "Second"}) {
				t.Fatalf("subsequent import = %+v, %v", got, err)
			}
			_, after, err := a.load()
			if err != nil || after != target || validations != 2 || *reloads != wantReloads || len(svc.actions) != 0 {
				t.Fatalf("subsequent import changed deployment: %q, %v, %v", after, svc.actions, err)
			}
		})
	}
}

func TestSaveProfilePublishesBeforeCoreValidationAndKeepsRejectedSnapshot(t *testing.T) {
	a, _ := installedApp(t)
	path := fixtureFile(t, "first.yaml", []byte("rules: ['MATCH,REJECT']"))
	validations := 0
	a.Validate = func(context.Context, string, string, string) error {
		validations++
		return errors.New("core rejected the profile")
	}
	first, err := a.SaveProfile(t.Context(), ProfileDraft{Name: "First", Address: path})
	if err != nil || !first.AutoActivate || first.Validated || first.Kind != "local" || first.Name != "First" || validations != 0 {
		t.Fatalf("save returned %+v, validations=%d, err=%v", first, validations, err)
	}
	if info, err := a.ProfileDetails(t.Context(), first.ID); err != nil || info != first.ProfileInfo {
		t.Fatal("saved card unavailable before activation", err)
	}
	second, err := a.SaveProfile(t.Context(), ProfileDraft{Name: "Second", Address: path})
	if err != nil || second.AutoActivate || validations != 0 {
		t.Fatal("second save claimed first activation or ran validation", err)
	}
	testutil.NoError(t, os.Remove(path))
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := a.CompleteProfileImport(cancelled, first); !errors.Is(err, context.Canceled) || validations != 0 {
		t.Fatalf("cancelled activation called the engine: %v", err)
	}
	err = a.CompleteProfileImport(t.Context(), first)
	if err == nil || !strings.Contains(err.Error(), "core rejected the profile") || validations != 1 {
		t.Fatalf("validation error=%v validations=%d", err, validations)
	}
	failed, err := a.ProfileDetails(t.Context(), first.ID)
	if err != nil || failed.ValidationFailure.Code == "" || failed.Validated {
		t.Fatal("missing failed check", err)
	}
	failed.ValidationFailure = first.ValidationFailure
	if failed != first.ProfileInfo {
		t.Fatal("failed validation changed the saved snapshot or metadata")
	}
	if m, _, err := a.load(); err != nil || m.Applied != "default" {
		t.Fatalf("rejected profile changed selection: %s %v", m.Applied, err)
	}
	a.Validate = func(context.Context, string, string, string) error { return nil }
	if err := a.Apply(t.Context(), first.ID); err != nil {
		t.Fatal("could not use saved snapshot", err)
	}
}

func TestCompleteProfileImportRejectsSupersededSave(t *testing.T) {
	for _, change := range []string{"selection", "selected then deactivated", "edit", "delete and recreate", "reinstall"} {
		t.Run(change, func(t *testing.T) {
			a, _ := installedApp(t)
			ctx := t.Context()
			path := fixtureFile(t, "first.yaml", []byte("rules: ['MATCH,DIRECT']"))
			draft := ProfileDraft{Name: "First", Address: path}
			saved, err := a.SaveProfile(ctx, draft)
			if err != nil || !saved.AutoActivate {
				t.Fatal(err)
			}
			switch change {
			case "selection", "selected then deactivated":
				addFixtureProfile(t, a, "other")
				testutil.NoError(t, a.Apply(ctx, "other"))
				if change == "selected then deactivated" {
					testutil.NoError(t, a.DeactivateProfile(ctx, testProfileID(t, a, "other")))
				}
			case "edit":
				testutil.NoError(t, setTestProfileDescription(ctx, a, saved.ID, "updated"))
			case "delete and recreate":
				testutil.NoError(t, a.DeleteProfileWithReplacement(ctx, saved.ID, ""))
				if replacement, err := a.SaveProfile(ctx, draft); err != nil || replacement.ID == saved.ID || replacement.Name != draft.Name {
					t.Fatal("reimport did not receive a fresh ID under the same name", err)
				}
			case "reinstall":
				testutil.NoError(t, a.RemoveCore(ctx))
				testutil.NoError(t, installTestCore(ctx, a, ""))
			}
			_, before, err := a.load()
			testutil.NoError(t, err)
			a.Validate = func(context.Context, string, string, string) error {
				t.Fatal("stale activation ran the validator")
				return nil
			}
			err = a.CompleteProfileImport(ctx, saved)
			var cause *diag.Error
			if !errors.As(errors.Unwrap(err), &cause) || cause.Code != "diagnostic.profile.activationChanged" {
				t.Fatalf("expected stale activation, got %v", err)
			}
			if _, after, err := a.load(); err != nil || before != after {
				t.Fatal("stale activation published a generation", err)
			}
		})
	}
}

func TestAdditionalImportValidatesOnlyItsSavedRevisionAcrossSelectionChanges(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	addFixtureProfile(t, a, "current")
	path := fixtureFile(t, "extra.yaml", []byte("rules: ['MATCH,REJECT']"))
	saved, err := a.SaveProfile(ctx, ProfileDraft{Name: "extra", Address: path})
	if err != nil || saved.AutoActivate {
		t.Fatal("save an additional profile", err)
	}
	testutil.NoError(t, a.DeactivateProfile(ctx, testProfileID(t, a, "current")))
	testutil.NoError(t, setTestProfileDescription(ctx, a, saved.ID, "new description"))
	testutil.NoError(t, a.CompleteProfileImport(ctx, saved))
	if info, err := a.ProfileDetails(ctx, saved.ID); err != nil || !info.Validated || info.Description != "new description" {
		t.Fatalf("check after metadata edit: %+v, %v", info, err)
	}
	if m, _, err := a.load(); err != nil || m.Applied != "default" {
		t.Fatalf("inactive validation changed selection: %v, %v", m.Applied, err)
	}
	write(t, path, []byte("rules: ['MATCH,DIRECT']"))
	testutil.NoError(t, a.Refresh(ctx, saved.ID))
	a.Validate = func(context.Context, string, string, string) error {
		t.Fatal("stale completion validated a different revision")
		return nil
	}
	var cause *diag.Error
	if err := a.CompleteProfileImport(ctx, saved); !errors.As(err, &cause) || cause.Code != "diagnostic.profile.activationChanged" {
		t.Fatalf("stale import result: %v", err)
	}
}

func TestFirstImportSelectsAgainOnlyAfterLibraryIsEmpty(t *testing.T) {
	a, svc := installedApp(t)
	source := fixtureFile(t, "profile.yaml", []byte("rules: ["))
	importNamed := func(name string) (ProfileImportResult, error) {
		return a.ImportProfile(t.Context(), ProfileDraft{Name: name, Address: source})
	}
	if got, err := importNamed("First"); err == nil || got != (ProfileImportResult{}) {
		t.Fatalf("invalid import = %+v, %v", got, err)
	}
	write(t, source, []byte("rules: ['MATCH,DIRECT']"))
	if got, err := importNamed("First"); err != nil || !got.Selected {
		t.Fatalf("first valid import = %+v, %v", got, err)
	}
	testutil.NoError(t, a.DeactivateProfile(t.Context(), testProfileID(t, a, "First")))
	if got, err := importNamed("Second"); err != nil || got.Selected {
		t.Fatalf("import after deactivation = %+v, %v", got, err)
	}
	for _, name := range []string{"First", "Second"} {
		testutil.NoError(t, a.DeleteProfileWithReplacement(t.Context(), testProfileID(t, a, name), ""))
	}
	if got, err := importNamed("Third"); err != nil || !got.Selected {
		t.Fatalf("import after emptying library = %+v, %v", got, err)
	}
	m, _, err := a.load()
	if err != nil || m.Applied != testProfileID(t, a, "Third") || svc.active || len(svc.actions) != 0 {
		t.Fatalf("import after emptying library: selected=%q active=%v actions=%v err=%v", m.Applied, svc.active, svc.actions, err)
	}
}

func TestFirstImportRestartsForChangedGeoData(t *testing.T) {
	a, svc := installedApp(t)
	reloads := observeActiveRefresh(t, a, svc, nil)
	_, _, liveData := a.paths()
	write(t, filepath.Join(liveData, "GeoSite.dat"), []byte("previous GEO data"))
	a.Validate = func(_ context.Context, _, _, data string) error {
		assertMissing(t, filepath.Join(data, "GeoSite.dat"))
		write(t, filepath.Join(data, "GeoSite.dat"), []byte("new GEO data"))
		return nil
	}
	source := fixtureFile(t, "geo.yaml", []byte("geox-url: {geosite: https://example.invalid/custom.dat}\nrules: ['MATCH,DIRECT']"))
	got, err := a.ImportProfile(t.Context(), ProfileDraft{Address: source})
	if err != nil || !got.Selected || *reloads != 0 || !slices.Equal(svc.actions, []string{"stop", "restart"}) || !svc.active {
		t.Fatalf("GEO switch: result=%+v, reloads=%d, actions=%v, active=%v, err=%v", got, *reloads, svc.actions, svc.active, err)
	}
	if string(read(t, filepath.Join(liveData, "GeoSite.dat"))) != "new GEO data" {
		t.Fatal("first selection did not publish the validated GEO data")
	}
}

func TestFirstImportReturnsSavedNameWhenSelectionFails(t *testing.T) {
	a, svc := installedApp(t)
	observeActiveRefresh(t, a, svc, nil)
	source := fixtureFile(t, "My Profile.yaml", []byte("rules: ['MATCH,REJECT']"))
	_, previous, err := a.load()
	testutil.NoError(t, err)
	var loaded []string
	baseTransport := a.HTTP.Transport
	a.HTTP.Transport = fixtureTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodPut && req.URL.Path == "/configs" {
			m, _, err := a.load()
			testutil.NoError(t, err)
			loaded = append(loaded, m.Applied)
			if len(loaded) == 1 {
				resp := proxyTestResponse(req, "")
				resp.StatusCode = http.StatusBadRequest
				return resp, nil
			}
		}
		return baseTransport.RoundTrip(req)
	})
	got, err := a.ImportProfile(t.Context(), ProfileDraft{Address: source})
	var detail *diag.Error
	if !errors.As(err, &detail) ||
		detail.Code != "diagnostic.profile.firstImportNotApplied" || !strings.Contains(err.Error(), "HTTP 400") {
		t.Fatalf("partially completed import = %+v, %v", got, err)
	}
	m, target, err := a.load()
	if err != nil || target != previous || m.Applied != "default" {
		t.Fatalf("previous configuration was not restored: %q %q, %v", target, m.Applied, err)
	}
	lib, _, err := a.library().Load()
	if err != nil || len(lib.Profiles) != 1 {
		t.Fatalf("expected one saved subscription: %+v, %v", lib.Profiles, err)
	}
	p := namedProfile(t, a, "My Profile")
	if got != (ProfileImportResult{ID: p.ID, Name: p.Name}) {
		t.Fatalf("partial import did not identify saved profile: %+v", got)
	}
	if !p.Validated {
		t.Fatal("saved profile lost its validation")
	}
	if !slices.Equal(loaded, []string{p.ID, "default"}) || len(svc.actions) != 0 {
		t.Fatalf("expected candidate and rollback reloads, got %v; actions %v", loaded, svc.actions)
	}
	testutil.NoError(t, os.Remove(source))
	if err := a.Apply(t.Context(), p.ID); err != nil {
		t.Fatalf("selecting saved snapshot with unavailable source failed: %v", err)
	}
}

func TestFirstImportDiscardsResponseAfterReinstall(t *testing.T) {
	a, svc := installedApp(t)
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		if err := a.RemoveCore(ctx); err != nil {
			t.Fatalf("remove during download: %v", err)
		}
		if err := installTestCore(ctx, a, ""); err != nil {
			t.Fatalf("reinstall during download: %v", err)
		}
		return proxyTestResponse(r, "rules: ['MATCH,REJECT']"), nil
	})}
	got, err := a.ImportProfile(t.Context(), ProfileDraft{Name: "delayed", Address: "http://fixture.invalid/source"})
	if err == nil || got != (ProfileImportResult{}) {
		t.Fatalf("response applied to replacement installation: %+v %v", got, err)
	}
	lib, index, err := a.library().Load()
	if err != nil || index != nil || len(lib.Profiles) != 0 || svc.active {
		t.Fatalf("unexpected imported profile or running service: %v", err)
	}
	addFixtureProfile(t, a, "fresh")
	m, _, err := a.load()
	if err != nil || m.Applied != testProfileID(t, a, "fresh") {
		t.Fatalf("replacement lost first import selection: %s %v", m.Applied, err)
	}
}
