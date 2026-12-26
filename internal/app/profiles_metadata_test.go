package app

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProfileSnapshotProvidesSafeCardMetadata(t *testing.T) {
	a, _ := installedApp(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("rules: ['MATCH,DIRECT']\n"))
	}))
	defer server.Close()
	a.HTTP = server.Client()
	address, err := url.Parse(server.URL + "/private-path-token?token=private-query-token")
	testutil.NoError(t, err)
	address.User = url.UserPassword("private-user-token", "private-password-token")
	testutil.NoError(t, createTestProfile(t.Context(), a, ProfileDraft{Name: "remote", Address: address.String(), UserAgent: "private-agent-token"}))
	local := fixtureFile(t, "private-local-token.yaml", []byte("rules: ['MATCH,DIRECT']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "local", local))
	testutil.NoError(t, a.Apply(t.Context(), "remote"))
	testutil.NoError(t, editProfileOverrides(t, a, "remote", []byte("rules: ['DOMAIN,private-override-token.invalid,REJECT', 'MATCH,DIRECT']\n")))
	snapshot, err := a.Snapshot(t.Context())
	testutil.NoError(t, err)
	profiles, err := a.ListProfiles(t.Context())
	if err != nil || !reflect.DeepEqual(snapshot.ProfileDetails, profiles) {
		t.Fatal("snapshot and profile listing disagree", err)
	}
	if len(profiles) != 2 || len(profiles) != len(snapshot.Profiles) {
		t.Fatal("expected exactly the two saved profiles")
	}
	for i, profile := range profiles {
		if profile.ID != snapshot.Profiles[i] {
			t.Fatal("profile metadata does not preserve profile order")
		}
		if profile.Name == "remote" && (!profile.HasOverrides || profile.Pending || !profile.Validated || snapshot.ProfilePending) {
			t.Fatal("saved overrides should already be applied", profile)
		}
	}
	for _, profile := range profiles {
		switch profile.Name {
		case "remote":
			if profile.Kind != "remote" || profile.Origin != address.Hostname() {
				t.Fatal("remote card metadata is inaccurate", profile)
			}
		case "local":
			if profile.Kind != "local" || profile.Origin != "Local file" {
				t.Fatal("local card metadata is inaccurate", profile)
			}
		}
	}
	public, err := json.Marshal(snapshot)
	testutil.NoError(t, err)
	for _, secret := range []string{"private-path-token", "private-query-token", "private-user-token", "private-password-token", "private-agent-token", "private-local-token", "private-override-token", local, address.String()} {
		if strings.Contains(string(public), secret) {
			t.Fatal("card metadata exposed private source or override data")
		}
	}
}

func TestRefreshAllProfilesPreservesIndependentSuccessesAndReloadsOnlyTheCurrentProfile(t *testing.T) {
	a, svc := installedApp(t)
	type response struct {
		Content   string
		BadStatus int
	}
	var current atomic.Value
	current.Store(response{Content: "rules: ['MATCH,DIRECT']\n", BadStatus: http.StatusOK})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state := current.Load().(response)
		if r.URL.Path == "/bad-private-token" {
			w.WriteHeader(state.BadStatus)
		}
		_, _ = w.Write([]byte(state.Content))
	}))
	defer server.Close()
	a.HTTP = server.Client()
	testutil.NoError(t, addTestSubscription(t.Context(), a, "a-broken", server.URL+"/bad-private-token?token=query-private-token"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "z-updated", server.URL+"/good-private-token?token=query-private-token"))
	local := filepath.Join(t.TempDir(), "private-local-token.yaml")
	write(t, local, []byte(current.Load().(response).Content))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "local", local))
	testutil.NoError(t, a.Apply(t.Context(), "z-updated"))
	reloads := observeActiveRefresh(t, a, svc, server)
	before, _, err := a.library().Load()
	testutil.NoError(t, err)
	good := "rules: ['MATCH,REJECT']\n"
	current.Store(response{Content: good, BadStatus: http.StatusServiceUnavailable})
	write(t, local, []byte(good))
	summary, err := a.RefreshAllProfiles(t.Context())
	if summary.Updated != 2 || summary.Failed != 1 {
		t.Fatal("batch summary", summary)
	}
	if err == nil || !strings.Contains(err.Error(), "a-broken") || strings.Contains(err.Error(), "private-token") || strings.Contains(err.Error(), server.URL) {
		t.Fatal("batch failure omitted source identity or exposed its private address", err)
	}
	after, _, err := a.library().Load()
	testutil.NoError(t, err)
	if after.Profiles[fixtureProfileID(after, "a-broken")].Spec.Revision != before.Profiles[fixtureProfileID(before, "a-broken")].Spec.Revision {
		t.Fatal("batch refresh replaced a failed source")
	}
	if after.Profiles[fixtureProfileID(after, "local")].Spec.Revision != digest([]byte(good)) {
		t.Fatal("batch refresh did not reread the local file")
	}
	if after.Profiles[fixtureProfileID(after, "z-updated")].Spec.Revision != digest([]byte(good)) {
		t.Fatal("failure in an earlier source prevented an independent successful update")
	}
	if *reloads != 1 || !svc.active || len(svc.actions) != 0 {
		t.Fatal("batch should reload the selected profile once without restarting", *reloads, svc.actions)
	}
	info, err := a.ProfileDetails(t.Context(), "z-updated")
	if err != nil || info.Pending {
		t.Fatal("updated selected profile was not applied", err)
	}
}

