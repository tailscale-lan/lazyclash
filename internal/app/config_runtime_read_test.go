package app

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/testutil"
)

// A GET can sample an intermediate configuration, even if the generation
// and process match when another client's in-place rollback has finished.
func TestRuntimeReadsRejectInPlaceRollbackByAnotherApp(t *testing.T) {
	for _, endpoint := range []string{"rules", "connections"} {
		t.Run(endpoint, func(t *testing.T) {
			a, svc := installedApp(t)
			addFixtureProfile(t, a, "original")
			path := fixtureFile(t, "temporary.yaml", []byte("rules: ['MATCH,REJECT']\n"))
			testutil.NoError(t, addTestSubscription(t.Context(), a, "temporary", path))
			svc.active = true
			before, err := a.inspectConfigRuntime(t.Context())
			if err != nil || before.State != "ready" {
				t.Fatal("missing initial runtime", err)
			}

			other, _ := testApp(t)
			other.Home, other.SettingsDir, other.Service = a.Home, a.SettingsDir, svc
			change, cancel := context.WithCancel(t.Context())
			defer cancel()
			reloads := 0
			onProfileReload(t, other, func() int {
				reloads++
				if reloads == 1 {
					// The write succeeded but readiness can no longer be confirmed.
					cancel()
				}
				return http.StatusNoContent
			})
			a.HTTP.Transport = fixtureTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path != "/"+endpoint {
					t.Fatal(req.URL.Path)
				}
				if err := other.Apply(change, "temporary"); err == nil || reloads != 2 {
					t.Fatalf("expected an in-place rollback, reloads=%d err=%v", reloads, err)
				}
				if endpoint == "rules" {
					return proxyTestResponse(req, `{"rules":[{"index":1,"type":"Match","payload":"","proxy":"REJECT","size":-1}]}`), nil
				}
				return proxyTestResponse(req, `{"uploadTotal":100,"downloadTotal":0,"connections":[]}`), nil
			})

			var d *diag.Error
			if endpoint == "rules" {
				got, err := a.Rules(t.Context())
				if err != nil || got.State != "unavailable" || got.Source != before.source || got.Rules != nil ||
					!errors.As(got.Diagnostic, &d) || d.Code != "diagnostic.snapshot.changedRules" {
					t.Fatalf("state=%q rules=%d diagnostic=%v err=%v", got.State, len(got.Rules), got.Diagnostic, err)
				}
			} else {
				got, err := a.Connections(t.Context())
				if got.UploadTotal != 0 || !errors.As(err, &d) || d.Code != "diagnostic.snapshot.changedRuntime" {
					t.Fatalf("upload=%d err=%v", got.UploadTotal, err)
				}
			}
			after, err := a.inspectConfigRuntime(t.Context())
			if err != nil || !before.sameConfig(after) || len(svc.actions) != 0 {
				t.Fatalf("did not restore the original runtime: %v, actions=%v", err, svc.actions)
			}
		})
	}
}
