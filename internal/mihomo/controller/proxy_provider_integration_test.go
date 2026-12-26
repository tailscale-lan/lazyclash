package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo"
)

// This opt-in test starts an isolated unprivileged process with synthetic local
// sources. It never contacts systemd, enables TUN or reads a user's profiles.
func TestMihomoProxyProviderAPIIntegration(t *testing.T) {
	bin := integrationBinary(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if _, err := mihomo.BinaryVersion(ctx, bin); err != nil {
		t.Fatal("cannot inspect integration core executable")
	}
	var revision, requests atomic.Int32
	var percentRequests, slashRequests atomic.Int32
	unreachable, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal("cannot reserve local SOCKS failure fixture")
	}
	t.Cleanup(func() { _ = unreachable.Close() })
	go func() {
		for {
			conn, err := unreachable.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	failedSOCKSPort := unreachable.Addr().(*net.TCPAddr).Port
	const sourceSecret = "synthetic-provider-source-secret"
	const sourcePath = "/private-fixture-provider"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer "+sourceSecret {
			t.Error("provider download differed from the synthetic source request")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/yaml")
		switch r.URL.Path {
		case sourcePath + "/percent":
			percentRequests.Add(1)
			_, _ = fmt.Fprintln(w, "proxies: [{name: percent-provider-node, type: socks5, server: 127.0.0.1, port: 1}]")
			return
		case sourcePath + "/slash":
			slashRequests.Add(1)
			_, _ = fmt.Fprintln(w, "proxies: [{name: slash-provider-node, type: socks5, server: 127.0.0.1, port: 1}]")
			return
		case sourcePath:
			requests.Add(1)
		default:
			t.Error("unexpected provider source request path")
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if revision.Load() == 0 {
			_, _ = fmt.Fprintf(w, `proxies:
  - {name: old-node, type: socks5, server: 127.0.0.1, port: %d, udp: true}
  - {name: retained-node, type: socks5, server: 127.0.0.1, port: 1}
`, failedSOCKSPort)
			return
		}
		_, _ = fmt.Fprint(w, `proxies:
  - {name: new-node-a, type: socks5, server: 127.0.0.1, port: 1}
  - {name: new-node-b, type: socks5, server: 127.0.0.1, port: 2}
  - {name: retained-node, type: socks5, server: 127.0.0.1, port: 2}
`)
	}))
	t.Cleanup(server.Close)
	reserve := func() (net.Listener, int) {
		t.Helper()
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal("cannot reserve local proxy provider test port")
		}
		t.Cleanup(func() { _ = listener.Close() })
		return listener, listener.Addr().(*net.TCPAddr).Port
	}
	apiReservation, apiPort := reserve()
	mixedReservation, mixedPort := reserve()
	controller := net.JoinHostPort("127.0.0.1", strconv.Itoa(apiPort))
	const controllerSecret = "synthetic-provider-controller-secret"
	home := t.TempDir()
	source := fmt.Sprintf(`proxies:
  - {name: static-node, type: socks5, server: 127.0.0.1, port: 1}
proxy-providers:
  remote:
    type: http
    url: '%[1]s%[2]s'
    interval: 3600
    header: {Authorization: ['Bearer %[3]s']}
    health-check: {enable: false}
  local-inline:
    type: inline
    payload:
      - {name: inline-node, type: socks5, server: 127.0.0.1, port: 1}
      - {name: healthcheck, type: socks5, server: 127.0.0.1, port: 1}
      - {name: escape%%2Fnode, type: socks5, server: 127.0.0.1, port: 1}
      - {name: escape/node, type: socks5, server: 127.0.0.1, port: 2}
    health-check: {enable: false}
  escape%%2Fprovider:
    type: inline
    payload: [{name: escaped-source-node, type: socks5, server: 127.0.0.1, port: 1}]
    health-check: {enable: false}
  remote%%2Ffixture:
    type: http
    url: '%[1]s%[2]s/percent'
    proxy: DIRECT
    interval: 3600
    header: {Authorization: ['Bearer %[3]s']}
    health-check: {enable: false}
  remote/fixture:
    type: http
    url: '%[1]s%[2]s/slash'
    proxy: DIRECT
    interval: 3600
    header: {Authorization: ['Bearer %[3]s']}
    health-check: {enable: false}
proxy-groups:
  - name: PROXY
    type: select
    proxies: [DIRECT, static-node]
    use: [remote, local-inline, escape%%2Fprovider, remote%%2Ffixture, remote/fixture]
  - {name: group%%2Ffixture, type: select, proxies: [DIRECT, static-node]}
  - {name: group/fixture, type: select, proxies: [DIRECT, static-node]}
  - {name: mixed%%2F%%oops, type: select, proxies: [DIRECT, static-node]}
rules: ['MATCH,PROXY']
`, server.URL, sourcePath, sourceSecret)
	raw, err := mihomo.Build(mihomo.BuildOptions{Base: []byte(source), Controller: controller, Secret: controllerSecret, MixedPort: mixedPort})
	if err != nil {
		t.Fatal("cannot build isolated proxy provider fixture")
	}
	config := filepath.Join(home, "provider-api.yaml")
	if err := os.WriteFile(config, raw, 0600); err != nil {
		t.Fatal("cannot write isolated proxy provider fixture")
	}
	if err := mihomo.Validate(ctx, bin, config, home); err != nil {
		t.Fatal("real core rejected isolated proxy provider fixture (output withheld)")
	}
	_ = apiReservation.Close()
	_ = mixedReservation.Close()
	transport := &http.Transport{Proxy: nil}
	t.Cleanup(transport.CloseIdleConnections)
	client := Client{BaseURL: "http://" + controller, Secret: controllerSecret, HTTP: &http.Client{Transport: transport, Timeout: 2 * time.Second}}
	startIntegrationCore(t, ctx, bin, home, config, client)

	// Provider initialization can finish after controller readiness. Observe the
	// provider metadata and group membership together before testing mutation.
	// Mihomo keeps provider-owned node details out of the /proxies directory;
	// its group All fields still expose the effective provider membership.
	observe := func(count int, wantNodes, removedNodes []string) ([]ProxyProvider, map[string]Proxy) {
		t.Helper()
		readyCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		var providerOK, proxiesOK, groupsOK, remoteOK, groupOK bool
		var missing string
		for {
			providers, err := client.ProxyProviders(readyCtx)
			proxies, proxiesErr := client.Proxies(readyCtx)
			groups, groupsErr := client.Groups(readyCtx)
			providerOK, proxiesOK, groupsOK = err == nil, proxiesErr == nil, groupsErr == nil
			if err == nil && proxiesErr == nil && groupsErr == nil {
				remoteReady, groupReady := false, false
				for _, provider := range providers {
					if provider.Name == "remote" {
						remoteReady = provider.VehicleType == "HTTP" && provider.ProxyCount == count && !provider.UpdatedAt.IsZero()
					}
				}
				for _, group := range groups {
					if group.Name != "PROXY" {
						continue
					}
					groupReady = true
					missing = ""
					for _, name := range wantNodes {
						inProxyGroup := slices.Contains(proxies["PROXY"].All, name)
						if !inProxyGroup || !slices.Contains(group.All, name) {
							missing += fmt.Sprintf("%s(inProxyGroup=%t,inGroup=%t) ", name, inProxyGroup, slices.Contains(group.All, name))
						}
						groupReady = groupReady && inProxyGroup && slices.Contains(group.All, name)
					}
					for _, name := range removedNodes {
						groupReady = groupReady && !slices.Contains(proxies["PROXY"].All, name) && !slices.Contains(group.All, name)
					}
				}
				remoteOK, groupOK = remoteReady, groupReady
				if remoteReady && groupReady {
					return providers, proxies
				}
			}
			select {
			case <-readyCtx.Done():
				t.Fatalf("real proxy provider API or live proxy groups did not converge: metadata=%t proxies=%t groups=%t remote=%t members=%t missing=%s (response withheld)", providerOK, proxiesOK, groupsOK, remoteOK, groupOK, missing)
			case <-time.After(25 * time.Millisecond):
			}
		}
	}
	retainedMembers := []string{
		"retained-node", "inline-node", "healthcheck", "escape%2Fnode", "escape/node", "escaped-source-node",
		"percent-provider-node", "slash-provider-node", "static-node",
	}
	initial, proxies := observe(2, append([]string{"old-node"}, retainedMembers...), nil)
	members := ResolveProxyMembers(proxies, initial)
	checkMember := func(node, provider string) ProxyMember {
		t.Helper()
		member, ok := members.Lookup(proxies, "PROXY", node)
		if !ok || member.Provider != provider || member.Proxy.Type != "Socks5" {
			t.Fatalf("real group member metadata for %s: provider=%q type=%q available=%t", node, member.Provider, member.Proxy.Type, ok)
		}
		return member
	}
	if !checkMember("old-node", "remote").Proxy.UDP {
		t.Fatal("provider node's UDP metadata was lost")
	}
	checkMember("inline-node", "local-inline")
	checkObject := func(node, provider string) Proxy {
		t.Helper()
		member := checkMember(node, provider)
		proxy, err := client.ProxyObject(ctx, provider, node)
		if err != nil || proxy.Name != member.Proxy.Name || proxy.Type != member.Proxy.Type || proxy.ID != member.Proxy.ID {
			t.Fatalf("real controller returned the wrong named proxy metadata for %s/%s: %v", provider, node, err)
		}
		return proxy
	}
	checkObject("healthcheck", "local-inline")
	checkObject("escape%2Fnode", "local-inline")
	checkObject("escape/node", "local-inline")
	checkObject("escaped-source-node", "escape%2Fprovider")
	if _, err := client.ProxyProviderUpdatedAt(ctx, "escape%2Fprovider"); err != nil {
		t.Fatalf("could not read metadata for the escaped Provider name: %v", err)
	}
	checkObject("static-node", "")
	initialRetained := checkObject("retained-node", "remote")
	_, err = client.TestProxyDelay(ctx, "old-node", DefaultProxyDelayURL, ProxyDelayTimeout)
	var status *apiHTTPError
	if !errors.As(err, &status) || status.status != http.StatusNotFound {
		t.Fatal("ordinary delay route did not report provider-only node as missing")
	}
	delay, err := client.TestProviderProxyDelay(ctx, "remote", "old-node", DefaultProxyDelayURL, ProxyDelayTimeout)
	if err != nil || delay.State != "failed" || delay.Delay != 0 || delay.Time.IsZero() {
		t.Fatal("provider delay route did not report the isolated SOCKS connection failure")
	}
	var before time.Time
	compatible, inline := false, false
	for _, provider := range initial {
		if provider.Name == "remote" {
			before = provider.UpdatedAt
		}
		compatible = compatible || provider.VehicleType == "Compatible"
		inline = inline || (provider.Name == "local-inline" && provider.VehicleType == "Inline" && provider.ProxyCount == 4)
	}
	if !compatible || !inline {
		t.Fatal("real core did not expose Compatible and Inline provider metadata")
	}
	assertPrivate := func(providers []ProxyProvider) {
		t.Helper()
		metadata, err := json.Marshal(providers)
		if err != nil {
			t.Fatal("cannot encode provider metadata")
		}
		for _, private := range []string{server.URL, sourcePath, sourceSecret, controllerSecret, `"proxies"`, `"url"`, `"server"`, `"header"`, `"payload"`} {
			if strings.Contains(string(metadata), private) {
				t.Fatal("private proxy provider details escaped metadata boundary")
			}
		}
	}
	assertPrivate(initial)
	beforeRequests := requests.Load()
	revision.Store(1)
	if err := client.UpdateProxyProvider(ctx, "remote"); err != nil {
		t.Fatal("real proxy provider update failed (response withheld)")
	}
	fresh, proxies := observe(3, append([]string{"new-node-a", "new-node-b"}, retainedMembers...), []string{"old-node"})
	members = ResolveProxyMembers(proxies, fresh)
	checkMember("new-node-a", "remote")
	checkMember("new-node-b", "remote")
	if replaced := checkObject("retained-node", "remote"); initialRetained.ID != "" && (replaced.ID == "" || replaced.ID == initialRetained.ID) {
		t.Fatal("same-name provider replacement did not expose a new adapter identity")
	}
	if _, ok := members.Lookup(proxies, "PROXY", "old-node"); ok {
		t.Fatal("removed node still has group metadata after the provider refresh")
	}
	assertPrivate(fresh)
	if requests.Load() <= beforeRequests {
		t.Fatal("explicit provider update did not download the changed source")
	}
	for _, provider := range fresh {
		if provider.Name == "remote" && !provider.UpdatedAt.After(before) {
			t.Fatal("real proxy provider update did not advance its timestamp")
		}
	}
	settings, err := client.Configuration(ctx)
	if err != nil || settings.TUN {
		t.Fatal("isolated provider test did not retain TUN disabled")
	}
	t.Run("escaped selector", func(t *testing.T) {
		if err := client.Select(ctx, "group%2Ffixture", "static-node"); err != nil {
			t.Fatalf("could not select on the literal percent group: %v", err)
		}
		observed, err := client.Proxies(ctx)
		if err != nil || observed["group%2Ffixture"].Now != "static-node" || observed["group/fixture"].Now != "DIRECT" {
			t.Fatalf("selection did not stay on the requested group: %v", err)
		}
		for _, name := range []string{"PROXY", "group/fixture", "mixed%2F%oops"} {
			if err := client.Select(ctx, name, "static-node"); err != nil {
				t.Fatalf("could not select on the named group %q: %v", name, err)
			}
		}
	})
	t.Run("escaped Provider update", func(t *testing.T) {
		beforePercent, beforeSlash := percentRequests.Load(), slashRequests.Load()
		if err := client.UpdateProxyProvider(ctx, "remote%2Ffixture"); err != nil {
			t.Fatalf("could not update the literal percent Provider (percent=%d slash=%d): %v", percentRequests.Load()-beforePercent, slashRequests.Load()-beforeSlash, err)
		}
		if percentRequests.Load() != beforePercent+1 || slashRequests.Load() != beforeSlash {
			t.Fatalf("update fetched the wrong Provider: percent=%d slash=%d", percentRequests.Load()-beforePercent, slashRequests.Load()-beforeSlash)
		}
	})
}
