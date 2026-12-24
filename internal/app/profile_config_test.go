package app

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/testutil"

	"gopkg.in/yaml.v3"
)

func generatedDocument(t *testing.T, a *App) map[string]any {
	t.Helper()
	_, path, _ := a.paths()
	var cfg map[string]any
	testutil.NoError(t, yaml.Unmarshal(read(t, path), &cfg))
	return cfg
}

func TestCreateProfileStoresDescriptionWithoutChangingRuntimeRecipe(t *testing.T) {
	a, _ := installedApp(t)
	path := fixtureFile(t, "remote-like.yaml", []byte("rules: ['MATCH,DIRECT']\n"))
	testutil.NoError(t, createTestProfile(t.Context(), a, ProfileDraft{Name: "Work", Description: "  office\nroute  ", Address: path}))
	info, err := a.ProfileDetails(t.Context(), "Work")
	testutil.NoError(t, err)
	if info.Description != "office route" {
		t.Fatalf("unexpected profile metadata: %+v", info)
	}
	lib, _, err := a.library().Load()
	testutil.NoError(t, err)
	if got := lib.Profiles[info.ID].Spec.Overrides; got != "" {
		t.Fatalf("description leaked into runtime recipe: %q", got)
	}
}

func TestUpdateProfileDescriptionOnlyChangesMetadata(t *testing.T) {
	a, _ := installedApp(t)
	path := fixtureFile(t, "profile.yaml", []byte("rules: ['MATCH,DIRECT']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "Work", path))
	lib, _, err := a.library().Load()
	testutil.NoError(t, err)
	revision := lib.Profiles[fixtureProfileID(lib, "Work")].Spec.Revision
	testutil.NoError(t, setTestProfileDescription(t.Context(), a, "Work", "  office\nroute  "))
	updated, _, err := a.library().Load()
	if err != nil || updated.Profiles[fixtureProfileID(updated, "Work")].Spec.Revision != revision || updated.Profiles[fixtureProfileID(updated, "Work")].Description != "office route" {
		t.Fatalf("description update changed recipe or was not saved: %+v %v", updated.Profiles[fixtureProfileID(updated, "Work")], err)
	}
}

func TestFullProfilePinsAppliedContentAndCustomRules(t *testing.T) {
	a, svc := installedApp(t)
	testutil.NoError(t, a.SetCoreSetting(t.Context(), "bypass-china", "off"))
	addFixtureProfile(t, a, "current")
	path := fixtureFile(t, "profile.yaml", []byte("proxies: [{name: node-one, type: socks5, server: example.invalid, port: 1080}]\nproxy-groups: [{name: PROXY, type: select, proxies: [node-one, DIRECT]}]\nrules: ['MATCH,PROXY']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "saved", path))
	overrides := "rules: ['DOMAIN,custom.invalid,REJECT', 'MATCH,PROXY']\n"
	testutil.NoError(t, editProfileOverrides(t, a, "saved", []byte(overrides)))
	info, err := a.ProfileDetails(t.Context(), "saved")
	if err != nil || !info.Validated || info.Pending {
		t.Fatalf("unexpected saved profile: %+v %v", info, err)
	}
	m, old, err := a.load()
	if err != nil || m.Applied != testProfileID(t, a, "current") || len(svc.actions) != 0 {
		t.Fatal("adding or editing another profile changed selection or started the core", err)
	}
	testutil.NoError(t, a.Apply(t.Context(), "saved"))
	m, applied, err := a.load()
	if err != nil || applied == old || m.Build == nil || m.Build.Recipe == nil || m.Build.Recipe.Revision == "" {
		t.Fatal("applied generation did not pin its profile and content revision", err)
	}
	before, err := a.Snapshot(t.Context())
	if err != nil || before.AppliedRecipeHash != m.Build.fingerprint() {
		t.Fatal("snapshot did not identify the applied routing inputs", err)
	}
	cfg := generatedDocument(t, a)
	nodes := cfg["proxies"].([]any)
	if len(nodes) != 1 || nodes[0].(map[string]any)["name"] != "node-one" {
		t.Fatal("full profile did not retain its nodes")
	}
	if !reflect.DeepEqual(cfg["rules"], []any{"DOMAIN,custom.invalid,REJECT", "MATCH,PROXY"}) {
		t.Fatal("full profile and custom rules were not composed")
	}
	_, appliedPath, _ := a.paths()
	write(t, path, []byte("proxies: [{name: node-one, type: socks5, server: updated.invalid, port: 2080}]\nproxy-groups: [{name: PROXY, type: select, proxies: [node-one, DIRECT]}]\nrules: ['MATCH,PROXY']\n"))
	testutil.NoError(t, a.Refresh(t.Context(), "saved"))
	info, err = a.ProfileDetails(t.Context(), "saved")
	if err != nil || info.Pending {
		t.Fatal("stopped refresh left a pending subscription revision", err)
	}
	lib, _, err := a.library().Load()
	if err != nil || lib.Profiles[fixtureProfileID(lib, "saved")].Spec.Overrides != overrides {
		t.Fatal("refresh replaced the user's rules", err)
	}
	nextManifest, current, err := a.load()
	if err != nil || current == applied || nextManifest.Build.Recipe.Revision != lib.Profiles[fixtureProfileID(lib, "saved")].Spec.Revision || !strings.Contains(string(read(t, appliedPath)), "updated.invalid") || len(svc.actions) != 0 {
		t.Fatal("stopped refresh failed to commit the next-start configuration", err)
	}
	after, err := a.Snapshot(t.Context())
	if err != nil || after.AppliedRecipeHash == before.AppliedRecipeHash {
		t.Fatal("a changed endpoint with the same group and node names should change the snapshot's routing inputs", err)
	}
	changed := []byte("rules: ['DOMAIN,new-rule.invalid,DIRECT', 'MATCH,PROXY']")
	testutil.NoError(t, editProfileOverrides(t, a, "saved", changed))
	next, updated, err := a.load()
	if err != nil || updated == current || next.Build.Recipe.Revision != lib.Profiles[fixtureProfileID(lib, "saved")].Spec.Revision ||
		next.Build.Recipe.Overrides != string(changed) || !strings.Contains(string(read(t, appliedPath)), "new-rule.invalid") || svc.active || len(svc.actions) != 0 {
		t.Fatal("override save did not pin a complete next-start recipe", err)
	}
}

func TestFirstProfileSavesDanglingRoutingButRejectsActivation(t *testing.T) {
	a, svc := installedApp(t)
	path := fixtureFile(t, "invalid.yaml", []byte("proxies: [{name: node, type: direct}]\nproxy-groups: [{name: supplier, type: select, proxies: [absent]}]\nrules: ['MATCH,supplier']\n"))
	result, err := a.ImportProfile(t.Context(), ProfileDraft{Name: "invalid", Address: path})
	if err == nil || result.Name != "invalid" || !profile.ValidID(result.ID) || result.Selected {
		t.Fatalf("expected a saved profile with a failed selection: %+v, %v", result, err)
	}
	info, err := a.ProfileDetails(t.Context(), result.ID)
	if err != nil || info.Validated || info.ValidationFailure.Code != "diagnostic.config.unknownOutbound" {
		t.Fatalf("partially checked source not retained: %+v, %v", info, err)
	}
	m, _, err := a.load()
	if err != nil || m.Applied != "default" || svc.installs != 1 || len(svc.actions) != 0 {
		t.Fatal("rejected selection affected the service", err)
	}
}

func TestProfileOverrideEditsValidateBeforeChangingTheNextStart(t *testing.T) {
	a, svc := installedApp(t)
	applyFixtureProfile(t, a, "custom")
	_, applied, _ := a.load()
	_, appliedPath, _ := a.paths()
	before := read(t, appliedPath)
	override := []byte("rules: ['DOMAIN,user.invalid,REJECT', 'MATCH,DIRECT']\nlog-level: info\n")
	testutil.NoError(t, editProfileOverrides(t, a, "custom", override))
	info, err := a.ProfileDetails(t.Context(), "custom")
	if err != nil || info.Pending || bytes.Equal(before, read(t, appliedPath)) || len(svc.actions) != 0 {
		t.Fatal("override save failed to update the stopped instance", err)
	}
	libraryPath := filepath.Join(a.Home, "profiles.json")
	beforeLibrary := read(t, libraryPath)
	for _, invalid := range [][]byte{[]byte("rules: ['MATCH,DIRECT']\nrules: ['DOMAIN,hidden.invalid,DIRECT']"), []byte("dns: [bad]"), []byte("rules: [17]")} {
		if err := editProfileOverrides(t, a, "custom", invalid); err == nil {
			t.Fatal("invalid override was saved")
		}
		if !bytes.Equal(beforeLibrary, read(t, libraryPath)) {
			t.Fatal("failed override edit changed the saved recipe")
		}
	}
	a.Validate = func(context.Context, string, string, string) error { return errors.New("core validation failed") }
	if err := editProfileOverrides(t, a, "custom", []byte("rules: ['MATCH,REJECT']")); err == nil || !bytes.Equal(beforeLibrary, read(t, libraryPath)) {
		t.Fatal("engine-rejected override changed the library", err)
	}
	_, current, _ := a.load()
	info, err = a.ProfileDetails(t.Context(), "custom")
	if err != nil || info.Pending || current == applied || !strings.Contains(string(read(t, appliedPath)), "DOMAIN,user.invalid,REJECT") {
		t.Fatal("successful save did not retain custom rules", err)
	}
}

func TestProfileDeletionProtectsSelectionAndHistoricalInputs(t *testing.T) {
	a, svc := installedApp(t)
	for _, name := range []string{"primary", "secondary"} {
		addFixtureProfile(t, a, name)
	}
	testutil.NoError(t, a.Apply(t.Context(), "primary"))
	snapshotPath := savedSourcePath(t, a, "primary")
	_, selectedGeneration, err := a.load()
	testutil.NoError(t, err)
	pinned := filepath.Join(a.Home, "installation", selectedGeneration, "recipe-source.yaml")
	selectedSource := read(t, pinned)
	if err := a.DeleteProfileWithReplacement(t.Context(), testProfileID(t, a, "primary"), ""); err == nil {
		t.Fatal("deleted selected profile")
	}
	testutil.NoError(t, a.DeleteProfileWithReplacement(t.Context(), testProfileID(t, a, "primary"), testProfileID(t, a, "secondary")))
	lib, _, err := a.library().Load()
	if err != nil || len(lib.Profiles) != 1 || lib.Profiles[fixtureProfileID(lib, "secondary")].Name != "secondary" {
		t.Fatal("deleting one profile changed another profile", err)
	}
	assertMissing(t, filepath.Dir(snapshotPath))
	if !bytes.Equal(read(t, pinned), selectedSource) {
		t.Fatal("profile deletion changed the previous generation's independent recovery input")
	}
	secondary := filepath.Join(a.Home, "installation", retentionTarget(t, a), generationRecipeSourceFile)
	secondarySource := read(t, secondary)
	testutil.NoError(t, a.DeleteProfileWithReplacement(t.Context(), testProfileID(t, a, "secondary"), "default"))
	m, _, err := a.load()
	if err != nil || m.selectedProfile() != "" {
		t.Fatal("deleting the last selected profile left a dangling selection", err)
	}
	lib, raw, err := a.library().Load()
	if err != nil || len(lib.Profiles) != 0 || bytes.Contains(raw, []byte("\"subscriptions\"")) || len(svc.actions) != 0 {
		t.Fatal("deletion left source metadata or changed service state", err)
	}
	assertMissing(t, filepath.Dir(pinned))
	if !bytes.Equal(read(t, secondary), secondarySource) {
		t.Fatal("switching to default lost the most recent subscription pin")
	}
	if err := a.DeleteProfileWithReplacement(t.Context(), "default", ""); err == nil {
		t.Fatal("deleted the reserved default profile")
	}
}

func TestDeleteSelectedProfileUsesReviewedTargetAndReplacement(t *testing.T) {
	a, svc := installedApp(t)
	for _, id := range []string{"current", "next", "other"} {
		addFixtureProfile(t, a, id)
	}
	testutil.NoError(t, a.Apply(t.Context(), "current"))
	// A stale card ID must not resolve to another profile's display name.
	testutil.NoError(t, setTestProfileName(t.Context(), a, "other", "vanished"))
	current, replacement := testProfileID(t, a, "current"), testProfileID(t, a, "next")
	for _, pair := range [][2]string{{current, current}, {current, "vanished"}, {"vanished", ""}, {replacement, "default"}, {current, ""}} {
		if err := a.DeleteProfileWithReplacement(t.Context(), pair[0], pair[1]); err == nil {
			t.Fatalf("accepted stale or incomplete delete %q", pair)
		}
	}
	testutil.NoError(t, editProfileOverrides(t, a, "next", []byte("rules: ['DOMAIN,next.example,DIRECT', 'MATCH,DIRECT']\n")))
	svc.active = true
	reloads := 0
	onProfileReload(t, a, func() int {
		reloads++
		lib, _, err := a.library().Load()
		if _, ok := lib.Profiles[fixtureProfileID(lib, "current")]; err != nil || !ok {
			t.Fatal("deleted current profile before the replacement was ready", err)
		}
		return http.StatusNoContent
	})
	testutil.NoError(t, a.DeleteProfileWithReplacement(t.Context(), testProfileID(t, a, "current"), testProfileID(t, a, "next")))
	status, err := a.Snapshot(t.Context())
	if err != nil || status.Applied != testProfileID(t, a, "next") || !status.Service.Active || len(status.Profiles) != 2 || len(svc.actions) != 0 || reloads != 1 {
		t.Fatalf("unexpected state after replacement: %+v, %v", status, err)
	}
	_, cfg, _ := a.paths()
	if !strings.Contains(string(read(t, cfg)), "next.example") {
		t.Fatal("replacement did not use the saved rules")
	}
}

func TestDeleteSelectedProfileFailurePreservesRecord(t *testing.T) {
	for _, failure := range []string{"validation", "reload", "external-edit"} {
		t.Run(failure, func(t *testing.T) {
			a, svc := installedApp(t)
			applyFixtureProfile(t, a, "current")
			svc.active = true
			switch failure {
			case "validation":
				a.Validate = func(context.Context, string, string, string) error { return errors.New("validation failed") }
			case "reload":
				reloads := 0
				onProfileReload(t, a, func() int {
					reloads++
					if reloads == 1 {
						return http.StatusBadRequest
					}
					return http.StatusNoContent
				})
			case "external-edit":
				a.Validate = func(context.Context, string, string, string) error {
					lib, previous, err := a.library().Load()
					if err != nil {
						return err
					}
					profile := lib.Profiles[fixtureProfileID(lib, "current")]
					profile.Description = "external change"
					lib.Profiles[fixtureProfileID(lib, "current")] = profile
					return a.library().Save(lib, previous)
				}
			}
			err := a.DeleteProfileWithReplacement(t.Context(), testProfileID(t, a, "current"), "default")
			if err == nil {
				t.Fatal("unexpected deletion")
			}
			status, readErr := a.Snapshot(t.Context())
			if readErr != nil || !status.Service.Active || len(status.Profiles) != 1 || status.Profiles[0] != testProfileID(t, a, "current") {
				t.Fatalf("failed delete lost the profile or stopped the service: %+v, %v", status, readErr)
			}
			if failure == "external-edit" {
				if status.Applied != "" || status.ProfileDetails[0].Description != "external change" || !strings.Contains(err.Error(), "selection changed") {
					t.Fatal("partial success hid the new selection or discarded the updated record", status, err)
				}
			} else if status.Applied != testProfileID(t, a, "current") {
				t.Fatal("failed replacement changed the selected profile")
			}
		})
	}
}

func TestDeactivateProfileOnlyChangesTheExpectedSelection(t *testing.T) {
	a, svc := installedApp(t)
	applyFixtureProfile(t, a, "selected")
	_, selectedGeneration, err := a.load()
	testutil.NoError(t, err)
	if err := a.DeactivateProfile(t.Context(), "old-selection"); err == nil {
		t.Fatal("a stale card deactivated another profile")
	}
	m, target, err := a.load()
	if err != nil || m.Applied != testProfileID(t, a, "selected") || target != selectedGeneration {
		t.Fatal("stale deactivation changed the generation", err)
	}
	testutil.NoError(t, a.DeactivateProfile(t.Context(), testProfileID(t, a, "selected")))
	m, target, err = a.load()
	if err != nil || m.selectedProfile() != "" || selectedGeneration == target || len(svc.actions) != 0 {
		t.Fatal("deactivation did not preserve the stopped instance", err)
	}
	testutil.NoError(t, a.DeactivateProfile(t.Context(), testProfileID(t, a, "selected")))
	_, retriedTarget, err := a.load()
	if err != nil || retriedTarget != target {
		t.Fatal("retry regenerated the already deactivated profile", err)
	}
}
