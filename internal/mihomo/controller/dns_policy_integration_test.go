package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestMihomoDNSPolicyOrderIntegration(t *testing.T) {
	bin := integrationBinary(t)
	if _, err := mihomo.BinaryVersion(t.Context(), bin); err != nil {
		t.Fatal(err)
	}
	// Only the proxy hostname lookup matters. Terminate the HTTP request
	// locally without forwarding anything or relying on its measured delay.
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxy.Close()
	var proxyResolver atomic.Uint32
	resolver := func(id byte) string { return dnsPolicyResolver(t, id, &proxyResolver) }
	fallback := resolver(99)
	// Both rules match both names. Use opposite priorities to detect a
	// resolver accidentally falling back to the other policy.
	source := fmt.Sprintf(`proxies: [{name: local, type: http, server: gateway.example, port: %d}]
rules: ["MATCH,DIRECT"]
rule-providers:
  z: {type: inline, behavior: domain, payload: [fixture.example, gateway.example]}
  a: {type: inline, behavior: domain, payload: [fixture.example, gateway.example]}
dns:
  enable: true
  use-hosts: false
  use-system-hosts: false
  nameserver: [%s]
  proxy-server-nameserver: [%s]
`, proxy.Listener.Addr().(*net.TCPAddr).Port, fallback, fallback)
	z := "    rule-set:z: [" + resolver(10) + "]\n"
	a := "    rule-set:a: [" + resolver(20) + "]\n"
	override := fmt.Sprintf(`dns:
  nameserver-policy:
    rule-set:z: [%s]
  proxy-server-nameserver-policy:
    rule-set:a: [%s]
`, resolver(30), resolver(40))
	for _, tc := range []struct {
		name, policy, proxyPolicy, override, want string
		wantProxyResolver                         uint32
	}{
		{"declared order", z + a, a + z, "", "192.0.2.10", 20},
		{"reversed order", a + z, z + a, "", "192.0.2.20", 10},
		{"preview replaces first value in place", z + a, a + z, override, "192.0.2.30", 40},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Keep the private controller socket short, including on macOS.
			home, err := os.MkdirTemp("/tmp", "lc-dns-")
			testutil.NoError(t, err)
			t.Cleanup(func() { _ = os.RemoveAll(home) })
			base := source + "  nameserver-policy:\n" + tc.policy + "  proxy-server-nameserver-policy:\n" + tc.proxyPolicy
			opts := mihomo.BuildOptions{Base: []byte(base), Secret: "synthetic-dns-secret"}
			var config []byte
			if tc.override == "" {
				config, err = mihomo.Build(opts)
			} else {
				opts.Overrides = []byte(tc.override)
				config, _, err = mihomo.BuildWithReport(opts)
			}
			testutil.NoError(t, err)
			path := filepath.Join(home, "config.yaml")
			testutil.NoError(t, os.WriteFile(path, config, 0600))
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			client := Client{UnixSocket: filepath.Join(home, mihomo.ControlSocketName)}
			proxyResolver.Store(0)
			stop := startIntegrationCore(t, ctx, bin, home, path, client)
			defer stop()
			raw, err := client.request(ctx, http.MethodGet, "/dns/query?name=fixture.example&type=A", nil)
			testutil.NoError(t, err)
			var reply struct{ Answer []struct{ Data string } }
			if json.Unmarshal(raw, &reply) != nil || len(reply.Answer) != 1 {
				t.Fatal("expected one DNS answer from the local resolver")
			}
			if got := reply.Answer[0].Data; got != tc.want {
				t.Errorf("DNS answer = %q, want %q from the first matching policy", got, tc.want)
			}
			if _, err := client.TestProxyDelay(ctx, "local", proxy.URL, ProxyDelayTimeout); err != nil {
				t.Fatal(err)
			}
			if got := proxyResolver.Load(); got != tc.wantProxyResolver {
				t.Errorf("proxy resolver = %d, want %d from the first matching policy", got, tc.wantProxyResolver)
			}
		})
	}
}

// Answer only the two fixture IN A questions. The proxy always resolves
// to loopback, so record its chosen resolver separately.
func dnsPolicyResolver(t *testing.T, id byte, proxyResolver *atomic.Uint32) string {
	t.Helper()
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	go func() {
		const question = "\x07fixture\x07example\x00\x00\x01\x00\x01"
		const gateway = "\x07gateway\x07example\x00\x00\x01\x00\x01"
		const end = 12 + len(question)
		var packet [512]byte
		for {
			n, peer, err := conn.ReadFrom(packet[:])
			if err != nil {
				return
			}
			if n < end {
				continue
			}
			ip := [4]byte{192, 0, 2, id}
			if bytes.EqualFold(packet[12:end], []byte(gateway)) {
				proxyResolver.Store(uint32(id))
				ip = [4]byte{127, 0, 0, 1}
			} else if !bytes.EqualFold(packet[12:end], []byte(question)) {
				continue
			}
			// Echo the ID and question, drop any EDNS options, and return
			// one A record pointing to the name at offset 12.
			copy(packet[2:12], []byte{0x81, 0x80, 0, 1, 0, 1, 0, 0, 0, 0})
			answer := append(packet[:end], 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 10, 0, 4)
			answer = append(answer, ip[:]...)
			if _, err := conn.WriteTo(answer, peer); err != nil {
				return
			}
		}
	}()
	return "udp://" + conn.LocalAddr().String()
}
