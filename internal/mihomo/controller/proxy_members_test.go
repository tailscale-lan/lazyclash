package controller

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestResolveProxyMembersKeepsProviderIdentityScopedToGroup(t *testing.T) {
	static := Proxy{Name: "shared", Type: "Trojan"}
	remote := Proxy{Name: "shared", Type: "Shadowsocks", ID: "provider-adapter"}
	updated := time.Date(2026, time.December, 4, 1, 0, 0, 0, time.UTC)
	proxies := map[string]Proxy{
		"shared":   static,
		"ordinary": {Type: "Selector", All: []string{"shared", "shared"}},
		"remote":   {Type: "Selector", All: []string{"shared", "ambiguous"}},
		"filtered": {Type: "Selector", All: []string{"shared"}},
		"empty":    {Type: "Selector", All: []string{"shared"}, emptyFallback: "shared"},
		"GLOBAL":   {Type: "Selector", All: []string{"shared", "shared"}},
	}
	providers := []ProxyProvider{
		{Name: "ordinary", VehicleType: "Compatible", Proxies: []Proxy{static}},
		{Name: "filtered", VehicleType: "Compatible", Proxies: []Proxy{static}},
		{Name: "default", VehicleType: "Compatible", Proxies: []Proxy{static, static}},
		{Name: "source", VehicleType: "HTTP", UpdatedAt: updated, Proxies: []Proxy{remote, {Name: "ambiguous", Type: "Socks5"}}},
		{Name: "other", VehicleType: "File", Proxies: []Proxy{{Name: "ambiguous", Type: "Vmess"}}},
	}
	members := ResolveProxyMembers(proxies, providers)
	for _, tt := range []struct {
		group, node, provider, kind string
		found                       bool
	}{
		{"ordinary", "shared", "", "Trojan", true},
		{"remote", "shared", "source", "Shadowsocks", true},
		{"filtered", "shared", "", "", false},
		{"empty", "shared", "", "", false},
		{"remote", "ambiguous", "", "", false},
		{"GLOBAL", "shared", "", "Trojan", true},
	} {
		t.Run(tt.group+"/"+tt.node, func(t *testing.T) {
			member, ok := members.Lookup(proxies, tt.group, tt.node)
			if ok != tt.found || member.Provider != tt.provider || member.Proxy.Type != tt.kind {
				t.Fatalf("member=%+v found=%v", member, ok)
			}
			if tt.provider != "" {
				if member.Proxy.ID != remote.ID || !member.ProviderUpdatedAt.Equal(updated) {
					t.Fatalf("provider observation missing: %+v", member)
				}
			} else if member.Proxy.ID != "" || !member.ProviderUpdatedAt.IsZero() {
				t.Fatalf("provider observation crossed a source boundary: %+v", member)
			}
			raw, err := json.Marshal(member)
			if err != nil || strings.Contains(string(raw), remote.ID) || strings.Contains(string(raw), "ProviderUpdatedAt") {
				t.Fatalf("unexpected provider observation in metadata JSON: %s %v", raw, err)
			}
		})
	}
}
