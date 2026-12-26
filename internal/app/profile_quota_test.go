package app

import (
	"bytes"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestProfileQuotaTracksValidatedDownloadsWithoutChangingTheAppliedRecipe(t *testing.T) {
	a, svc := installedApp(t)
	const valid = "rules: ['MATCH,DIRECT']\n"
	body, header := valid, "upload=10;download=20;total=100;expire=2000000000"
	requests := 0
	a.HTTP = &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		h := make(http.Header)
		h.Set("Subscription-Userinfo", header)
		return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	check := func(want profile.Quota) {
		t.Helper()
		info, err := a.ProfileDetails(t.Context(), "work")
		if err != nil || info.Pending || info.Name != "work" {
			t.Fatal("quota update changed profile identity or recipe", info, err)
		}
		if want == (profile.Quota{}) {
			if info.Quota != nil {
				t.Fatal("expected no quota", *info.Quota)
			}
		} else if info.Quota == nil || *info.Quota != want {
			t.Fatalf("got quota %+v, want %+v", info.Quota, want)
		}
		lib, raw, err := a.library().Load()
		if err != nil || lib.Profiles[fixtureProfileID(lib, "work")].Quota != want || bytes.Contains(raw, []byte(`"quota"`)) != (info.Quota != nil) {
			t.Fatal("stored quota differs from the published metadata", err)
		}
	}
	testutil.NoError(t, addTestSubscription(t.Context(), a, "work", "https://profile.invalid/work"))
	testutil.NoError(t, a.Apply(t.Context(), "work"))
	_, generation, err := a.load()
	testutil.NoError(t, err)
	check(profile.Quota{UsedBytes: 30, TotalBytes: 100, ExpiresAt: 2000000000})
	header = "upload=11;download=25;total=200"
	testutil.NoError(t, a.Refresh(t.Context(), "work"))
	updated := profile.Quota{UsedBytes: 36, TotalBytes: 200}
	check(updated)
	body, header = "invalid: response", "expire=999"
	if err := setTestProfileAddress(t.Context(), a, "work", "https://new.invalid"); err == nil {
		t.Fatal("invalid source accepted")
	}
	check(updated)
	body, header = valid, "invalid"
	testutil.NoError(t, a.Refresh(t.Context(), "work"))
	check(profile.Quota{})
	header = "expire=123"
	testutil.NoError(t, a.Refresh(t.Context(), "work"))
	check(profile.Quota{ExpiresAt: 123})
	local := filepath.Join(t.TempDir(), "local.yaml")
	write(t, local, []byte(valid))
	testutil.NoError(t, setTestProfileAddress(t.Context(), a, "work", local))
	check(profile.Quota{})
	header = "upload=1;download=3;total=20"
	testutil.NoError(t, setTestProfileAddress(t.Context(), a, "work", "https://new.invalid"))
	check(profile.Quota{UsedBytes: 4, TotalBytes: 20})
	if _, current, err := a.load(); err != nil || current != generation || requests != 6 || len(svc.actions) != 0 {
		t.Fatal("reading quota downloaded twice or changed the active generation", current, requests, err)
	}
	if err := a.DeleteProfileWithReplacement(t.Context(), testProfileID(t, a, "work"), "default"); err != nil {
		t.Fatal("re-reading the quota record blocked deletion of the selected profile", err)
	}
}
