package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/testutil"
)

// The application can explicitly configure a LAN controller. Standalone
// integration cores must only expose their synthetic API on loopback.
func integrationBuild(opts mihomo.BuildOptions) ([]byte, error) {
	if opts.Controller != "" {
		addr, err := netip.ParseAddrPort(opts.Controller)
		if err != nil || !addr.Addr().IsLoopback() {
			return nil, fmt.Errorf("integration controller must use a loopback address")
		}
	}
	return mihomo.Build(opts)
}

func TestIntegrationBuildRejectsUnsafeController(t *testing.T) {
	for _, address := range []string{"0.0.0.0:19090", "localhost:19090", "192.168.1.1:19090", "127.0.0.1:80", "127.0.0.1:17890"} {
		if _, err := integrationBuild(mihomo.BuildOptions{Base: []byte(mihomo.DefaultProfile), Controller: address, Secret: "managed-secret", MixedPort: 17890}); err == nil {
			t.Fatalf("accepted %q", address)
		}
	}
}

// This opt-in test starts an independent unprivileged core, never a systemd
// service. It uses only synthetic local inputs and does not download anything.
func TestMihomoIntegration(t *testing.T) {
	bin := integrationBinary(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	version, err := mihomo.BinaryVersion(ctx, bin)
	testutil.NoError(t, err)
	t.Logf("testing standalone Mihomo %s on %s/%s", version, runtime.GOOS, runtime.GOARCH)

	reserve := func() (net.Listener, int) {
		t.Helper()
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal("cannot reserve a local test port")
		}
		t.Cleanup(func() { _ = listener.Close() })
		return listener, listener.Addr().(*net.TCPAddr).Port
	}
	apiReservation, apiPort := reserve()
	mixedReservation, mixedPort := reserve()
	home := t.TempDir()
	write := func(name string, raw []byte) string {
		t.Helper()
		path := filepath.Join(home, name+".yaml")
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal("cannot write private integration fixture")
		}
		return path
	}
	controller := net.JoinHostPort("127.0.0.1", strconv.Itoa(apiPort))
	const secret = "synthetic-integration-secret"
	source := []byte(`mode: rule
proxies:
  - {name: fixture-node, type: socks5, server: 127.0.0.1, port: 1}
proxy-groups:
  - {name: PROXY, type: select, proxies: [DIRECT, REJECT, fixture-node]}
dns:
  enable: true
  listen: 0.0.0.0:53
  nameserver: [127.0.0.1]
  proxy-server-nameserver: [127.0.0.1]
rules: ["MATCH,PROXY"]
`)
	opts := mihomo.BuildOptions{Base: source, Controller: controller, Secret: secret, MixedPort: mixedPort}
	full, err := integrationBuild(opts)
	testutil.NoError(t, err)
	opts.GlobalOverride = []byte("dns: {ipv6: false, nameserver: [127.0.0.2]}\n")
	opts.Overrides = []byte("dns: {nameserver: [127.0.0.1]}\n")
	opts.Edits = mihomo.ConfigEdits{
		Rules: mihomo.RuleEdits{Prepend: []string{"DOMAIN,integration.invalid,REJECT"}},
		Proxies: []mihomo.OutboundEdit{{Name: "custom-node", Action: mihomo.OutboundAdd,
			Fields: map[string]any{"type": "socks5", "server": "127.0.0.1", "port": 2}}},
		Groups: []mihomo.OutboundEdit{{Name: "CUSTOM-ROUTE", Action: mihomo.OutboundAdd,
			Fields: map[string]any{"type": "select", "proxies": []any{"custom-node", "DIRECT"}}}},
	}
	patched, err := integrationBuild(opts)
	testutil.NoError(t, err)
	defaultConfig, err := integrationBuild(mihomo.BuildOptions{Base: []byte(mihomo.DefaultProfile), Controller: controller, Secret: secret, MixedPort: mixedPort})
	testutil.NoError(t, err)
	paths := make(map[string]string)
	for _, fixture := range []struct {
		name string
		raw  []byte
	}{{"full", full}, {"patched", patched}, {"default", defaultConfig}} {
		paths[fixture.name] = write(fixture.name, fixture.raw)
		// Both ports are deliberately still occupied: -t checks configuration
		// semantics, not whether listeners can actually bind at startup.
		if err := mihomo.Validate(ctx, bin, paths[fixture.name], home); err != nil {
			t.Fatalf("real core rejected %s fixture: %v", fixture.name, err)
		}
	}
	invalidPath := write("invalid", []byte("rules: [\"MATCH,missing-group\"]\n"))
	if err := mihomo.Validate(ctx, bin, invalidPath, home); err == nil {
		t.Fatal("real core accepted an unresolved rule target")
	}
	_ = apiReservation.Close()
	_ = mixedReservation.Close()

	transport := &http.Transport{Proxy: nil}
	t.Cleanup(transport.CloseIdleConnections)
	httpClient := &http.Client{Transport: transport, Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	client := Client{BaseURL: "http://" + controller, Secret: secret, HTTP: httpClient}
	stopDefault := startIntegrationCore(t, ctx, bin, home, paths["default"], client)
	mixedAddress := net.JoinHostPort("127.0.0.1", strconv.Itoa(mixedPort))
	waitIntegrationMixed(t, ctx, mixedAddress)
	if cfg, err := client.Configuration(ctx); err != nil || cfg.Mode != "rule" {
		t.Fatalf("fresh core mode: %q, error %v", cfg.Mode, err)
	}
	groups, err := client.Groups(ctx)
	testutil.NoError(t, err)
	for _, group := range groups {
		if group.Name != "GLOBAL" {
			t.Fatalf("fresh core exposed an unexpected group %q", group.Name)
		}
	}
	rules, err := client.Rules(ctx)
	if err != nil || len(rules) != 0 {
		t.Fatalf("fresh core rules: %v, error %v", rules, err)
	}
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(origin.Close)
	proxy := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(mixedPort))}
	proxyTransport := &http.Transport{Proxy: http.ProxyURL(proxy)}
	t.Cleanup(proxyTransport.CloseIdleConnections)
	throughCore := &http.Client{Transport: proxyTransport, Timeout: 2 * time.Second}
	resp, err := throughCore.Get(origin.URL)
	testutil.NoError(t, err)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("fresh core could not reach the local origin: HTTP %d", resp.StatusCode)
	}
	stopDefault()
	stop := startIntegrationCore(t, ctx, bin, home, paths["full"], client)
	configuration, err := client.Configuration(ctx)
	if err != nil || configuration.Mode != "rule" || configuration.TUN {
		t.Fatal("real core did not expose the expected runtime settings")
	}
	waitIntegrationMixed(t, ctx, mixedAddress)
	testutil.NoError(t, client.Select(ctx, "PROXY", "REJECT"))
	reload := func(path string, wantStatus int) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"path": path})
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, client.BaseURL+"/configs?force=true", bytes.NewReader(body))
		if err != nil {
			t.Fatal("cannot construct integration reload request")
		}
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("Content-Type", "application/json")
		response, err := httpClient.Do(req)
		if err != nil {
			t.Fatal("real core reload request failed")
		}
		defer response.Body.Close()
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
		if response.StatusCode != wantStatus {
			t.Fatalf("real reload returned HTTP %d, want %d (body withheld)", response.StatusCode, wantStatus)
		}
	}
	assertPatchedRules := func() {
		t.Helper()
		rules, err := client.Rules(ctx)
		if err != nil || len(rules) != 2 || rules[0].Payload != "integration.invalid" || rules[0].Proxy != "REJECT" || rules[1].Type != "Match" || rules[1].Proxy != "PROXY" {
			t.Fatal("real core rules differ from the accepted configuration")
		}
	}
	reload(paths["patched"], http.StatusNoContent)
	assertPatchedRules()
	groups, err = client.Groups(ctx)
	testutil.NoError(t, err)
	var original, added []string
	for _, group := range groups {
		switch group.Name {
		case "PROXY":
			original = group.All
		case "CUSTOM-ROUTE":
			added = group.All
		}
	}
	if !slices.Equal(original, []string{"DIRECT", "REJECT", "fixture-node"}) {
		t.Fatalf("adding a group changed the original group's members: %v", original)
	}
	if !slices.Equal(added, []string{"custom-node", "DIRECT"}) {
		t.Fatalf("Mihomo did not expose the new group with its configured members: %v", added)
	}
	assertIntegrationSelection(t, ctx, client, "REJECT")
	reload(invalidPath, http.StatusBadRequest)
	assertPatchedRules()
	outside := filepath.Join(t.TempDir(), "outside.yaml")
	if err := os.WriteFile(outside, patched, 0600); err != nil {
		t.Fatal("cannot write external-path fixture")
	}
	reload(outside, http.StatusBadRequest)
	assertPatchedRules()
	stop()
	startIntegrationCore(t, ctx, bin, home, paths["full"], client)
	assertIntegrationSelection(t, ctx, client, "REJECT")
}

