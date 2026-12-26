package app

import (
	"bytes"
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestProfileSettingsPreserveAutomaticNameAndProtectUserRename(t *testing.T) {
	a, _ := installedApp(t)
	const valid = "rules: ['MATCH,DIRECT']\n"
	server, response, requests := namingServer(t, namingResponse{title: "Original", body: valid})
	a.HTTP = server.Client()
	address := server.URL + "/original?token=private"
	testutil.NoError(t, addTestSubscription(t.Context(), a, "", address))
	id := namedProfile(t, a, "Original").ID
	load := func() ProfileSettings {
		t.Helper()
		s, err := a.GetProfileSettings(t.Context(), id)
		testutil.NoError(t, err)
		return s
	}
	edited := load()
	if edited.Address != address || edited.ID != id {
		t.Fatal("settings did not load the complete remembered address")
	}
	edited.Description = "Office"
	if err := a.SaveProfileSettings(t.Context(), edited); err != nil || requests.Load() != 1 {
		t.Fatal("description edit fetched the source", err)
	}
	requireProfileName(t, a, id, "Original", profile.NameProvider, "Original")

	stale := load()
	edited = stale
	edited.Address = server.URL + "/new"
	response(namingResponse{title: "New provider", body: valid})
	if err := a.SaveProfileSettings(t.Context(), edited); err != nil || requests.Load() != 2 {
		t.Fatal("replacement source was not read exactly once", err)
	}
	requireProfileName(t, a, id, "New provider", profile.NameProvider, "New provider")
	stale.Description = "Overwrite new settings"
	if err := a.SaveProfileSettings(t.Context(), stale); err == nil || load().Description != "Office" || requests.Load() != 2 {
		t.Fatal("stale form replaced the updated profile settings")
	}

	edited = load()
	edited.Name, edited.Description, edited.Address = "Personal", "", server.URL+"/again"
	response(namingResponse{title: "Other provider", body: valid})
	testutil.NoError(t, a.SaveProfileSettings(t.Context(), edited))
	testutil.NoError(t, a.Refresh(t.Context(), id))
	requireProfileName(t, a, id, "Personal", profile.NameCustom, "Personal")
	if got := load(); got.Address != edited.Address || got.Description != "" || requests.Load() != 4 {
		t.Fatal("source, description or request count incorrect")
	}
}

func TestProfileSettingsInvalidSourcePreservesAllFieldsAndAllowsRetry(t *testing.T) {
	a, svc := installedApp(t)
	const valid = "rules: ['MATCH,DIRECT']\n"
	server, response, _ := namingServer(t, namingResponse{title: "Provider", body: valid})
	a.HTTP = server.Client()
	testutil.NoError(t, addTestSubscription(t.Context(), a, "", server.URL+"/original"))
	id := namedProfile(t, a, "Provider").ID
	testutil.NoError(t, a.Apply(t.Context(), id))
	_, before, err := a.library().Load()
	testutil.NoError(t, err)
	edited, err := a.GetProfileSettings(t.Context(), id)
	testutil.NoError(t, err)
	edited.Name, edited.Description, edited.Address = "Private", "Keep draft", server.URL+"/new"
	response(namingResponse{title: "Broken", body: "invalid response"})
	if err := a.SaveProfileSettings(t.Context(), edited); err == nil {
		t.Fatal("invalid replacement source accepted")
	}
	_, after, err := a.library().Load()
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("failed replacement published part of the edit", err)
	}
	m, generation, err := a.load()
	testutil.NoError(t, err)
	response(namingResponse{title: "Fixed", body: "rules: ['MATCH,REJECT']\n"})
	if err := a.SaveProfileSettings(t.Context(), edited); err != nil {
		t.Fatal("same form could not retry after validation failure", err)
	}
	if next, target, err := a.load(); err != nil || target == generation || next.SHA == m.SHA || len(svc.actions) != 0 {
		t.Fatal("replacing the source failed to update the stopped instance", err)
	}
	info := requireProfileName(t, a, id, "Private", profile.NameCustom, "Private")
	if info.Pending || info.Description != "Keep draft" {
		t.Fatal("valid metadata and source were not saved together")
	}
}

func TestReplacementSourceDoesNotOverwriteSettingsEditedDuringDownload(t *testing.T) {
	a, _ := installedApp(t)
	addFixtureProfile(t, a, "work")
	current, err := a.GetProfileSettings(t.Context(), testProfileID(t, a, "work"))
	testutil.NoError(t, err)
	edited := current
	edited.Address = "http://fixture.invalid/new"
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		current.Description = "Saved while downloading"
		if err := a.SaveProfileSettings(ctx, current); err != nil {
			t.Fatalf("independent edit blocked: %v", err)
		}
		return proxyTestResponse(r, "rules: ['MATCH,REJECT']"), nil
	})}
	if err := a.SaveProfileSettings(t.Context(), edited); err == nil {
		t.Fatal("stale edit accepted")
	}
	saved, err := a.GetProfileSettings(t.Context(), testProfileID(t, a, "work"))
	if err != nil || saved.Description != current.Description || saved.Address != current.Address {
		t.Fatalf("concurrent edit lost: description=%q addressChanged=%t error=%v", saved.Description, saved.Address != current.Address, err)
	}
}
