package app

import (
	"fmt"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestTerminalPortIssueDoesNotInferRestrictionsFromSavedSettings(t *testing.T) {
	var saved RuntimeSettings
	saved.AllowLAN, saved.BindAddress = true, "192.0.2.1"
	saved.LANDisallowedIPs = "127.0.0.1/32"
	cfg := controller.Configuration{MixedPort: new(18789)}
	if port, _, issue := saved.observedLoopbackPorts(cfg); port != 0 || issue != 0 {
		t.Fatalf("saved restrictions presented as live observations: port=%d issue=%d", port, issue)
	}
	cfg.LANDisallowedIPs = []string{"127.0.0.1/32"}
	if _, _, issue := saved.observedLoopbackPorts(cfg); issue != TerminalAccessDenied {
		t.Fatalf("a confirmed exclusion should take priority over a saved binding: %d", issue)
	}
}

func TestRunningLoopbackPortUsesLiveBindingAndFilters(t *testing.T) {
	const local = `,"allow-lan":false,"bind-address":"192.0.2.10"`
	const external = `,"allow-lan":true,"bind-address":"192.0.2.10"`
	const permit = `,"lan-allowed-ips":["127.0.0.0/8"],"lan-disallowed-ips":null`
	const port = 18789
	for _, tc := range []struct {
		name, fields      string
		terminal, desktop int
	}{
		{"older response", "", port, -1},
		{"source filters missing", local, port, -1},
		{"deny filter missing", local + `,"lan-allowed-ips":["127.0.0.0/8"]`, port, -1},
		{"allow-lan false ignores external bind address", local + permit, port, port},
		{"live external binding", external + permit, 0, 0},
		{"live allow excludes loopback", local + `,"lan-allowed-ips":["192.0.2.0/24"],"lan-disallowed-ips":[]`, 0, 0},
		{"live deny overrides allow", local + `,"lan-allowed-ips":["127.0.0.0/8"],"lan-disallowed-ips":["127.0.0.1/32"]`, 0, 0},
		{"null allow excludes loopback", local + `,"lan-allowed-ips":null,"lan-disallowed-ips":null`, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := runningApp(t)
			serveConfigReadback(a, fmt.Sprintf(`{"mode":"rule","tun":{"enable":false},"mixed-port":%d%s}`, port, tc.fields))
			m, _, err := a.load()
			testutil.NoError(t, err)
			cfg, err := a.client(m, 0).Configuration(t.Context())
			testutil.NoError(t, err)
			if shell, desktop, _ := manifestSettings(m).observedLoopbackPorts(cfg); shell != tc.terminal || desktop != tc.desktop {
				t.Fatalf("observed shell=%d desktop=%d, want %d and %d", shell, desktop, tc.terminal, tc.desktop)
			}
			for _, check := range []struct {
				requireLive bool
				want        int
			}{{false, tc.terminal}, {true, max(0, tc.desktop)}} {
				got, err := a.runningLoopbackPortLocked(t.Context(), check.requireLive)
				if got != check.want || (err != nil) != (check.want == 0) {
					t.Fatalf("live policy required=%t: port=%d error=%v", check.requireLive, got, err)
				}
			}
		})
	}
}
