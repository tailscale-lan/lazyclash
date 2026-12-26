package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"testing"

	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestWebsiteTargetsUseConfiguredProxy(t *testing.T) {
	a, svc := installedApp(t)
	settings := availableSettings(t)
	plan, err := a.PrepareRuntimeSettings(t.Context(), settings)
	testutil.NoError(t, err)
	applyFixtureSettings(t, t.Context(), a, plan)
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", settings.MixedPort))
	testutil.NoError(t, err)
	requests := make(chan string, 4)
	proxy := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Method + " " + r.Host
		w.WriteHeader(http.StatusProxyAuthRequired)
	})}
	go proxy.Serve(listener)
	t.Cleanup(func() { proxy.Close() })
	t.Setenv("NO_PROXY", "*")
	svc.active = true
	serveConfigReadback(a, fmt.Sprintf(`{"mixed-port":%d}`, settings.MixedPort))
	sites := append(prefs.DefaultWebsites(), prefs.Website{URL: "example.net:8443/health"}, prefs.Website{URL: "http://example.net/health"})
	wantRequests := []string{
		"CONNECT github.com:443", "CONNECT www.google.com:443",
		"CONNECT www.cloudflare.com:443", "CONNECT www.bilibili.com:443",
		"CONNECT example.net:8443", "GET example.net",
	}
	for i, site := range sites {
		if result, err := a.TestWebsite(t.Context(), site); err == nil || errors.Is(err, context.DeadlineExceeded) || result != (netprobe.WebsiteResult{}) {
			t.Fatalf("proxy rejection should fail the website test: result=%+v err=%v", result, err)
		}
		select {
		case request := <-requests:
			if request != wantRequests[i] {
				t.Fatal(request)
			}
		default:
			t.Fatalf("no proxy request for %s", site.Name)
		}
	}
	if _, err := a.TestWebsite(t.Context(), prefs.Website{URL: "file:///private"}); err == nil || len(requests) != 0 {
		t.Fatal("expected invalid target to be rejected before sending requests")
	}
}
