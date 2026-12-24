package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/testutil"
	"gopkg.in/yaml.v3"
)

const customRulesSource = "proxy-groups: [{name: ROUTE, type: select, proxies: [DIRECT, REJECT]}]\nrules: ['MATCH,ROUTE']\n"

func saveTestPrependRules(t *testing.T, a *App, id string, rules ...string) error {
	t.Helper()
	draft, err := a.GetProfileCustomization(t.Context(), testProfileID(t, a, id))
	testutil.NoError(t, err)
	draft.Edits.Rules.Prepend = rules
	_, err = a.SaveProfileCustomization(t.Context(), draft)
	return err
}

func customRulesApp(t *testing.T, installed bool) (*App, *fakeService, string) {
	t.Helper()
	var a *App
	var svc *fakeService
	if installed {
		a, svc = installedApp(t)
		// These tests compare the exact rules of a subscription and its edits.
		testutil.NoError(t, a.SetCoreSetting(t.Context(), "bypass-china", "off"))
	} else {
		a, svc = testApp(t)
	}
	path := filepath.Join(t.TempDir(), "profile.yaml")
	write(t, path, []byte(customRulesSource))
	if !installed {
		seedUnvalidatedProfile(t, a, "saved", path, []byte(customRulesSource))
	} else if err := addTestSubscription(t.Context(), a, "saved", path); err != nil {
		t.Fatal(err)
	}
	return a, svc, path
}

func customRulesDiagnostic(t *testing.T, err error, code string) {
	t.Helper()
	var detail *diag.Error
	if !errors.As(err, &detail) || detail.Code != code {
		t.Fatalf("expected diagnostic %s, got %v", code, err)
	}
}

func TestCustomRulesSaveLoadsOrderedRulesOnceWithoutRestart(t *testing.T) {
	a, svc, _ := customRulesApp(t, true)
	testutil.NoError(t, a.Apply(t.Context(), "saved"))
	reloads := observeActiveRefresh(t, a, svc, nil)
	draft, err := a.GetProfileCustomization(t.Context(), "")
	testutil.NoError(t, err)
	draft.Edits.Rules.Prepend = []string{"DOMAIN,z.invalid,ROUTE", "DOMAIN,a.invalid,DIRECT", "DOMAIN,z.invalid,ROUTE"}
	saved, err := a.SaveProfileCustomization(t.Context(), draft)
	if err != nil || !saved.Reloaded || saved.Pending || !saved.Validated || !saved.Applied || saved.Token == draft.Token || *reloads != 1 || len(svc.actions) > 0 {
		t.Fatal("saving selected rules did not hot load", err)
	}
	expected := []any{"DOMAIN,z.invalid,ROUTE", "DOMAIN,a.invalid,DIRECT", "DOMAIN,z.invalid,ROUTE", "MATCH,ROUTE"}
	if got := generatedDocument(t, a)["rules"]; !reflect.DeepEqual(got, expected) {
		t.Fatal("saved rule order lost", got)
	}
	if unchanged, err := a.SaveProfileCustomization(t.Context(), saved); err != nil || unchanged.Reloaded || *reloads != 1 {
		t.Fatal("repeated save reloaded or reported a reload", err)
	}
	// Store a new edit that targets an absent source rule. It changes the
	// saved recipe without changing the effective YAML used by Mihomo.
	saved.Edits.Rules.Remove = []string{"DOMAIN,absent.invalid,DIRECT"}
	recorded, err := a.SaveProfileCustomization(t.Context(), saved)
	if err != nil || recorded.Reloaded || *reloads != 1 || !reflect.DeepEqual(recorded.Edits.Rules.Remove, saved.Edits.Rules.Remove) {
		t.Fatal("saving an unchanged effective config should persist edits without reporting a reload", err)
	}
}

