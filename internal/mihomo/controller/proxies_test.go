package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestProxyMetadataAndEmptyGroups(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"proxies":{
			"MAIN":{"name":"incorrect","type":"Selector","now":"AUTO","all":["AUTO","HK"]},
			"AUTO":{"type":"URLTest","now":"HK","all":["HK"]},
			"EMPTY":{"type":"Selector","all":[]},
			"FUTURE":{"type":"FutureGroup","all":[],"id":42,"dialer-proxy":false},
			"HK":{"type":"Shadowsocks","udp":true,"history":[{"time":"2026-11-03T01:02:03Z","delay":41}],"server":"do-not-retain","id":"adapter-object","dialer-proxy":"AUTO"}
		}}`))
	}))
	defer server.Close()
	proxies, err := (Client{BaseURL: server.URL}).Proxies(t.Context())
	testutil.NoError(t, err)
	if proxies["MAIN"].Name != "MAIN" || proxies["MAIN"].Now != "AUTO" || proxies["HK"].IsGroup() || !proxies["HK"].UDP || len(proxies["HK"].History) != 1 || proxies["HK"].History[0].Delay != 41 {
		t.Fatalf("metadata=%+v", proxies)
	}
	if got := proxies["HK"]; got.ID != "adapter-object" || got.DialerProxy != "AUTO" {
		t.Fatalf("route identity missing: %+v", got)
	}
	if got := proxies["FUTURE"]; got.ID != "" || got.DialerProxy != "" {
		t.Fatalf("unsupported route identity retained: %+v", got)
	}
	groups := ProxyGroups(proxies)
	names := make([]string, len(groups))
	for i, g := range groups {
		names[i] = g.Name
	}
	if !reflect.DeepEqual(names, []string{"AUTO", "EMPTY", "FUTURE", "MAIN"}) {
		t.Fatalf("groups=%+v", groups)
	}
	raw, err := json.Marshal(proxies)
	if err != nil || strings.Contains(string(raw), "do-not-retain") || strings.Contains(string(raw), "server") ||
		strings.Contains(string(raw), "adapter-object") || strings.Contains(string(raw), "dialer-proxy") {
		t.Fatalf("connection settings retained: %s %v", raw, err)
	}
}

func TestProxyDelayRequestAndResultStates(t *testing.T) {
	const targetURL = "https://probe.example.test/check?a=1&b=2"
	node, provider := "HK /?中文", "集合 /#% 1"
	routes := []struct {
		name, path string
		test       func(Client, context.Context) (ProxyDelay, error)
	}{
		{
			name: "top-level", path: "/proxies/" + url.PathEscape(node) + "/delay",
			test: func(client Client, ctx context.Context) (ProxyDelay, error) {
				return client.TestProxyDelay(ctx, node, targetURL, 12*time.Second)
			},
		},
		{
			name: "provider", path: "/providers/proxies/" + url.PathEscape(provider) + "/" + url.PathEscape(node) + "/healthcheck",
			test: func(client Client, ctx context.Context) (ProxyDelay, error) {
				return client.TestProviderProxyDelay(ctx, provider, node, targetURL, 12*time.Second)
			},
		},
	}
	for _, tt := range []struct {
		name, body, state             string
		status, delay                 int
		wantError, controllerUnusable bool
	}{
		{name: "success", status: 200, body: `{"delay":87}`, state: "success", delay: 87},
		{name: "timeout", status: 504, body: `{"message":"private-error"}`, state: "timeout"},
		{name: "failed", status: 503, body: `{"message":"private-error"}`, state: "failed"},
		{name: "gone", status: 404, body: `{"message":"private-error"}`, wantError: true},
		{name: "unauthorized", status: 401, body: `{"message":"private-error"}`, wantError: true, controllerUnusable: true},
		{name: "forbidden", status: 403, body: `{"message":"private-error"}`, wantError: true, controllerUnusable: true},
		{name: "invalid", status: 200, body: `{"delay":0}`, wantError: true},
		{name: "missing", status: 200, body: `{}`, wantError: true},
		{name: "oversize", status: 200, body: `{"delay":65536}`, wantError: true},
	} {
		for _, route := range routes {
			t.Run(route.name+"/"+tt.name, func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method != http.MethodGet || r.URL.EscapedPath() != route.path {
						t.Errorf("bad method/path: %s %s", r.Method, r.URL)
					}
					if r.Header.Get("Authorization") != "Bearer delay-secret" || r.URL.Query().Get("url") != targetURL || r.URL.Query().Get("timeout") != "12000" || len(r.URL.Query()) != 2 {
						t.Errorf("bad test request: %s", r.URL)
					}
					w.WriteHeader(tt.status)
					_, _ = w.Write([]byte(tt.body))
				}))
				defer server.Close()
				result, err := route.test(Client{BaseURL: server.URL, Secret: "delay-secret"}, t.Context())
				if (err != nil) != tt.wantError || result.State != tt.state || result.Delay != tt.delay || result.URL != targetURL || result.Time.IsZero() {
					t.Fatalf("result=%+v err=%v", result, err)
				}
				if got := ProxyDelayControllerUnavailable(err); got != tt.controllerUnusable {
					t.Fatalf("controller availability classified as %v for %v", got, err)
				}
				if err != nil && (strings.Contains(err.Error(), "private-") || strings.Contains(err.Error(), "secret")) {
					t.Fatalf("unsafe error: %v", err)
				}
			})
		}
	}
}

func TestProxyObjectUsesEscapedNamedRoutes(t *testing.T) {
	node, provider := " HK /?中文 ", "集合 /#% 1"
	for _, tt := range []struct {
		name, provider, node, path, body string
		wantID, wantNow                  string
		status                           int
		wantError                        bool
	}{
		{"top-level", "", node, "/proxies/" + url.PathEscape(node), `{"id":"observed-id","now":"selected"}`, "observed-id", "selected", 200, false},
		{"provider", provider, node, "/providers/proxies/" + url.PathEscape(provider) + "/" + url.PathEscape(node), `{"id":"provider-id"}`, "provider-id", "", 200, false},
		{"healthcheck member", provider, "healthcheck", "/providers/proxies/" + url.PathEscape(provider) + "/healthcheck/", `{"id":"member-id"}`, "member-id", "", 200, false},
		{"missing ID", "", node, "/proxies/" + url.PathEscape(node), `{"type":"Socks5"}`, "", "", 200, false},
		{"wrong name", "", node, "/proxies/" + url.PathEscape(node), `{"id":"observed-id","name":"private-other-node"}`, "", "", 200, true},
		{"malformed", "", node, "/proxies/" + url.PathEscape(node), `["private-invalid"]`, "", "", 200, true},
		{"gone", "", node, "/proxies/" + url.PathEscape(node), `{"message":"private-error"}`, "", "", 404, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.EscapedPath() != tt.path || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer test-secret" {
					t.Errorf("unexpected identity request: %s %s", r.Method, r.URL)
				}
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()
			proxy, err := (Client{BaseURL: server.URL, Secret: "test-secret"}).ProxyObject(t.Context(), tt.provider, tt.node)
			if proxy.ID != tt.wantID || proxy.Now != tt.wantNow || (err != nil) != tt.wantError || (err != nil && strings.Contains(err.Error(), "private-")) {
				t.Fatalf("proxy=%+v err=%v", proxy, err)
			}
		})
	}
}

func TestProxyControllerNamesSurviveMihomoRouteDecoding(t *testing.T) {
	names := []string{"ordinary", "node/fixture", "node%2Ffixture", "node%2F%oops", "node%oops%2F", "node%"}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, proxyControllerPath("", name), nil)
			// Chi prefers RawPath, then the Mihomo route unescapes the segment.
			path := request.URL.RawPath
			if path == "" {
				path = request.URL.Path
			}
			segment := strings.TrimPrefix(path, "/proxies/")
			if got, err := url.PathUnescape(segment); err == nil {
				segment = got
			}
			if segment != name {
				t.Fatalf("the controller would resolve %q, want %q", segment, name)
			}
		})
	}
}

func TestProxyDelayTransportTimeoutIsNotControllerUnavailable(t *testing.T) {
	client := Client{BaseURL: "http://127.0.0.1:9090", HTTP: &http.Client{
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, fmt.Errorf("private-transport-detail: %w", context.DeadlineExceeded)
		}),
	}}
	for _, tt := range []struct {
		name        string
		call        func() error
		code        string
		unavailable bool
	}{
		{"delay", func() error {
			_, err := client.TestProxyDelay(t.Context(), "private-node", DefaultProxyDelayURL, ProxyDelayTimeout)
			return err
		}, "diagnostic.api.requestTimeout", false},
		{"metadata", func() error { _, err := client.ProxyObject(t.Context(), "source", "private-node"); return err }, "diagnostic.api.requestTimeout", false},
		{"ordinary controller call", func() error { return client.Ping(t.Context()) }, "diagnostic.api.unreachable", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.call()
			var problem *diag.Error
			if !errors.As(err, &problem) || problem.Code != tt.code || ProxyDelayControllerUnavailable(err) != tt.unavailable || strings.Contains(err.Error(), "private-") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestProxyDelayCancellationDoesNotBecomeTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	result, err := (Client{BaseURL: server.URL}).TestProxyDelay(ctx, "HK", DefaultProxyDelayURL, ProxyDelayTimeout)
	if !errors.Is(err, context.DeadlineExceeded) || result.State != "" || ProxyDelayControllerUnavailable(err) {
		t.Fatalf("caller deadline became test result: %+v %v", result, err)
	}
}

func TestProxyDelayHistoryIsScopedToURLAndNotExported(t *testing.T) {
	raw := `{"type":"Socks5","history":[{"time":"2026-01-01T00:00:00Z","delay":88}],"extra":{"https://probe.test/a?key=private":{"history":[{"time":"2026-01-01T00:00:00Z","delay":50}]},"https://probe.test/b":{"history":[{"time":"2026-01-01T00:00:00Z","delay":10}]}}}`
	var proxy Proxy
	testutil.NoError(t, json.Unmarshal([]byte(raw), &proxy))
	if history := proxy.DelayByURL["https://probe.test/b"].History; len(history) != 1 ||
		history[0].Delay != 10 || len(proxy.History) != 1 || proxy.History[0].Delay != 88 {
		t.Fatalf("per-URL histories lost identity: %+v", proxy)
	}
	export, err := json.Marshal(proxy)
	if err != nil || strings.Contains(string(export), "private") || strings.Contains(string(export), "probe.test") {
		t.Fatalf("download targets leaked into exported metadata: %s %v", export, err)
	}
}

func TestGroupsFollowConfigurationOrderAndKeepHiddenMetadata(t *testing.T) {
	var proxies map[string]Proxy
	testutil.NoError(t, json.Unmarshal([]byte(`{
		"Alpha":{"type":"Selector","all":["HK"]},
		"GLOBAL":{"type":"Selector","all":["Alpha"],"hidden":true},
		"Mike":{"type":"URLTest","all":["HK"],"hidden":true},
		"Zulu":{"type":"Selector","all":["Mike"],"hidden":false},
		"HK":{"type":"Shadowsocks"}
	}`), &proxies))
	groups := ProxyGroups(proxies)
	OrderGroups(groups, []string{"Zulu", "removed", "Mike", "Alpha"})
	var names, listed []string
	for _, group := range groups {
		names = append(names, group.Name)
		if group.Listed() {
			listed = append(listed, group.Name)
		}
	}
	if !reflect.DeepEqual(names, []string{"Zulu", "Mike", "Alpha", "GLOBAL"}) || !reflect.DeepEqual(listed, []string{"Zulu", "Alpha", "GLOBAL"}) {
		t.Fatalf("order=%v listed=%v", names, listed)
	}
}
