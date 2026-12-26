package app

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bytes"
	"encoding/json"
	"net/http"
	"path/filepath"
	"reflect"
	"testing"
)

func TestGlobalOverrideAppliesToBuiltinFromFreshInstallAndRetainsDisabledContent(t *testing.T) {
	a, _ := testApp(t)
	ctx := t.Context()
	global := []byte("dns:\n  enable: false\n  ipv6: true\n  nameserver: [223.5.5.5]\n")
	testutil.NoError(t, editProfileOverrides(t, a, "", global))
	testutil.NoError(t, installTestCore(ctx, a, ""))
	assertProfileLayerDNS(t, a, "223.5.5.5", true)
	m, _, err := a.load()
	if err != nil || m.Applied != "default" || m.Build == nil || m.Build.Recipe != nil || m.Build.GlobalOverride != string(global) {
		t.Fatal("global override did not pin a built-in runtime", err)
	}
	testutil.NoError(t, a.SetProfileOverrideEnabled(ctx, "", false))
	globalDoc, err := a.GetProfileDocument(ctx, "", ProfileOverrides)
	if err != nil || globalDoc.OverrideEnabled || !bytes.Equal(globalDoc.Bytes, global) {
		t.Fatal("disabled global document did not retain the saved text and its status", err)
	}
	if got, err := a.ReadRuntimeConfig(ctx); err != nil || len(got) == 0 || bytes.Contains(got, []byte("223.5.5.5")) {
		t.Fatal("built-in runtime preview was lost or still uses the disabled global override", err)
	}
	testutil.NoError(t, a.SetProfileOverrideEnabled(ctx, "", true))
	assertProfileLayerDNS(t, a, "223.5.5.5", true)
	testutil.NoError(t, editProfileOverrides(t, a, "", nil))
	globalDoc, err = a.GetProfileDocument(ctx, "", ProfileOverrides)
	if err != nil || globalDoc.OverrideEnabled || len(globalDoc.Bytes) != 0 {
		t.Fatal("global override was not deleted", err)
	}
}

func TestDNSPolicyReorderingReloadsButReformattingDoesNot(t *testing.T) {
	a, svc := installedApp(t)
	testutil.NoError(t, editProfileOverrides(t, a, "", []byte("dns: {nameserver-policy: {z.example: 192.0.2.1, a.example: 192.0.2.2}}")))
	svc.active = true
	reloads := 0
	onProfileReload(t, a, func() int {
		reloads++
		return http.StatusNoContent
	})
	formatted := []byte("dns:\n  nameserver-policy:\n    z.example: '192.0.2.1' # first\n    a.example: 192.0.2.2\n")
	if err := editProfileOverrides(t, a, "", formatted); err != nil || reloads != 0 {
		t.Fatalf("format-only change: reloads=%d, err=%v", reloads, err)
	}
	reversed := []byte("dns: {nameserver-policy: {a.example: 192.0.2.2, z.example: 192.0.2.1}}")
	if err := editProfileOverrides(t, a, "", reversed); err != nil || reloads != 1 || len(svc.actions) != 0 {
		t.Fatalf("policy order change: reloads=%d, actions=%v, err=%v", reloads, svc.actions, err)
	}
}