func waitIntegrationMixed(t *testing.T, ctx context.Context, address string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	for {
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp4", address)
		if err == nil {
			_ = conn.Close()
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("real mixed listener is not ready")
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func integrationBinary(t *testing.T) string {
	t.Helper()
	bin := os.Getenv("LAZYCLASH_TEST_MIHOMO")
	if bin == "" {
		t.Skip("set LAZYCLASH_TEST_MIHOMO to an absolute Mihomo executable path")
	}
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("standalone core integration currently runs on Linux and macOS")
	}
	if !filepath.IsAbs(bin) {
		t.Fatal("LAZYCLASH_TEST_MIHOMO must be an absolute executable path")
	}
	// Do not inherit controller overrides, unsafe paths or post-up/down scripts
	// from a developer's own installation. t.Setenv restores them after the test.
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "CLASH_") || key == "SAFE_PATHS" || key == "SKIP_SAFE_PATH_CHECK" {
			t.Setenv(key, "")
		}
	}
	return bin
}

func TestMihomoProviderCacheIntegration(t *testing.T) {
	bin := integrationBinary(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if _, err := mihomo.BinaryVersion(ctx, bin); err != nil {
		t.Fatal(err)
	}
	var requestsA, requestsB atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		node := "from-a"
		if r.URL.Path == "/b" {
			node = "from-b"
			requestsB.Add(1)
		} else {
			requestsA.Add(1)
		}
		_, _ = fmt.Fprintf(w, "proxies: [{name: %s, type: socks5, server: 127.0.0.1, port: 1}]\n", node)
	}))
	t.Cleanup(server.Close)
	reserve := func() (net.Listener, int) {
		t.Helper()
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal("cannot reserve local provider integration ports")
		}
		t.Cleanup(func() { _ = listener.Close() })
		return listener, listener.Addr().(*net.TCPAddr).Port
	}
	apiReservation, apiPort := reserve()
	mixedReservation, mixedPort := reserve()
	controller := net.JoinHostPort("127.0.0.1", strconv.Itoa(apiPort))
	const secret = "synthetic-provider-secret"
	home := t.TempDir()
	configs := map[string]string{}
	caches := map[string]string{}
	for _, suffix := range []string{"a", "b"} {
		opts := mihomo.BuildOptions{
			Base:       []byte(fmt.Sprintf("proxy-providers: {remote: {type: http, url: '%s/%s', path: ./shared.yaml, interval: 3600}}\nproxy-groups: [{name: PROXY, type: select, proxies: [DIRECT], use: [remote]}]\nrules: ['MATCH,PROXY']\n", server.URL, suffix)),
			Controller: controller, Secret: secret, MixedPort: mixedPort,
		}
		raw, err := integrationBuild(opts)
		testutil.NoError(t, err)
		var decoded struct {
			Providers map[string]struct{ Path string } `yaml:"proxy-providers"`
		}
		testutil.NoError(t, yaml.Unmarshal(raw, &decoded))
		caches[suffix] = decoded.Providers["remote"].Path
		if caches[suffix] == "" {
			t.Fatal("provider cache path was not written")
		}
		configs[suffix] = filepath.Join(home, suffix+".yaml")
		if err := os.WriteFile(configs[suffix], raw, 0600); err != nil {
			t.Fatal("cannot write provider integration fixture")
		}
		testutil.NoError(t, mihomo.Validate(ctx, bin, configs[suffix], home))
	}
	if caches["a"] == caches["b"] {
		t.Fatal("different provider sources still share their legacy cache path")
	}
	_ = apiReservation.Close()
	_ = mixedReservation.Close()
	client := Client{BaseURL: "http://" + controller, Secret: secret}
	waitNode := func(want string) {
		t.Helper()
		readyCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		for {
			groups, err := client.Groups(readyCtx)
			if err == nil {
				for _, group := range groups {
					if group.Name != "PROXY" {
						continue
					}
					for _, node := range group.All {
						if node == want {
							return
						}
					}
				}
			}
			select {
			case <-readyCtx.Done():
				t.Fatal("core did not load the expected source's provider nodes")
			case <-time.After(25 * time.Millisecond):
			}
		}
	}
	stop := startIntegrationCore(t, ctx, bin, home, configs["a"], client)
	waitNode("from-a")
	stop()
	if requestsA.Load() == 0 {
		t.Fatal("first provider was never downloaded")
	}
	if _, err := os.Stat(filepath.Join(home, filepath.FromSlash(caches["a"]))); err != nil {
		t.Fatal("core did not create its HTTP provider cache directory and file")
	}
	startIntegrationCore(t, ctx, bin, home, configs["b"], client)
	waitNode("from-b")
	if requestsB.Load() == 0 {
		t.Fatal("new provider reused old cached nodes without contacting its source")
	}
}

func startIntegrationCore(t *testing.T, ctx context.Context, bin, home, config string, client Client) func() {
	t.Helper()
	cmd := exec.CommandContext(ctx, bin, "-d", home, "-f", config)
	// Never print core output: it may contain credentials even on test failure.
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal("cannot start independent integration core")
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		_ = cmd.Process.Signal(os.Interrupt)
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Kill()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Error("integration core did not exit after kill")
			}
		}
	}
	t.Cleanup(stop)
	readyCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for {
		if err := client.Ping(readyCtx); err == nil {
			return stop
		}
		select {
		case <-done:
			t.Fatal("integration core exited before API readiness (output withheld)")
		case <-readyCtx.Done():
			t.Fatal("integration core API readiness timed out (output withheld)")
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func assertIntegrationSelection(t *testing.T, ctx context.Context, client Client, want string) {
	t.Helper()
	groups, err := client.Groups(ctx)
	testutil.NoError(t, err)
	for _, group := range groups {
		if group.Name == "PROXY" && group.Now == want {
			return
		}
	}
	t.Fatal("real core did not retain the selected node")
}
