package tui

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/panels/providers"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func TestProxiesRecoverNestedViewAfterDirectoryReadFails(t *testing.T) {
	for _, result := range []string{"same directory", "reordered members", "group removed", "empty directory", "new process"} {
		t.Run(result, func(t *testing.T) {
			m, backend := proxiesModel(t, 100, 16)
			for i := range 30 {
				m.snapshot.Groups[1].All = append(m.snapshot.Groups[1].All, fmt.Sprintf("Extra %02d", i))
			}
			m.focus = "node.0.0"
			m.rememberPageView()
			m, _ = update(m, key("o"), special(tea.KeyEnd))
			location := m.proxyFrame().Location()
			if location.Group != "AUTO" || location.Identity.Node != "Extra 29" || location.Scroll == 0 || len(m.proxies.History) != 1 {
				t.Fatalf("invalid scrolled nested fixture: %+v", location)
			}
			healthy := m.snapshot
			unavailable := healthy
			unavailable.APIError = "fixture directory read failed"
			unavailable.Groups, unavailable.Proxies, unavailable.ProxyMembers = nil, nil, nil
			// Other API reads may fail in the same snapshot despite a live process.
			unavailable.Mode.Actual, unavailable.RunningVersion = "", ""
			for range 2 {
				m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: unavailable})
				if !hasAction(m.targets, "proxies.retry") || m.proxyFrame().Ready() || hasAction(m.targets, location.Focus) {
					t.Fatal("unreadable inventory did not show retry and hide the member")
				}
				for _, input := range []string{"o", "s", "t", "T"} {
					var cmd tea.Cmd
					m, cmd = update(m, key(input))
					if cmd != nil || m.busy || len(m.proxies.Latency.Runs) != 0 {
						t.Fatalf("%s on unreadable inventory started a service or latency operation", input)
					}
				}
			}
			switch result {
			case "reordered members":
				members := healthy.Groups[1].All
				n := len(members)
				members[n-1], members[n-2] = members[n-2], members[n-1]
			case "group removed":
				healthy.Groups = slices.DeleteFunc(healthy.Groups, func(g controller.Group) bool { return g.Name == "AUTO" })
				delete(healthy.Proxies, "AUTO")
			case "empty directory":
				healthy.Groups, healthy.Proxies = nil, map[string]controller.Proxy{}
			case "new process":
				healthy.Service.PID++
			}
			m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: healthy})
			if !m.proxyFrame().Ready() || backend.selections != 0 {
				t.Fatal("recovering the directory must only resume browsing")
			}
			switch result {
			case "same directory", "reordered members":
				got := m.proxyFrame().Location()
				if got.Identity.Node != location.Identity.Node || got.Group != location.Group || got.Scroll != location.Scroll || len(m.proxies.History) != 1 || !reflect.DeepEqual(got.Expanded, location.Expanded) {
					t.Fatalf("lost nested location after recovery: got %+v, want %+v", got, location)
				}
				m, _ = update(m, special(tea.KeyEscape))
				if m.focus != "node.0.0" || len(m.proxies.History) != 0 {
					t.Fatal("recovery lost the return path")
				}
			case "group removed":
				if m.proxies.ActiveGroup != "PROXY" || m.focus != "node.0.0" || len(m.proxies.History) != 0 {
					t.Fatalf("removed group did not return to its parent: %s %s", m.proxies.ActiveGroup, m.focus)
				}
			default:
				if m.proxies.ActiveGroup != "" || len(m.proxies.History) != 0 || len(m.proxies.Expanded) != 0 {
					t.Fatal("carried the old directory into an empty or replaced instance")
				}
			}
		})
	}
}

func TestProxiesRecoverLocationAfterLeavingSearchDuringDirectoryFailure(t *testing.T) {
	m, _ := proxiesModel(t, 160, 28)
	m.focus = "node.0.0"
	m.rememberPageView()
	m, _ = update(m, key("o"))
	m.focus = "node.1.2"
	m.layout()
	original := m.proxyFrame().Location()
	m, _ = update(m, key("/"), paste("HK"), special(tea.KeyEnter))
	healthy := m.snapshot
	unavailable := healthy
	unavailable.APIError = "fixture directory read failed"
	unavailable.Groups, unavailable.Proxies, unavailable.ProxyMembers = nil, nil, nil
	m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: unavailable})
	m, _ = update(m, key("5"))
	if m.page != "rules" {
		t.Fatal("could not leave the unavailable proxy page")
	}
	focus := m.focus
	m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: healthy})
	if m.page != "rules" || m.focus != focus {
		t.Fatal("background directory recovery took keyboard focus")
	}
	m.navigate("proxies")
	m.layout()
	if m.proxies.SearchReturn != nil || !reflect.DeepEqual(m.proxyFrame().Location(), original) || len(m.proxies.History) != 1 {
		t.Fatalf("return from Rules lost the pre-search location: got %+v, want %+v", m.proxyFrame().Location(), original)
	}
}

func TestProxiesDirectoryRecoveryPreservesProviderPanel(t *testing.T) {
	m, _ := proxyProviderPanelModel(t)
	m.closeProviders()
	m.height = 20
	m.focus = "node.0.0"
	m.rememberPageView()
	m, _ = update(m, key("o"))
	healthy := m.snapshot
	unavailable := healthy
	unavailable.APIError = "fixture directory read failed"
	unavailable.Groups, unavailable.Proxies, unavailable.ProxyMembers = nil, nil, nil
	m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: unavailable})
	request := m.openProviders(providers.Proxies)
	if request == nil {
		t.Fatal("an independent directory failure disabled providers")
	}
	m, _ = update(m, request())
	m, _ = update(m, special(tea.KeyEnd))
	focus := m.focus
	last := findTarget(t, m, focus)
	if !strings.HasPrefix(focus, "provider.row.") || hasAction(m.targets, "provider.row.proxy-0-中文") {
		t.Fatalf("invalid scrolled provider fixture: focus=%q", focus)
	}
	m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: healthy})
	if !m.providersOpen || m.focus != focus || findTarget(t, m, focus) != last {
		t.Fatal("recovering the background directory interrupted the provider panel")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.providersOpen || m.focus != "proxies.providers" || m.proxies.ActiveGroup != "AUTO" || len(m.proxies.History) != 1 {
		t.Fatal("closing the restored provider panel lost its opener or nested group")
	}
}