func TestBuiltinProfileCannotBeCustomized(t *testing.T) {
	a, _ := testApp(t)
	ctx := t.Context()
	global := []byte("rules: ['MATCH,DIRECT']\n")
	testutil.NoError(t, editProfileOverrides(t, a, "", global))
	for _, id := range []string{"", "default"} {
		_, err := a.GetProfileCustomization(ctx, id)
		customRulesDiagnostic(t, err, "diagnostic.profile.missing")
	}
	_, err := a.GetProfileDocument(ctx, "default", ProfileOverrides)
	customRulesDiagnostic(t, err, "diagnostic.profile.missing")
	err = a.SetProfileOverrideEnabled(ctx, "default", true)
	customRulesDiagnostic(t, err, "diagnostic.profile.missing")
	err = a.SaveProfileDocument(ctx, ProfileDocument{ID: "default", Kind: ProfileOverrides}, global)
	customRulesDiagnostic(t, err, "diagnostic.profile.missing")
	draft := ProfileCustomization{ProfileID: "default", Token: "forged"}
	draft.Edits.Rules.Prepend = []string{"DOMAIN,custom.invalid,REJECT"}
	_, err = a.PreviewProfileCustomization(ctx, draft)
	customRulesDiagnostic(t, err, "diagnostic.profile.missing")
	_, err = a.SaveProfileCustomization(ctx, draft)
	customRulesDiagnostic(t, err, "diagnostic.profile.missing")
	_, raw, err := a.library().Load()
	var stored map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &stored) != nil || len(stored["default"]) != 0 {
		t.Fatal("removed scope was persisted", err)
	}
	if doc, err := a.GetProfileDocument(ctx, "", ProfileOverrides); err != nil || !doc.OverrideEnabled || !bytes.Equal(doc.Bytes, global) {
		t.Fatal("rejecting built-in edits changed the global override", err)
	}
}

func assertProfileLayerDNS(t *testing.T, a *App, nameserver string, ipv6 bool) {
	t.Helper()
	dns := generatedDocument(t, a)["dns"].(map[string]any)
	if !reflect.DeepEqual(dns["nameserver"], []any{nameserver}) || (dns["ipv6"] == true) != ipv6 {
		t.Fatalf("unexpected effective DNS: %v", dns)
	}
}

func TestGlobalOverrideAppliesToPinnedSourceAndRollsBackOnReload(t *testing.T) {
	a, svc := installedApp(t)
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "source.yaml")
	original := []byte("rules: ['MATCH,DIRECT']\n")
	pending := []byte("rules: ['MATCH,REJECT']\n")
	write(t, path, original)
	testutil.NoError(t, addTestSubscription(ctx, a, "saved", path))
	// Publish a test-only pending catalog revision without switching the
	// running generation. Ordinary failed refresh now rolls both back.
	lib, oldIndex, err := a.library().Load()
	testutil.NoError(t, err)
	id := testProfileID(t, a, "saved")
	entry := lib.Profiles[id]
	entry.Spec.Revision, entry.Spec.Source = digest(pending), string(pending)
	lib.Profiles[id] = entry
	testutil.NoError(t, a.library().Save(lib, oldIndex))
	before, target, err := a.load()
	if err != nil || before.Build.Recipe.Revision != digest(original) {
		t.Fatal("refresh changed the applied revision", err)
	}
	_, oldIndex, err = a.library().Load()
	testutil.NoError(t, err)
	doc, err := a.GetProfileDocument(ctx, "", ProfileOverrides)
	testutil.NoError(t, err)
	svc.active = true
	puts := 0
	onProfileReload(t, a, func() int {
		puts++
		if puts == 1 {
			return http.StatusBadRequest
		}
		return http.StatusNoContent
	})
	raw := []byte("dns: {enable: false, nameserver: [223.5.5.5]}\n")
	if err := a.SaveProfileDocument(ctx, doc, raw); err == nil {
		t.Fatal("rejected global reload reported success")
	}
	_, index, err := a.library().Load()
	if err != nil || !bytes.Equal(index, oldIndex) {
		t.Fatal("rejected global reload changed library", err)
	}
	if m, got, err := a.load(); err != nil || got != target || m.SHA != before.SHA || puts != 2 {
		t.Fatal("rejected global reload changed runtime or failed to restore it", err)
	}
	if err := a.SaveProfileDocument(ctx, doc, raw); err != nil {
		t.Fatal("could not retry the same global edit after successful rollback", err)
	}
	m, _, err := a.load()
	if err != nil || m.Build.GlobalOverride != string(raw) || m.Build.Recipe.Revision != digest(original) || puts != 3 || len(svc.actions) != 0 {
		t.Fatal("global override applied pending source or restarted the core", err)
	}
	draft, err := a.GetProfileCustomization(ctx, testProfileID(t, a, "saved"))
	if err != nil || !draft.Pending || !bytes.Equal(draft.Source, pending) {
		t.Fatal("global edit removed pending subscription", err)
	}
	assertProfileLayerDNS(t, a, "223.5.5.5", false)
	testutil.NoError(t, a.DeactivateProfile(ctx, testProfileID(t, a, "saved")))
	assertProfileLayerDNS(t, a, "223.5.5.5", false)
}

