package app

import (
	"bytes"
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestCreateHTTPSProfileKeepsMetadataAndRunningGenerationSeparate(t *testing.T) {
	for _, tc := range []struct{ name, explicit, want, source string }{
		{name: "automatic", want: "机场 HTTPS", source: profile.NameProvider},
		{name: "custom", explicit: "我的配置", want: "我的配置", source: profile.NameCustom},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, svc := installedApp(t)
			addFixtureProfile(t, a, "existing")
			svc.active = true
			before, err := installationTree(filepath.Join(a.Home, "installation"))
			testutil.NoError(t, err)
			var requests atomic.Int64
			body := []byte("rules: ['MATCH,DIRECT']\n")
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				w.Header().Set("profile-title", "机场 HTTPS")
				_, _ = w.Write(body)
			}))
			defer server.Close()
			a.HTTP = server.Client()
			address := server.URL + "/download.yaml?token=private-fixture-token"
			imported, err := a.ImportProfile(t.Context(), ProfileDraft{
				Name: tc.explicit, Description: "  日常\n路由\t说明  ", Address: address,
			})
			testutil.NoError(t, err)
			profile := namedProfile(t, a, tc.want)
			if imported != (ProfileImportResult{ID: profile.ID, Name: tc.want}) {
				t.Fatal("unexpected import result", imported)
			}
			requireProfileName(t, a, profile.ID, tc.want, tc.source, tc.want)
			if profile.Description != "日常 路由 说明" || profile.Kind != "remote" || !profile.Validated || profile.Pending {
				t.Fatalf("remote profile metadata is incomplete: %+v", profile)
			}
			lib, _, err := a.library().Load()
			if err != nil || lib.Profiles[profile.ID].Address != address || lib.Profiles[profile.ID].Spec.Overrides != "" {
				t.Fatalf("remote source or runtime recipe is incorrect: %+v %v", lib.Profiles[profile.ID], err)
			}
			if !bytes.Equal(read(t, savedSourcePath(t, a, profile.ID)), body) || requests.Load() != 1 {
				t.Fatal("creating metadata changed the source or downloaded it more than once")
			}
			after, err := installationTree(filepath.Join(a.Home, "installation"))
			if err != nil || !maps.Equal(before, after) || !svc.active || len(svc.actions) != 0 || svc.installs != 1 {
				t.Fatalf("creating a profile changed the running installation: %v", err)
			}
		})
	}
}

func TestCreateLocalProfileAutomaticallyNamesLiteralFileWithStoppedCore(t *testing.T) {
	a, svc := installedApp(t)
	path := filepath.Join(t.TempDir(), "配置 #1? literal%20.yaml")
	body := []byte("rules: ['MATCH,DIRECT']\n")
	write(t, path, body)
	testutil.NoError(t, createTestProfile(t.Context(), a, ProfileDraft{
		Description: "  本地\t配置  ", Address: path,
	}))
	info := namedProfile(t, a, "配置 #1? literal%20")
	if info.NameSource != profile.NameURL || info.NameBase != info.Name || info.Description != "本地 配置" || info.Kind != "local" || !info.Validated {
		t.Fatalf("local profile metadata is incorrect: %+v", info)
	}
	lib, _, err := a.library().Load()
	if err != nil || lib.Profiles[info.ID].Address != path || len(lib.Profiles) != 1 {
		t.Fatalf("local creation did not publish one remembered profile: %+v %v", lib, err)
	}
	snapshotPath := savedSourcePath(t, a, info.ID)
	if filepath.Base(snapshotPath) != "source.yaml" || !bytes.Equal(read(t, snapshotPath), body) || !bytes.Equal(read(t, path), body) {
		t.Fatal("local creation used the display name as storage or altered its source")
	}
	if svc.active || svc.installs != 1 || len(svc.actions) != 0 {
		t.Fatal("creating a local profile installed or started the core")
	}
}