func TestRefreshAllProfilesComparesStoredTimestampValues(t *testing.T) {
	a, _ := installedApp(t)
	addFixtureProfile(t, a, "first")
	addFixtureProfile(t, a, "second")
	lib, raw, err := a.library().Load()
	testutil.NoError(t, err)
	// A fixed offset outside the local zone can yield a different location
	// pointer every time a snapshot is decoded.
	for id, entry := range lib.Profiles {
		entry.UpdatedAt = entry.UpdatedAt.In(time.FixedZone("provider", 5*3600+15*60))
		lib.Profiles[id] = entry
	}
	testutil.NoError(t, a.library().Save(lib, raw))
	if summary, err := a.RefreshAllProfiles(t.Context()); err != nil || summary.Updated != 2 || summary.Failed != 0 {
		t.Fatalf("identical timestamps blocked a refresh: %+v, %v", summary, err)
	}
}

func TestRefreshAllProfilesStopsAfterCancellation(t *testing.T) {
	a, svc := installedApp(t)
	for _, name := range []string{"a-first", "z-last"} {
		path := filepath.Join(t.TempDir(), name+".yaml")
		write(t, path, []byte("rules: ['MATCH,DIRECT']\n"))
		testutil.NoError(t, addTestSubscription(t.Context(), a, name, path))
		write(t, path, []byte("rules: ['MATCH,REJECT']\n"))
	}
	index := filepath.Join(a.Home, "profiles.json")
	before := read(t, index)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	validations := 0
	a.Validate = func(context.Context, string, string, string) error {
		validations++
		cancel()
		return context.Canceled
	}
	if summary, err := a.RefreshAllProfiles(ctx); !errors.Is(err, context.Canceled) || summary != (ProfileRefreshSummary{}) {
		t.Fatal("a canceled validation must stop the batch without reporting a failed update", summary, err)
	}
	if validations != 1 || string(read(t, index)) != string(before) || len(svc.actions) != 0 {
		t.Fatal("cancelled batch continued refreshing or committed state")
	}
}

