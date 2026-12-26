package app

import (
	"bytes"
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestProfileOverrideReportsManagedAccessAndPreservesPolicy(t *testing.T) {
	a, svc := installedApp(t)
	ctx := t.Context()
	addFixtureProfile(t, a, "active")
	addFixtureProfile(t, a, "other")
	before, generation, err := a.load()
	if err != nil || before.Applied != testProfileID(t, a, "active") {
		t.Fatal("expected first profile to be selected", err)
	}
	raw := []byte("lan-allowed-ips: []\nlan-disallowed-ips: [192.0.2.0/24]\nskip-auth-prefixes: [192.0.2.7]\n")
	for _, id := range []string{"active", "other"} {
		testutil.NoError(t, editProfileOverrides(t, a, id, raw))
		doc, err := a.GetProfileDocument(ctx, testProfileID(t, a, id), ProfileOverrides)
		if err != nil || !bytes.Equal(doc.Bytes, raw) {
			t.Fatal("override text was lost", err)
		}
		draft, err := a.GetProfileCustomization(ctx, testProfileID(t, a, id))
		if err != nil || draft.BuildError != nil || !slices.Equal(draft.View.Managed, []string{"lan-allowed-ips", "lan-disallowed-ips", "skip-auth-prefixes"}) {
			t.Fatal("preview did not surface managed access fields", err, draft.BuildError, draft.View.Managed)
		}
	}
	if m, current, err := a.load(); err != nil || current == generation || m.SHA != before.SHA || len(svc.actions) != 0 {
		t.Fatal("masked edits should pin the recipe without touching service", err)
	}
	draft, err := a.GetProfileCustomization(ctx, testProfileID(t, a, "active"))
	testutil.NoError(t, err)
	draft.Edits.Rules.Prepend = []string{"DOMAIN,example.org,DIRECT"}
	if _, err := a.SaveProfileCustomization(ctx, draft); err != nil {
		t.Fatal("unrelated rules could not be saved", err)
	}
	settings, err := a.GetRuntimeSettings(ctx)
	if err != nil || settings.AccessRules != (mihomo.AccessRules{LANAllowedIPs: mihomo.DefaultLANAllowedIPs}) {
		t.Fatal("saved override changed instance access policy", err)
	}
}