func TestGlobalOverridePreflightsInactiveRecipes(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	addFixtureProfile(t, a, "active")
	path := filepath.Join(t.TempDir(), "inactive.yaml")
	raw := []byte("proxies: [{name: NODE, type: direct}]\nproxy-groups: [{name: GROUP, type: select, proxies: [NODE]}]\nrules: ['MATCH,GROUP']\n")
	write(t, path, raw)
	testutil.NoError(t, addTestSubscription(ctx, a, "inactive", path))
	_, before, _ := a.library().Load()
	if err := editProfileOverrides(t, a, "", []byte("proxies: []\n")); err == nil {
		t.Fatal("global override invalidated a saved inactive profile")
	}
	if _, after, err := a.library().Load(); err != nil || !bytes.Equal(after, before) {
		t.Fatal("rejected global override changed library", err)
	}
}

func TestGlobalOverridePreflightsBuiltinWhenSubscriptionIsSelected(t *testing.T) {
	a, _, _ := customRulesApp(t, true)
	_, before, err := a.library().Load()
	testutil.NoError(t, err)
	err = editProfileOverrides(t, a, "", []byte("rules: ['MATCH,ROUTE']\n"))
	customRulesDiagnostic(t, err, "diagnostic.profile.globalBuild")
	if _, after, err := a.library().Load(); err != nil || !bytes.Equal(after, before) {
		t.Fatal("global override requiring a subscription group changed the library", err)
	}
}

func TestProfileCustomizationReappliesIncrementalRulesToRefreshedSource(t *testing.T) {
	a, _, path := customRulesApp(t, true)
	ctx := t.Context()
	draft, err := a.GetProfileCustomization(ctx, testProfileID(t, a, "saved"))
	testutil.NoError(t, err)
	draft.Edits.Rules.Prepend = []string{"DOMAIN,office.invalid,DIRECT"}
	draft.Edits.Rules.Remove = []string{"MATCH,ROUTE"}
	if _, err = a.SaveProfileCustomization(ctx, draft); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		rules string
		want  []any
	}{
		{"['DOMAIN,new.invalid,ROUTE', 'MATCH,ROUTE']", []any{"DOMAIN,office.invalid,DIRECT", "DOMAIN,new.invalid,ROUTE"}},
		{"['DOMAIN,new.invalid,ROUTE', 'MATCH,DIRECT']", []any{"DOMAIN,office.invalid,DIRECT", "DOMAIN,new.invalid,ROUTE", "MATCH,DIRECT"}},
	} {
		raw := []byte("proxy-groups: [{name: ROUTE, type: select, proxies: [DIRECT, REJECT]}]\nrules: " + item.rules + "\n")
		write(t, path, raw)
		testutil.NoError(t, a.Refresh(ctx, "saved"))
		if got := generatedDocument(t, a)["rules"]; !reflect.DeepEqual(got, item.want) {
			t.Fatalf("rules = %v, want %v", got, item.want)
		}
		fresh, err := a.GetProfileCustomization(ctx, testProfileID(t, a, "saved"))
		if err != nil || len(fresh.Edits.Rules.Remove) != 1 || len(fresh.View.Notices) != 0 || !bytes.Equal(fresh.Source, raw) {
			t.Fatal("refresh lost source bytes, edit intent or diagnostics", err)
		}
		info, err := a.ProfileDetails(ctx, "saved")
		if err != nil || info.EditNotices != 0 {
			t.Fatal("refresh did not expose the notice on the subscription", err, info.EditNotices)
		}
		snapshot, err := a.Snapshot(ctx)
		if err != nil || snapshot.ProfileEditNotices != info.EditNotices {
			t.Fatal("applied notice count disagrees with active profile", err)
		}
	}
}