func TestRefreshAllProfilesRollsBackSourceWhenServiceReturnsCancellation(t *testing.T) {
	a, svc := installedApp(t)
	path := fixtureFile(t, "work.yaml", []byte("rules: ['MATCH,DIRECT']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "work", path))
	testutil.NoError(t, a.Apply(t.Context(), "work"))
	source := savedSourcePath(t, a, "work")
	original := read(t, source)
	_, generation, err := a.load()
	testutil.NoError(t, err)
	write(t, path, []byte("rules: ['MATCH,REJECT']\n"))
	svc.verifyErr = context.Canceled
	summary, err := a.RefreshAllProfiles(t.Context())
	if summary != (ProfileRefreshSummary{Failed: 1}) || !errors.Is(err, context.Canceled) {
		t.Fatalf("service cancellation during batch did not report the failed refresh: %+v %v", summary, err)
	}
	lib, _, err := a.library().Load()
	if err != nil || lib.Profiles[fixtureProfileID(lib, "work")].Spec.Revision != digest(original) || string(read(t, source)) != string(original) {
		t.Fatal("service cancellation replaced the previously accepted source", err)
	}
	if _, current, err := a.load(); err != nil || current != generation {
		t.Fatal("service cancellation replaced the active generation", err)
	}
}

func TestRefreshAllProfilesSkipsDeletedProfilesAndLeavesNoSourceRecords(t *testing.T) {
	a, _ := installedApp(t)
	var visibleRequests, deletedRequests atomic.Int64
	var content atomic.Value
	content.Store("rules: ['MATCH,DIRECT']\n")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/deleted" {
			deletedRequests.Add(1)
		} else {
			visibleRequests.Add(1)
		}
		_, _ = w.Write([]byte(content.Load().(string)))
	}))
	defer server.Close()
	a.HTTP = server.Client()
	for _, name := range []string{"visible", "deleted"} {
		testutil.NoError(t, addTestSubscription(t.Context(), a, name, server.URL+"/"+name))
	}
	testutil.NoError(t, a.DeleteProfileWithReplacement(t.Context(), testProfileID(t, a, "deleted"), ""))
	before, index, err := a.library().Load()
	testutil.NoError(t, err)
	if _, exists := before.Profiles[fixtureProfileID(before, "deleted")]; exists || strings.Contains(string(index), "\"subscriptions\"") || strings.Contains(string(index), server.URL+"/deleted") {
		t.Fatal("deleting a profile left its remembered address or an independent source record")
	}
	updated := "rules: ['MATCH,REJECT']\n"
	content.Store(updated)
	if _, err := a.RefreshAllProfiles(t.Context()); err != nil {
		t.Fatal("bulk profile update failed", err)
	}
	after, _, err := a.library().Load()
	if err != nil || len(after.Profiles) != 1 || after.Profiles[fixtureProfileID(after, "visible")].Spec.Revision != digest([]byte(updated)) || after.Profiles[fixtureProfileID(after, "visible")].Spec.Revision == before.Profiles[fixtureProfileID(before, "visible")].Spec.Revision {
		t.Fatal("bulk update did not publish only the remaining profile", err)
	}
	if visibleRequests.Load() != 2 || deletedRequests.Load() != 1 {
		t.Fatal("bulk update downloaded a deleted profile or downloaded a live profile twice", visibleRequests.Load(), deletedRequests.Load())
	}
}

func TestRefreshingUnselectedLocalProfileKeepsRuntimeUnchanged(t *testing.T) {
	a, svc := installedApp(t)
	addFixtureProfile(t, a, "current")
	local := fixtureFile(t, "profile.yaml", []byte("rules: ['MATCH,DIRECT']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "saved", local))
	beforeTree, err := installationTree(filepath.Join(a.Home, "installation"))
	testutil.NoError(t, err)
	updated := []byte("rules: ['MATCH,REJECT']\n")
	write(t, local, updated)
	testutil.NoError(t, a.Refresh(t.Context(), "saved"))
	lib, before, err := a.library().Load()
	if err != nil || lib.Profiles[fixtureProfileID(lib, "saved")].Spec.Revision != digest(updated) {
		t.Fatal("remembered profile was not refreshed", err)
	}
	for _, name := range []string{"default", "absent"} {
		if err := a.Refresh(t.Context(), name); err == nil {
			t.Fatal("internal or missing profile was accepted", name)
		}
	}
	_, after, err := a.library().Load()
	afterTree, treeErr := installationTree(filepath.Join(a.Home, "installation"))
	if err != nil || treeErr != nil || string(before) != string(after) || !maps.Equal(beforeTree, afterTree) || len(svc.actions) != 0 {
		t.Fatal("refresh or rejected operations affected runtime or saved data", err, treeErr)
	}
}