func TestCustomRulesPreserveOtherOverridesAndRefreshWithoutLosingEdits(t *testing.T) {
	a, _, path := customRulesApp(t, true)
	raw := []byte("log-level: info\nnative-extension: {nested: [{name: kept, values: [1, true, text]}]}\n")
	testutil.NoError(t, editProfileOverrides(t, a, "saved", raw))
	draft, err := a.GetProfileCustomization(t.Context(), testProfileID(t, a, "saved"))
	testutil.NoError(t, err)
	draft.Edits.Rules.Prepend = []string{"DOMAIN,custom.invalid,ROUTE"}
	draft, err = a.SaveProfileCustomization(t.Context(), draft)
	testutil.NoError(t, err)
	lib, _, err := a.library().Load()
	testutil.NoError(t, err)
	var before, after map[string]any
	testutil.NoError(t, yaml.Unmarshal(raw, &before))
	testutil.NoError(t, yaml.Unmarshal([]byte(lib.Profiles[fixtureProfileID(lib, "saved")].Spec.Overrides), &after))
	if !reflect.DeepEqual(before, after) {
		t.Fatal("custom editor changed another override")
	}
	write(t, path, []byte("rules: ['DOMAIN,new-upstream.invalid,DIRECT', 'MATCH,ROUTE']\nproxy-groups: [{name: ROUTE, type: select, proxies: [DIRECT, REJECT]}]\n"))
	testutil.NoError(t, a.Refresh(t.Context(), "saved"))
	fresh, err := a.GetProfileCustomization(t.Context(), testProfileID(t, a, "saved"))
	if err != nil || !reflect.DeepEqual(fresh.Edits.Rules.Prepend, draft.Edits.Rules.Prepend) || fresh.Token == draft.Token {
		t.Fatal("refresh lost custom rules or did not invalidate the old editor token", err)
	}
	index := filepath.Join(a.Home, "profiles.json")
	saved := read(t, index)
	_, err = a.SaveProfileCustomization(t.Context(), draft)
	customRulesDiagnostic(t, err, "diagnostic.profile.customizationConflict")
	if !bytes.Equal(saved, read(t, index)) {
		t.Fatal("stale editor replaced refreshed subscription data")
	}
	// Clearing the structured entries preserves the YAML document.
	fresh.Edits.Rules.Prepend = nil
	if _, err := a.SaveProfileCustomization(t.Context(), fresh); err != nil {
		t.Fatal(err)
	}
	lib, _, err = a.library().Load()
	testutil.NoError(t, err)
	after = nil
	if err := yaml.Unmarshal([]byte(lib.Profiles[fixtureProfileID(lib, "saved")].Spec.Overrides), &after); err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("clearing rules lost unrelated overrides", err)
	}
}

func TestCustomRulesRejectConflictingProfileEditsAndDeletedProfiles(t *testing.T) {
	for _, mutation := range []string{"overrides", "profile-id", "empty-token", "forged-token", "deleted"} {
		t.Run(mutation, func(t *testing.T) {
			a, _, _ := customRulesApp(t, true)
			draft, err := a.GetProfileCustomization(t.Context(), testProfileID(t, a, "saved"))
			testutil.NoError(t, err)
			draft.Edits.Rules.Prepend = []string{"DOMAIN,custom.invalid,DIRECT"}
			code := "diagnostic.profile.customizationConflict"
			switch mutation {
			case "overrides":
				err = editProfileOverrides(t, a, "saved", []byte("log-level: debug"))
			case "profile-id":
				addFixtureProfile(t, a, "other")
				draft.ProfileID = testProfileID(t, a, "other")
			case "empty-token":
				draft.Token = ""
			case "forged-token":
				draft.Token = "forged"
			case "deleted":
				err = a.DeleteProfileWithReplacement(t.Context(), testProfileID(t, a, "saved"), "default")
				code = "diagnostic.profile.missing"
			}
			testutil.NoError(t, err)
			path := filepath.Join(a.Home, "profiles.json")
			before := read(t, path)
			_, err = a.SaveProfileCustomization(t.Context(), draft)
			customRulesDiagnostic(t, err, code)
			if !bytes.Equal(before, read(t, path)) {
				t.Fatal("rejected save changed the configuration library")
			}
		})
	}
}

func TestCustomRulesRenamePreservesStableIDAndIgnoresCallerMetadata(t *testing.T) {
	a, _, _ := customRulesApp(t, false)
	draft, err := a.GetProfileCustomization(t.Context(), testProfileID(t, a, "saved"))
	testutil.NoError(t, err)
	testutil.NoError(t, setTestProfileName(t.Context(), a, "saved", "Renamed profile"))
	draft.ProfileName, draft.Applied, draft.Pending, draft.Validated = "untrusted", true, true, true
	draft.Edits.Rules.Prepend = []string{"DOMAIN,custom.invalid,DIRECT"}
	saved, err := a.SaveProfileCustomization(t.Context(), draft)
	if err != nil || saved.ProfileID != draft.ProfileID || saved.ProfileName != "Renamed profile" || saved.Applied || saved.Pending || saved.Validated {
		t.Fatalf("caller metadata was trusted or rename retargeted the editor: %+v %v", saved, err)
	}
	if _, err := a.GetProfileCustomization(t.Context(), "Renamed profile"); err == nil {
		t.Fatal("editor retargeted a reference using a display name")
	}
	raw, err := json.Marshal(saved)
	if err != nil || bytes.Contains(raw, []byte(saved.Token)) || bytes.Contains(raw, []byte("revision")) {
		t.Fatal("editor token or source fingerprint leaked into JSON", err)
	}
}

