package profile

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLocalSourceIdentityUntilCommit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.yaml")
	testutil.NoError(t, os.WriteFile(path, []byte("rules: []"), 0600))
	s, err := ReadSource(t.Context(), path, "", "", 0, nil)
	if err != nil || !s.StillAvailable(path) {
		t.Fatal("lost a valid local source", err)
	}
	testutil.NoError(t, os.Rename(path, path+".previous"))
	if s.StillAvailable(path) {
		t.Fatal("accepted a retired source")
	}
	if err := os.WriteFile(path, s.Raw, 0600); err != nil || s.StillAvailable(path) {
		t.Fatal("accepted a replacement", err)
	}
}

func TestSubscriptionRedirectDoesNotForwardTokenInReferer(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "" {
			t.Error("subscription URL leaked through Referer")
		}
		_, _ = w.Write([]byte("fixture"))
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) }))
	defer source.Close()
	download, err := ReadSource(t.Context(), source.URL+"/token-in-path?token=private", "", "", 45*time.Second, nil)
	if err != nil || string(download.Raw) != "fixture" {
		t.Fatal(string(download.Raw), err)
	}
}

func TestSubscriptionTransportFailureClassification(t *testing.T) {
	release := make(chan struct{})
	serve := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/downgrade":
			http.Redirect(w, r, "http://127.0.0.1:1/hidden-token", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop?token=hidden-token", http.StatusFound)
		case "/status":
			w.WriteHeader(http.StatusNotFound)
		case "/truncated":
			w.Header().Set("Content-Length", "2048")
			_, _ = w.Write([]byte("truncated"))
		case "/timeout":
			<-release
		case "/body-timeout":
			w.Header().Set("Content-Length", "2048")
			_, _ = w.Write([]byte("partial"))
			w.(http.Flusher).Flush()
			<-release
		}
	}
	server := httptest.NewTLSServer(http.HandlerFunc(serve))
	defer server.Close()
	defer close(release)
	for _, tc := range []struct {
		path   string
		client *http.Client
		retry  bool
	}{
		{"/valid", nil, false}, // Untrusted certificate, not a transport retry.
		{"/downgrade", server.Client(), false},
		{"/loop", server.Client(), false},
		{"/status", server.Client(), false},
		{"/truncated", server.Client(), false},
		{"/timeout", server.Client(), true},
		{"/body-timeout", server.Client(), true},
	} {
		t.Run(tc.path, func(t *testing.T) {
			// Loading the system trust store for the first TLS handshake can
			// exceed 200 ms under -race. Only the two stalled handlers need
			// a short deadline.
			timeout := 10 * time.Second
			if tc.path == "/timeout" || tc.path == "/body-timeout" {
				timeout = 200 * time.Millisecond
			}
			_, err := ReadSource(t.Context(), server.URL+tc.path+"?token=hidden-token", "", "", timeout, tc.client)
			if err == nil || EligibleForProxyRetry(err) != tc.retry {
				t.Fatalf("retryable = %v, err = %v", EligibleForProxyRetry(err), err)
			}
			if strings.Contains(err.Error(), "hidden-token") || strings.Contains(err.Error(), server.URL) {
				t.Fatalf("diagnostic contains subscription details: %v", err)
			}
		})
	}
}
