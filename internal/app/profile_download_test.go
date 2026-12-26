package app

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestProfileDownloadRoutes(t *testing.T) {
	a, svc := installedApp(t)
	ctx := t.Context()
	addFixtureProfile(t, a, "other")

	const userAgent = "subscription-routing-fixture/1"
	var direct, through, proxiedOrigin atomic.Int32
	var proxyBody atomic.Bool
	var proxyStatus atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test-Route") == "proxy" {
			proxiedOrigin.Add(1)
			if status := proxyStatus.Load(); status != 0 {
				w.WriteHeader(int(status))
				return
			}
		}
		if r.Header.Get("User-Agent") != userAgent || r.Header.Get("Proxy-Authorization") != "" {
			t.Error("origin did not receive the profile UA or received proxy authentication")
		}
		if proxyBody.Load() {
			_, _ = io.WriteString(w, secondSubscription)
		} else {
			_, _ = io.WriteString(w, initialSubscription)
		}
	}))
	defer origin.Close()
	proxy := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		through.Add(1)
		if !r.URL.IsAbs() || r.URL.String() != origin.URL+"/feed?token=private-test" {
			t.Errorf("expected the synthetic origin in proxy request, got %s", r.URL)
			w.WriteHeader(400)
			return
		}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, r.URL.String(), nil)
		if err != nil {
			t.Error(err)
			w.WriteHeader(500)
			return
		}
		req.Header.Set("User-Agent", r.Header.Get("User-Agent"))
		req.Header.Set("X-Test-Route", "proxy")
		resp, err := origin.Client().Do(req)
		if err != nil {
			t.Error(err)
			w.WriteHeader(502)
			return
		}
		defer resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	proxyAddress := proxy.Listener.Addr().String()
	port := proxy.Listener.Addr().(*net.TCPAddr).Port
	testutil.NoError(t, proxy.Listener.Close())

	// Use a real non-default HTTP listener with mixed disabled. The fake
	// manager/controller confirm ownership and the fixture actually proxies bytes.
	next := availableSettings(t)
	next.MixedPort, next.HTTPPort = 0, port
	plan, err := a.PrepareRuntimeSettings(ctx, next)
	testutil.NoError(t, err)
	applyFixtureSettings(t, ctx, a, plan)
	proxy.Listener, err = net.Listen("tcp4", proxyAddress)
	testutil.NoError(t, err)
	proxy.Start()
	defer proxy.Close()
	control := a.HTTP.Transport
	var originBehavior string
	var livePort = port
	var permit = true
	var cancelRequest context.CancelFunc
	address := origin.URL + "/feed?token=private-test"
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case address:
			direct.Add(1)
			switch originBehavior {
			case "dns":
				return nil, &net.DNSError{Err: "private-test", Name: "private-test"}
			case "connect":
				return nil, &net.OpError{Op: "dial", Err: errors.New("private-test")}
			case "timeout":
				return nil, context.DeadlineExceeded
			case "cancel":
				cancelRequest()
				return nil, context.Canceled
			case "http":
				return &http.Response{StatusCode: http.StatusUnauthorized, Body: http.NoBody}, nil
			case "invalid":
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("<html>bad body</html>"))}, nil
			default:
				return origin.Client().Transport.RoundTrip(r)
			}
		default:
			if r.Method != http.MethodGet || r.URL.Path != "/configs" {
				return control.RoundTrip(r)
			}
			deny := `[]`
			if !permit {
				deny = `["127.0.0.0/8"]`
			}
			cfg := fmt.Sprintf(`{"mode":"rule","tun":{"enable":false},"mixed-port":0,"port":%d,"allow-lan":false,"bind-address":"*","lan-allowed-ips":["0.0.0.0/0"],"lan-disallowed-ips":%s}`, livePort, deny)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(cfg)), Request: r}, nil
		}
	})}
	saved, err := a.SaveProfile(ctx, ProfileDraft{Name: "source", Address: address, UserAgent: userAgent})
	testutil.NoError(t, err)
	svc.active = true
	proxyBody.Store(true)
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")

	for _, tc := range []struct {
		name, failure, wantErr string
		proxyUpdates           bool
		direct, via, status    int32
		retried                bool
		inactive, denied, gone bool
	}{
		{name: "default direct", direct: 1},
		{name: "DNS fallback", failure: "dns", direct: 1, via: 1, retried: true},
		{name: "connection fallback", failure: "connect", direct: 1, via: 1, retried: true},
		{name: "timeout fallback", failure: "timeout", direct: 1, via: 1, retried: true},
		{name: "failed alternative tried only once", failure: "dns", direct: 1, via: 1, status: 502, wantErr: "Mihomo retry failed"},
		{name: "proxy only", proxyUpdates: true, failure: "dns", via: 1},
		{name: "proxy request failed without direct fallback", proxyUpdates: true, via: 1, status: 502, wantErr: "download through Mihomo failed"},
		{name: "proxy only unavailable", proxyUpdates: true, inactive: true, wantErr: "no active local Mihomo"},
		{name: "proxy port changed", proxyUpdates: true, gone: true, wantErr: "no active local Mihomo"},
		{name: "proxy source denied", proxyUpdates: true, denied: true, wantErr: "no active local Mihomo"},
		{name: "no proxy after DNS", failure: "dns", inactive: true, direct: 1, wantErr: "direct subscription download failed"},
		{name: "HTTP status", failure: "http", direct: 1, wantErr: "401"},
		{name: "invalid response", failure: "invalid", direct: 1, wantErr: "web page"},
		{name: "canceled", failure: "cancel", direct: 1, wantErr: "canceled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc.active, permit, livePort = !tc.inactive, !tc.denied, port
			if tc.gone {
				livePort = 0
			}
			originBehavior = tc.failure
			proxyStatus.Store(tc.status)
			direct.Store(0)
			through.Store(0)
			proxiedOrigin.Store(0)
			metadata, err := a.GetProfileSettings(t.Context(), saved.ID)
			testutil.NoError(t, err)
			metadata.ProxyUpdates = tc.proxyUpdates
			if err := a.SaveProfileSettings(t.Context(), metadata); err != nil || direct.Load() != 0 || through.Load() != 0 {
				t.Fatal("saving only the mode performed a download", err)
			}
			if got, err := a.GetProfileSettings(t.Context(), saved.ID); err != nil || got.ProxyUpdates != tc.proxyUpdates {
				t.Fatal("proxy update setting did not persist", got.ProxyUpdates, err)
			}
			_, before, err := a.library().Load()
			testutil.NoError(t, err)
			testCtx, cancel := context.WithCancel(t.Context())
			defer cancel()
			cancelRequest = cancel
			result, err := a.RefreshProfile(testCtx, saved.ID)
			if direct.Load() != tc.direct || through.Load() != tc.via || proxiedOrigin.Load() != tc.via {
				t.Fatalf("attempts direct=%d proxy=%d origin through proxy=%d", direct.Load(), through.Load(), proxiedOrigin.Load())
			}
			if (err != nil) != (tc.wantErr != "") || result.RetriedThroughMihomo != tc.retried {
				t.Fatal(result, err)
			}
			if err != nil {
				if !strings.Contains(err.Error(), tc.wantErr) || strings.Contains(err.Error(), "private-test") || strings.Contains(err.Error(), origin.URL) {
					t.Fatalf("wrong or unredacted error: %v", err)
				}
				if _, after, loadErr := a.library().Load(); loadErr != nil || !bytes.Equal(before, after) {
					t.Fatal("failed update modified accepted metadata", loadErr)
				}
			}
		})
	}
}

