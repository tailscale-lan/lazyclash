package app

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bytes"
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
)

func TestRelocateProfilePersistsOrderWithoutChangingSelection(t *testing.T) {
	a, svc := installedApp(t)
	for _, id := range []string{"gamma", "alpha", "beta"} {
		addFixtureProfile(t, a, id)
	}
	testutil.NoError(t, a.Apply(t.Context(), "gamma"))
	before, err := a.Snapshot(t.Context())
	ids := testProfileIDs(t, a, "alpha", "beta", "gamma")
	slices.Sort(ids)
	if err != nil || !slices.Equal(before.Profiles, ids) {
		t.Fatalf("initial profile order = %v, error = %v", before.Profiles, err)
	}
	libraryBefore, _, err := a.library().Load()
	testutil.NoError(t, err)
	actionsBefore := len(svc.actions)
	alpha, beta, gamma := testProfileID(t, a, "alpha"), testProfileID(t, a, "beta"), testProfileID(t, a, "gamma")
	for _, move := range []struct {
		id, neighbor string
		after        bool
	}{
		{gamma, alpha, false},
		{alpha, beta, true},
		{alpha, beta, true}, // Retrying the same move keeps the saved order.
		{gamma, beta, false},
	} {
		testutil.NoError(t, a.RelocateProfile(t.Context(), move.id, move.neighbor, move.after))
	}
	after, err := a.Snapshot(t.Context())
	if err != nil || !slices.Equal(after.Profiles, []string{gamma, beta, alpha}) {
		t.Fatalf("saved profile order = %v, error = %v", after.Profiles, err)
	}
	if len(svc.actions) != actionsBefore || after.Generation != before.Generation || after.Applied != before.Applied {
		t.Fatalf("reorder changed runtime: generation %q, selection %q, actions %v", after.Generation, after.Applied, svc.actions)
	}
	libraryAfter, _, err := a.library().Load()
	if err != nil || !maps.Equal(libraryBefore.Profiles, libraryAfter.Profiles) {
		t.Fatalf("reorder changed profile metadata: %v", err)
	}
	listed, err := a.ListProfiles(t.Context())
	if err != nil || !slices.Equal(listed, after.ProfileDetails) {
		t.Fatalf("listing and snapshot disagree: %v", err)
	}
	for i, profile := range listed {
		if profile.ID != after.Profiles[i] {
			t.Fatalf("profile details out of order at %d: %q", i, profile.ID)
		}
	}
}

func TestRelocateProfileOrderFollowsImportsAndDeletes(t *testing.T) {
	a, _ := installedApp(t)
	for _, id := range []string{"a", "b", "c"} {
		addFixtureProfile(t, a, id)
	}
	testutil.NoError(t, a.RelocateProfile(t.Context(), testProfileID(t, a, "c"), testProfileID(t, a, "a"), false))
	oldA := testProfileID(t, a, "a")
	c, b := testProfileID(t, a, "c"), testProfileID(t, a, "b")
	// Guarantee we exercise an explicit saved order, even if the random
	// IDs happened to put C directly ahead of B by default.
	for _, after := range []bool{true, false} {
		testutil.NoError(t, a.RelocateProfile(t.Context(), c, b, after))
	}
	testutil.NoError(t, a.DeleteProfileWithReplacement(t.Context(), oldA, testProfileID(t, a, "b")))
	_, before, err := a.library().Load()
	testutil.NoError(t, err)
	if err := a.RelocateProfile(t.Context(), testProfileID(t, a, "b"), oldA, false); err == nil {
		t.Fatal("reorder accepted a deleted neighbor")
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := a.RelocateProfile(canceled, testProfileID(t, a, "b"), testProfileID(t, a, "c"), false); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled reorder returned %v", err)
	}
	_, after, err := a.library().Load()
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("reorder saved a change after failure: %v", err)
	}
	addFixtureProfile(t, a, "a")
	snapshot, err := a.Snapshot(t.Context())
	if err != nil || !slices.Equal(snapshot.Profiles, testProfileIDs(t, a, "c", "b", "a")) {
		t.Fatalf("profile order after importing a new subscription = %v, error = %v", snapshot.Profiles, err)
	}
}
