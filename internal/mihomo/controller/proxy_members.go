package controller

import (
	"slices"
	"strings"
	"time"
)

// ProxyMember identifies a group member and, for a provider node, its source.
type ProxyMember struct {
	Proxy             Proxy
	Provider          string
	ProviderUpdatedAt time.Time `json:"-"`
}

// ProxyMembers records the group-specific overrides to the /proxies directory.
// An empty override means the controller did not identify a unique member.
type ProxyMembers map[string]map[string]ProxyMember

func (members ProxyMembers) Lookup(proxies map[string]Proxy, group, node string) (ProxyMember, bool) {
	if member, ok := members[group][node]; ok {
		return member, member.Proxy.Type != ""
	}
	proxy, ok := proxies[node]
	return ProxyMember{Proxy: proxy}, ok
}

// ResolveProxyMembers supplements /proxies with the metadata of live members.
// A group reports names only, so a name found in multiple providers cannot be
// assigned to an arbitrary provider. Compatible sources record static members.
func ResolveProxyMembers(proxies map[string]Proxy, providers []ProxyProvider) ProxyMembers {
	compatible := make(map[string][]string)
	candidates := make(map[string][]ProxyMember)
	for _, provider := range providers {
		if strings.EqualFold(provider.VehicleType, "Compatible") {
			for _, proxy := range provider.Proxies {
				compatible[provider.Name] = append(compatible[provider.Name], proxy.Name)
			}
			continue
		}
		seen := make(map[string]bool)
		for _, proxy := range provider.Proxies {
			// The provider's named API uses the first occurrence of a name.
			if seen[proxy.Name] {
				continue
			}
			seen[proxy.Name] = true
			candidates[proxy.Name] = append(candidates[proxy.Name], ProxyMember{
				Proxy:             proxy,
				Provider:          provider.Name,
				ProviderUpdatedAt: provider.UpdatedAt,
			})
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	members := make(ProxyMembers)
	for name, group := range proxies {
		if !group.IsGroup() {
			continue
		}
		static := compatible[name]
		// Mihomo builds its implicit GLOBAL group from the reserved default source.
		if name == "GLOBAL" && len(static) == 0 && slices.Equal(group.All, compatible["default"]) {
			static = group.All
		}
		counts := make(map[string]int, len(group.All))
		for _, node := range group.All {
			counts[node]++
		}
		for node, occurrences := range counts {
			sources := candidates[node]
			if len(sources) == 0 {
				continue
			}
			member := ProxyMember{}
			if proxy, ok := proxies[node]; ok && slices.Contains(static, node) {
				// Static members come first. A type filter can remove the static
				// entry while keeping a different-type node of the same name.
				otherTypes := 0
				for _, source := range sources {
					if !strings.EqualFold(source.Proxy.Type, proxy.Type) {
						otherTypes++
					}
				}
				if occurrences > otherTypes {
					continue
				}
			} else if len(sources) == 1 && (len(group.All) != 1 || group.emptyFallback != node) {
				// An empty or fully filtered group reports only its fallback name.
				// A same-named node from an unrelated Provider is not evidence.
				member = sources[0]
			}
			if members[name] == nil {
				members[name] = make(map[string]ProxyMember)
			}
			members[name][node] = member
		}
	}
	return members
}
