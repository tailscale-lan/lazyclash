package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestRefreshStagesOnlyChangedSource(t *testing.T) {
	for _, tc := range []struct {
		name, body           string
		editDuringValidation bool
	}{
		{"unchanged", initialSubscription, false},
		{"comment only", "# revised\n" + initialSubscription, false},
		{"concurrent source edit", initialSubscription, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := installedApp(t)
			addFixtureProfile(t, a, "current")
			local := filepath.Join(t.TempDir(), "subscription.yaml")
			write(t, local, []byte(initialSubscription))
			testutil.NoError(t, addTestSubscription(t.Context(), a, "saved", local))
			source := savedSourcePath(t, a, "saved")
			candidate := filepath.Join(filepath.Dir(source), ".source-candidate.yaml")
			receipt := filepath.Join(filepath.Dir(source), ".source-candidate.json")
			index := filepath.Join(a.Home, profile.IndexFile)
			before := read(t, index)
			write(t, local, []byte(tc.body))
			checked := false
			a.Validate = func(context.Context, string, string, string) error {
				checked = true
				if tc.editDuringValidation {
					write(t, source, []byte(secondSubscription))
				} else if tc.body == initialSubscription {
					assertMissing(t, candidate)
					assertMissing(t, receipt)
				} else if string(read(t, candidate)) != tc.body || len(read(t, receipt)) == 0 {
					t.Fatal("changed source was not staged with a receipt")
				}
				return nil
			}
			err := a.Refresh(t.Context(), "saved")
			if !checked {
				t.Fatal("refresh skipped validation of the unselected profile", err)
			}
			assertMissing(t, candidate)
			assertMissing(t, receipt)
			if tc.editDuringValidation {
				var conflict *diag.Error
				if !errors.As(err, &conflict) || conflict.Code != "diagnostic.library.sourceChanged" {
					t.Fatalf("expected a source conflict, got %v", err)
				}
				if !bytes.Equal(read(t, index), before) || string(read(t, source)) != secondSubscription {
					t.Fatal("refresh advanced the index or overwrote the external edit")
				}
				return
			}
			if err != nil || string(read(t, source)) != tc.body || bytes.Equal(read(t, index), before) {
				t.Fatal("refresh failed to publish the source and metadata", err)
			}
		})
	}
}

func TestLateUnchangedRefreshCannotReplaceNewerQuota(t *testing.T) {
	a, peer, _, source := concurrentProfileApps(t, 2)
	testutil.NoError(t, addTestSubscription(t.Context(), a, "remote", source.url))
	// Keep the delayed transport's ordering, but vary only the quota header.
	transport := a.HTTP.Transport
	client := func(usage string) *http.Client {
		return &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
			resp, err := transport.RoundTrip(req)
			if err == nil && req.URL.String() == source.url {
				resp.Body.Close()
				resp.Body = io.NopCloser(strings.NewReader(initialSubscription))
				resp.ContentLength = int64(len(initialSubscription))
				resp.Header.Set("Subscription-Userinfo", "upload=0;download="+usage+";total=100")
			}
			return resp, err
		})}
	}
	a.HTTP, peer.HTTP = client("10"), client("20")
	finish := source.pause(t, func(ctx context.Context) error { return a.Refresh(ctx, "remote") })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	testutil.NoError(t, peer.Refresh(ctx, "remote"))
	var conflict *diag.Error
	if err := finish(); !errors.As(err, &conflict) || conflict.Code != "diagnostic.profile.downloadChanged" {
		t.Fatalf("late quota refresh returned %v", err)
	}
	info, err := a.ProfileDetails(t.Context(), "remote")
	if err != nil || info.Quota == nil || info.Quota.UsedBytes != 20 {
		t.Fatal("late response displaced the newer quota", info.Quota, err)
	}
}
