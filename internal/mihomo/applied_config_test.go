package mihomo

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestReadAppliedConfigPreservesTypedSettings(t *testing.T) {
	raw := []byte(`defaults: &defaults
  authentication: ["first:old", "second:fixture", "first:new"]
  lan-allowed-ips: ["192.0.2.1/24", "192.0.2.0/24"]
  skip-auth-prefixes: ["::1"]
  mode: GLOBAL
  tun: {enable: true}
  ipv6: no
  log-level: warning
  geodata-loader: memc
  profile: {store-fake-ip: true}
<<: *defaults
dns: {nameserver-policy: {z: first, a: second}}
`)
	got, err := ReadAppliedConfig(raw, "", GeneralSettings{})
	testutil.NoError(t, err)
	if got.Mode != "global" || !got.TUN || got.General.IPv6 != "off" || got.General.StoreFakeIP != "on" {
		t.Fatal("lost typed settings or merged fields")
	}
	if !slices.Equal(got.ProxyUsers, []string{"first:new", "second:fixture"}) || got.AccessRules.LANAllowedIPs != "192.0.2.0/24" || got.AccessRules.SkipAuthPrefixes != "::1/128" {
		t.Fatal("lost effective accounts or normalized prefixes")
	}
	want, err := (GeneralSettings{}).resolveApplied(func(v any) error { return yaml.Unmarshal(raw, v) })
	if err != nil || got.General != want {
		t.Fatalf("general settings differ from the standalone reader: %v", err)
	}
	saved := DefaultGeneralSettings()
	got, err = ReadAppliedConfig(raw, "direct", saved)
	if err != nil || got.Mode != "direct" || got.General != saved || !got.TUN {
		t.Fatalf("saved selections must take precedence: %v", err)
	}
}

func TestReadAppliedConfigKeepsProxyGroupOrder(t *testing.T) {
	raw := []byte("proxy-groups:\n  - {name: Zulu, type: select, proxies: [DIRECT]}\n  - {name: 自动, type: select, proxies: [DIRECT]}\n  - {name: Alpha, type: select, proxies: [DIRECT]}\n")
	got, err := ReadAppliedConfig(raw, "", GeneralSettings{})
	if err != nil || !slices.Equal(got.GroupNames, []string{"Zulu", "自动", "Alpha"}) {
		t.Fatalf("groups=%v err=%v", got.GroupNames, err)
	}
}

func TestReadAppliedConfigRejectsInvalidDocument(t *testing.T) {
	for name, data := range map[string]string{
		"multiple documents":      "mode: rule\n---\nmode: global",
		"duplicate nested key":    "other: {a: 1, a: 2}",
		"non-mapping":             "[direct]",
		"invalid access":          "skip-auth-prefixes: [not-a-prefix]",
		"invalid account":         "authentication: {bad: private-value}",
		"invalid mode":            "mode: false",
		"invalid general setting": "ipv6: [false]",
		"invalid tun mapping":     "tun: true",
		"quoted tun boolean":      "authentication: ['user:private-value']\ntun: {enable: 'true'}",
		"recursive alias":         "other: &recursive [*recursive]",
	} {
		t.Run(name, func(t *testing.T) {
			raw := []byte(data)
			got, err := ReadAppliedConfig(raw, "", GeneralSettings{})
			if err == nil || strings.Contains(err.Error(), "private-value") || got.ProxyUsers != nil {
				t.Fatal("accepted invalid config or exposed account data")
			}
		})
	}
}
