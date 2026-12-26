package app

import (
	"slices"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
)

func proxyDelayDirectorySnapshot() Snapshot {
	provider := controller.ProxyMember{
		Proxy:             controller.Proxy{Name: "provider-node", Type: "Socks5", ID: "provider-node-v1"},
		Provider:          "remote",
		ProviderUpdatedAt: time.Unix(100, 0),
	}
	return Snapshot{
		Generation: "generation-a",
		Service:    service.Status{PID: 42, StartTimestampMonotonic: 100},
		Source:     ConfigSource{Installation: "owned", Generation: "generation-a", PID: 42, Started: 100},
		Groups: []controller.Group{
			{Name: "main", Type: "Selector", All: []string{"leaf", "selector", "detour", "provider-node", "leaf", "ambiguous", "reject"}},
			{Name: "other", Type: "Selector", All: []string{"leaf", "provider-node", "selector"}},
			{Name: "selector", Type: "Selector", Now: "leaf", All: []string{"leaf", "backup"}},
		},
		Proxies: map[string]controller.Proxy{
			"leaf":      {Name: "leaf", Type: "Socks5", ID: "leaf-v1"},
			"backup":    {Name: "backup", Type: "Socks5", ID: "backup-v1"},
			"selector":  {Name: "selector", Type: "Selector", All: []string{"leaf", "backup"}},
			"detour":    {Name: "detour", Type: "Socks5", ID: "detour-v1", DialerProxy: "selector"},
			"ambiguous": {Name: "ambiguous", Type: "Socks5"},
			"reject":    {Name: "reject", Type: "Reject"},
		},
		ProxyMembers: controller.ProxyMembers{
			"main":  {"provider-node": provider, "ambiguous": {}},
			"other": {"provider-node": provider},
		},
	}
}

func proxyDelayDirectoryKey(t *testing.T, directory *ProxyDelayDirectory, group, member string) ProxyDelayKey {
	t.Helper()
	target, ok := directory.Target(group, member)
	if !ok {
		t.Fatalf("missing testable member %q in %q", member, group)
	}
	if !directory.Contains(target.Key()) {
		t.Fatalf("target key not recognized for member %q in %q", member, group)
	}
	return target.Key()
}

func TestProxyDelayDirectorySharesCanonicalRoutesAcrossGroups(t *testing.T) {
	snapshot := proxyDelayDirectorySnapshot()
	directory := NewProxyDelayDirectory(snapshot)
	for _, name := range []string{"leaf", "provider-node", "selector"} {
		first := proxyDelayDirectoryKey(t, directory, "main", name)
		second := proxyDelayDirectoryKey(t, directory, "other", name)
		if first != second {
			t.Fatalf("%q has separate keys across groups: %+v, %+v", name, first, second)
		}
	}
	var names []string
	for _, target := range directory.Group("main") {
		names = append(names, target.Name)
	}
	if want := []string{"leaf", "selector", "detour", "provider-node"}; !slices.Equal(names, want) {
		t.Fatalf("testable members = %v, want %v", names, want)
	}
	if _, exists := directory.Target("main", "ambiguous"); exists {
		t.Fatal("ambiguous group member resolved to a static node")
	}
}

func TestProxyDelayDirectoryUsesProviderIdentityAndUpdateFallback(t *testing.T) {
	snapshot := proxyDelayDirectorySnapshot()
	directory := NewProxyDelayDirectory(snapshot)
	original := proxyDelayDirectoryKey(t, directory, "main", "provider-node")
	provider := snapshot.ProxyMembers["main"]["provider-node"]
	provider.ProviderUpdatedAt = provider.ProviderUpdatedAt.Add(time.Second)
	snapshot.ProxyMembers["main"]["provider-node"] = provider
	if key := proxyDelayDirectoryKey(t, NewProxyDelayDirectory(snapshot), "main", "provider-node"); key != original {
		t.Fatal("provider observation time changed the key of an identified node")
	}
	provider.Proxy.ID = "provider-node-v2"
	snapshot.ProxyMembers["main"]["provider-node"] = provider
	if key := proxyDelayDirectoryKey(t, NewProxyDelayDirectory(snapshot), "main", "provider-node"); key == original {
		t.Fatal("replacement node reused the same provider key")
	}
	provider.Proxy.ID = ""
	snapshot.ProxyMembers["main"]["provider-node"] = provider
	legacy := proxyDelayDirectoryKey(t, NewProxyDelayDirectory(snapshot), "main", "provider-node")
	provider.ProviderUpdatedAt = provider.ProviderUpdatedAt.Add(time.Second)
	snapshot.ProxyMembers["main"]["provider-node"] = provider
	if key := proxyDelayDirectoryKey(t, NewProxyDelayDirectory(snapshot), "main", "provider-node"); key == legacy {
		t.Fatal("missing node ID did not fall back to the provider observation time")
	}
	provider.Provider = "second source"
	snapshot.ProxyMembers["main"]["provider-node"] = provider
	if key := proxyDelayDirectoryKey(t, NewProxyDelayDirectory(snapshot), "main", "provider-node"); key.Provider == original.Provider {
		t.Fatal("same-name node from another provider reused the original source key")
	}
}

func TestProxyDelayDirectoryReferencesAndDetoursFollowSelectedRoute(t *testing.T) {
	snapshot := proxyDelayDirectorySnapshot()
	before := NewProxyDelayDirectory(snapshot)
	leaf := proxyDelayDirectoryKey(t, before, "main", "leaf")
	selector := proxyDelayDirectoryKey(t, before, "main", "selector")
	detour := proxyDelayDirectoryKey(t, before, "main", "detour")
	if selector == leaf || detour == leaf || selector == detour {
		t.Fatal("reference, detour and leaf share the same test identity")
	}
	snapshot.Groups[2].Now = "backup"
	after := NewProxyDelayDirectory(snapshot)
	if !after.Contains(leaf) || after.Contains(selector) || after.Contains(detour) {
		t.Fatal("selection change retained a dependent route or removed an unrelated leaf")
	}
	snapshot.Groups[2].Now = "missing"
	if _, ok := NewProxyDelayDirectory(snapshot).Target("main", "detour"); ok {
		t.Fatal("broken selector remains a testable detour")
	}
	detoured := snapshot.Proxies["detour"]
	detoured.DialerProxy = "detour"
	snapshot.Proxies["detour"] = detoured
	if _, ok := NewProxyDelayDirectory(snapshot).Target("main", "detour"); ok {
		t.Fatal("cyclic detour is testable")
	}
}

func TestProxyDelayDirectoryRejectsStaleOrIncompleteSnapshots(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Snapshot)
	}{
		{"configuration", func(s *Snapshot) { s.Generation = "generation-b" }},
		{"new process", func(s *Snapshot) { s.Service.PID++ }},
		{"reused PID", func(s *Snapshot) { s.Service.StartTimestampMonotonic++ }},
		{"partial directory", func(s *Snapshot) { s.proxyDelayPartial = true }},
		{"mutation in progress", func(s *Snapshot) {
			s.proxyRevisions = map[proxyScope]proxyRevision{proxyCoreScope: {changes: 1}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := proxyDelayDirectorySnapshot()
			old := proxyDelayDirectoryKey(t, NewProxyDelayDirectory(snapshot), "main", "leaf")
			tc.change(&snapshot)
			directory := NewProxyDelayDirectory(snapshot)
			if directory.Contains(old) || len(directory.Group("main")) != 0 {
				t.Fatal("previous topology was admitted")
			}
		})
	}
}