func TestProfileProxyUpdatesChangeRejectsInFlightRefresh(t *testing.T) {
	a, peer, svc, source := concurrentProfileApps(t, 2)
	testutil.NoError(t, addTestSubscription(t.Context(), a, "remote", source.url))
	id := testProfileID(t, a, "remote")
	finish := source.pause(t, func(ctx context.Context) error { return a.Refresh(ctx, id) })
	edited, err := peer.GetProfileSettings(t.Context(), id)
	testutil.NoError(t, err)
	edited.ProxyUpdates = true
	testutil.NoError(t, peer.SaveProfileSettings(t.Context(), edited))
	_, before, err := a.library().Load()
	testutil.NoError(t, err)
	if err := finish(); err == nil || !strings.Contains(err.Error(), "source changed") {
		t.Fatal("stale download committed", err)
	}
	_, after, err := a.library().Load()
	if err != nil || !bytes.Equal(before, after) || len(svc.actions) != 0 {
		t.Fatal("stale download modified the library or runtime", err)
	}
}

func TestLocalProfileDoesNotRetainProxyUpdates(t *testing.T) {
	a, _, _, original := concurrentProfileApps(t, 99)
	testutil.NoError(t, addTestSubscription(t.Context(), a, "remote", original.url))
	id := testProfileID(t, a, "remote")
	edited, err := a.GetProfileSettings(t.Context(), id)
	testutil.NoError(t, err)
	edited.ProxyUpdates = true
	testutil.NoError(t, a.SaveProfileSettings(t.Context(), edited))
	edited, err = a.GetProfileSettings(t.Context(), id)
	testutil.NoError(t, err)
	edited.Address = filepath.Join(t.TempDir(), "source.yaml")
	write(t, edited.Address, []byte(initialSubscription))
	if err := a.SaveProfileSettings(t.Context(), edited); err != nil {
		t.Fatal("local file should be applied without requiring Mihomo proxy", err)
	}
	got, err := a.GetProfileSettings(t.Context(), id)
	if err != nil || got.ProxyUpdates {
		t.Fatal("local file has a stale proxy update setting", got.ProxyUpdates, err)
	}
}