func TestCustomRulesInvalidSaveAndEngineRejectionLeaveLibraryUnchanged(t *testing.T) {
	for _, failure := range []string{"empty", "newline", "missing-target", "missing-provider", "engine", "canceled", "already-canceled"} {
		t.Run(failure, func(t *testing.T) {
			a, svc, _ := customRulesApp(t, true)
			draft, err := a.GetProfileCustomization(t.Context(), testProfileID(t, a, "saved"))
			testutil.NoError(t, err)
			draft.Edits.Rules.Prepend = []string{"DOMAIN,custom.invalid,DIRECT"}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			switch failure {
			case "empty":
				draft.Edits.Rules.Prepend = []string{""}
			case "newline":
				draft.Edits.Rules.Prepend = []string{"DOMAIN,private-rule.invalid,DIRECT\nMATCH,REJECT"}
			case "missing-target":
				draft.Edits.Rules.Prepend = []string{"DOMAIN,private-rule.invalid,missing-target"}
			case "missing-provider":
				draft.Edits.Rules.Prepend = []string{"RULE-SET,private-provider,DIRECT"}
			case "engine":
				a.Validate = func(context.Context, string, string, string) error { return errors.New("engine rejected candidate") }
			case "canceled":
				a.Validate = func(context.Context, string, string, string) error { cancel(); return nil }
			case "already-canceled":
				cancel()
			}
			path := filepath.Join(a.Home, "profiles.json")
			before := read(t, path)
			_, err = a.SaveProfileCustomization(ctx, draft)
			if err == nil || strings.Contains(err.Error(), "private-rule") || strings.Contains(err.Error(), "private-provider") {
				t.Fatal("invalid save accepted or error disclosed rule values", err)
			}
			if strings.Contains(failure, "canceled") && !errors.Is(err, context.Canceled) {
				t.Fatal("cancellation did not retain its error identity", err)
			}
			if !bytes.Equal(before, read(t, path)) || len(svc.actions) != 0 {
				t.Fatal("rejected save changed persistent data or services")
			}
		})
	}
}

func TestCustomRulesUseEngineOnlyForInstalledSaves(t *testing.T) {
	for _, installed := range []bool{false, true} {
		t.Run(map[bool]string{false: "uninstalled", true: "installed"}[installed], func(t *testing.T) {
			a, _, _ := customRulesApp(t, installed)
			calls := 0
			a.Validate = func(ctx context.Context, _, config, _ string) error {
				calls++
				if !bytes.Contains(read(t, config), []byte("DOMAIN,custom.invalid,ROUTE")) {
					t.Fatal("engine did not receive the composed candidate configuration")
				}
				return ctx.Err()
			}
			draft, err := a.GetProfileCustomization(t.Context(), testProfileID(t, a, "saved"))
			if err != nil || calls != 0 {
				t.Fatal("read-only editor query executed the core", err)
			}
			draft.Edits.Rules.Prepend = []string{"DOMAIN,custom.invalid,ROUTE"}
			saved, err := a.SaveProfileCustomization(t.Context(), draft)
			want := 0
			if installed {
				want = 1
			}
			if err != nil || calls != want || saved.Validated != installed {
				t.Fatalf("wrong validation behavior: calls=%d saved=%+v err=%v", calls, saved, err)
			}
		})
	}
}

func TestCustomRulesAtomicSavePreservesExternalLibraryChanges(t *testing.T) {
	a, _, _ := customRulesApp(t, true)
	draft, err := a.GetProfileCustomization(t.Context(), testProfileID(t, a, "saved"))
	testutil.NoError(t, err)
	path := filepath.Join(a.Home, "profiles.json")
	external := append(read(t, path), '\n')
	a.Validate = func(context.Context, string, string, string) error {
		return os.WriteFile(path, external, 0600)
	}
	draft.Edits.Rules.Prepend = []string{"DOMAIN,custom.invalid,DIRECT"}
	if _, err := a.SaveProfileCustomization(t.Context(), draft); err == nil {
		t.Fatal("save ignored an external edit during validation")
	}
	if !bytes.Equal(external, read(t, path)) {
		t.Fatal("save replaced an external library change")
	}
}
