package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestRemoteProfileImportAndRefreshStoreDecodedYAML(t *testing.T) {
	a, _ := installedApp(t)
	const source = "https://subscription.example.invalid/profile"
	const initial = "# keep this comment\nrules: ['MATCH,DIRECT']\n"
	const updated = "# updated rules\nrules: ['MATCH,REJECT']\n"
	body := base64.StdEncoding.EncodeToString([]byte(initial))
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		return proxyTestResponse(r, body), nil
	})}
	ctx := t.Context()
	if _, err := a.ImportProfile(ctx, ProfileDraft{Address: source}); err != nil {
		t.Fatal(err)
	}
	profiles, err := a.ListProfiles(ctx)
	if err != nil || len(profiles) != 1 {
		t.Fatal("expected one imported profile", err)
	}
	id := profiles[0].ID
	checkSnapshot := func(want string) {
		t.Helper()
		doc, err := a.GetProfileDocument(ctx, id, ProfileConfiguration)
		if err != nil || !doc.Remote || string(doc.Bytes) != want {
			t.Fatal("remote editor did not receive the decoded YAML", err)
		}
		lib, _, err := a.library().Load()
		if err != nil || len(lib.Profiles) != 1 || lib.Profiles[id].Spec.Revision != digest([]byte(want)) {
			t.Fatal("unexpected profile ID or content revision", err)
		}
	}
	checkSnapshot(initial)
	body = updated
	testutil.NoError(t, a.Refresh(ctx, id))
	checkSnapshot(updated)
	body = base64.StdEncoding.EncodeToString([]byte(updated))
	testutil.NoError(t, a.Refresh(ctx, id))
	checkSnapshot(updated)
}

func TestRemoteProfileReportsSourceFailuresBeforeSaving(t *testing.T) {
	a, _ := installedApp(t)
	const source = "https://subscription.example.invalid/remote?token=private-subscription-token"
	const validYAML = "rules: ['MATCH,DIRECT']\n"
	const links = "trojan://private-node-password@node.example.invalid:443#private-node-label\n" +
		"vless://a75e51ab-f41c-4073-8ae8-b246573f2d91@node.example.invalid:443#example-node\n"
	body := validYAML
	status := http.StatusOK
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		resp := proxyTestResponse(r, body)
		resp.StatusCode = status
		resp.Header.Set("Content-Type", "text/html; charset=utf-8")
		return resp, nil
	})}
	ctx := t.Context()
	testutil.NoError(t, addTestSubscription(ctx, a, "work", source))
	_, index, err := a.library().Load()
	testutil.NoError(t, err)
	a.Validate = func(context.Context, string, string, string) error {
		t.Fatal("rejected source reached core validation")
		return nil
	}
	for _, tc := range []struct {
		status     int
		body, code string
	}{
		{200, links, "diagnostic.config.nodeLinks"},
		{200, base64.StdEncoding.EncodeToString([]byte(links)), "diagnostic.config.nodeLinks"},
		{200, "<main>private-login-page</main>", "diagnostic.source.webPage"},
		{200, "", "diagnostic.source.emptyResponse"},
		{200, "private subscription expired", "diagnostic.source.unrecognized"},
		{200, `{"error":"private subscription expired"}`, "diagnostic.source.unrecognized"},
		{403, "", "diagnostic.source.http"},
		{404, `{"error":"private subscription expired"}`, "diagnostic.source.http"},
	} {
		status, body = tc.status, tc.body
		for _, err := range []error{addTestSubscription(ctx, a, "new", source), a.Refresh(ctx, "work")} {
			var message *diag.Error
			if !errors.As(err, &message) || message.Code != tc.code {
				t.Fatalf("expected the %s diagnostic, got %v", tc.code, err)
			}
			for _, secret := range []string{"private-subscription-token", "private-node-password", "private-node-label", "node.example.invalid", "private-login-page", body} {
				if secret != "" && strings.Contains(err.Error(), secret) {
					t.Fatal("diagnostic exposed the subscription URL or content")
				}
			}
		}
		_, after, err := a.library().Load()
		if err != nil || !bytes.Equal(after, index) {
			t.Fatal("rejected refresh changed a published profile record", err)
		}
		doc, err := a.GetProfileDocument(ctx, testProfileID(t, a, "work"), ProfileConfiguration)
		if err != nil || string(doc.Bytes) != validYAML {
			t.Fatal("rejected refresh changed the saved YAML", err)
		}
	}
}