func TestFailedProfileCreationPublishesNeitherMetadataNorRuntime(t *testing.T) {
	for _, scenario := range []string{"download failure", "invalid configuration"} {
		t.Run(scenario, func(t *testing.T) {
			a, svc := installedApp(t)
			original := fixtureFile(t, "original.yaml", []byte("rules: ['MATCH,DIRECT']\n"))
			testutil.NoError(t, createTestProfile(t.Context(), a, ProfileDraft{Name: "Original", Description: "Keep this note", Address: original}))
			svc.active = true
			indexPath := filepath.Join(a.Home, "profiles.json")
			beforeIndex := read(t, indexPath)
			beforeRuntime, err := installationTree(filepath.Join(a.Home, "installation"))
			testutil.NoError(t, err)
			var requests atomic.Int64
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				w.Header().Set("profile-title", "Unpublished candidate")
				if scenario == "download failure" {
					w.WriteHeader(http.StatusServiceUnavailable)
				}
				body := "rules: ['MATCH,REJECT']\n"
				if scenario == "invalid configuration" {
					body = "rules: ["
				}
				_, _ = w.Write([]byte(body))
			}))
			defer server.Close()
			a.HTTP = server.Client()
			err = createTestProfile(t.Context(), a, ProfileDraft{
				Description: "Unpublished description", Address: server.URL + "/config?token=private-fixture-token",
			})
			if err == nil || strings.Contains(err.Error(), "private-fixture-token") || strings.Contains(err.Error(), server.URL) {
				t.Fatalf("failed creation succeeded or exposed its address: %v", err)
			}
			afterRuntime, treeErr := installationTree(filepath.Join(a.Home, "installation"))
			if treeErr != nil || !bytes.Equal(beforeIndex, read(t, indexPath)) || !maps.Equal(beforeRuntime, afterRuntime) || !svc.active || len(svc.actions) != 0 || requests.Load() != 1 {
				t.Fatalf("failed creation changed published inputs or the running generation: %v", treeErr)
			}
		})
	}
}

func TestClearingProfileDescriptionPreservesIdentityRecipeAndRunningGeneration(t *testing.T) {
	a, svc := installedApp(t)
	path := fixtureFile(t, "work.yaml", []byte("rules: ['MATCH,DIRECT']\n"))
	testutil.NoError(t, createTestProfile(t.Context(), a, ProfileDraft{Name: "Work", Description: "Office routing", Address: path}))
	testutil.NoError(t, a.Apply(t.Context(), "Work"))
	svc.active = true
	beforeLibrary, _, err := a.library().Load()
	testutil.NoError(t, err)
	beforeRuntime, err := installationTree(filepath.Join(a.Home, "installation"))
	testutil.NoError(t, err)
	a.Validate = func(context.Context, string, string, string) error {
		t.Fatal("clearing description regenerated or validated the runtime configuration")
		return nil
	}
	testutil.NoError(t, setTestProfileDescription(t.Context(), a, "Work", " \t\n "))
	afterLibrary, _, err := a.library().Load()
	testutil.NoError(t, err)
	expected := beforeLibrary.Profiles[fixtureProfileID(beforeLibrary, "Work")]
	expected.Description = ""
	if len(afterLibrary.Profiles) != 1 || !reflect.DeepEqual(afterLibrary.Profiles[fixtureProfileID(afterLibrary, "Work")], expected) {
		t.Fatalf("clearing description changed other metadata or the recipe: %+v", afterLibrary.Profiles)
	}
	profile, err := a.ProfileDetails(t.Context(), "Work")
	if err != nil || profile.ID != fixtureProfileID(beforeLibrary, "Work") || profile.Description != "" || profile.Pending {
		t.Fatalf("cleared description changed the profile identity or pending state: %+v %v", profile, err)
	}
	afterRuntime, err := installationTree(filepath.Join(a.Home, "installation"))
	if err != nil || !maps.Equal(beforeRuntime, afterRuntime) || !svc.active || len(svc.actions) != 0 {
		t.Fatalf("clearing description changed the running generation: %v", err)
	}
}
