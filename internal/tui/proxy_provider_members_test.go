package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
)

func TestProxyProviderMemberCardShowsMetadataAndTestsItsNode(t *testing.T) {
	for _, width := range []int{160, 80} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, original := proxiesModel(t, width, 40)
			backend := &proxyNodeDelayFixture{proxiesPTYBackend: original}
			m.backend = backend
			const group, node = "PROXY", "台湾 / 01"
			m.snapshot.Groups[0].All[1] = node
			m.snapshot.ProxyMembers = controller.ProxyMembers{group: {
				node: {Provider: "remote", Proxy: controller.Proxy{
					Name: node, Type: "WireGuard", UDP: true,
					DelayByURL: map[string]controller.ProxyURLHistory{controller.DefaultProxyDelayURL: {History: []controller.ProxyHistory{{Time: time.Now(), Delay: 42}}}},
				}},
			}}
			prepareProxyTestDirectory(&m)
			m.proxies.Search.SetValue("wireguard")
			matches := m.proxyFrame().Members(m.snapshot.Groups[0])
			if len(matches) != 1 || matches[0] != 1 {
				t.Fatalf("provider protocol search matched %v", matches)
			}
			m.proxies.Search.Reset()
			m.layout()
			card := ansi.Strip(strings.Join(m.proxyFrame().Node(0, 1, 45).Lines, "\n"))
			for _, want := range []string{"WireGuard · UDP", " 42  \n"} {
				if !strings.Contains(card, want) {
					t.Fatalf("provider card missing %q: %q", want, card)
				}
			}
			const delayID = "proxies.delay.0.1"
			if got := m.restoredContentFocus(pageViewState{group: group, node: node, focus: delayID}); got != delayID {
				t.Fatalf("provider delay focus restored to %q", got)
			}
			m, cmd := clickTarget(t, m, delayID)
			defer m.proxies.StopTests()
			if cmd == nil {
				t.Fatal("provider test did not start")
			}
			completeProxyNodeFixture(t, &m, backend)
			if len(backend.calls) != 1 || backend.calls[0].group != group || backend.calls[0].node != node || backend.selections != 0 {
				t.Fatalf("unexpected provider actions: %+v, selections=%d", backend.calls, backend.selections)
			}
			if result := m.proxyFrame().Delay(group, node).Result; result.State != "success" || result.Delay != 57 {
				t.Fatalf("provider measurement was not displayed: %+v", result)
			}
		})
	}
}

func TestProxyProviderMemberDoesNotInheritSameNameGroupOrItsMeasurements(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	const group, node = "PROXY", "AUTO"
	member := controller.ProxyMember{Provider: "first", Proxy: controller.Proxy{Name: node, Type: "Trojan"}}
	m.snapshot.ProxyMembers = controller.ProxyMembers{group: {node: member}}
	if _, found := m.proxyFrame().Reference(group, node); found {
		t.Fatal("provider member inherited the top-level group's reference")
	}
	if _, found := m.proxyFrame().Reference("GLOBAL", node); !found {
		t.Fatal("provider member displaced a reference in another group")
	}
	if got := m.restoredContentFocus(pageViewState{group: group, node: node, focus: "proxies.reference.0.0"}); got != "node.0.0" {
		t.Fatalf("obsolete reference focus restored to %q", got)
	}
	prepareProxyTestDirectory(&m)
	direct := proxyTestTarget(t, &m, group, node).Key()
	nested := proxyTestTarget(t, &m, "ChatGPT", group).Key()
	setProxyTestMeasurement(t, &m, group, node, controller.ProxyDelay{State: "success", Delay: 30})
	if commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestNode(group, node) }) == nil {
		t.Fatal("provider member was not independently testable")
	}
	defer m.proxies.StopTests()
	late := proxyNodeTestResult(t, &m, group, node, 70)
	member.Provider = "second"
	m.snapshot.ProxyMembers[group][node] = member
	prepareProxyTestDirectory(&m)
	if proxyTestTarget(t, &m, group, node).Key() == direct || proxyTestTarget(t, &m, "ChatGPT", group).Key() == nested {
		t.Fatal("source change did not invalidate both direct and indirect routes")
	}
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.ApplyDelayUpdates([]app.ProxyDelayRunUpdate{late}) })
	if result := m.proxyFrame().Delay(group, node).Result; result.State != "" {
		t.Fatalf("an old provider's result reached a same-name node: %+v", result)
	}
}

func TestProxyProviderGroupTestsEachResolvedNameOnce(t *testing.T) {
	m, original := proxiesModel(t, 160, 40)
	backend := &proxyNodeDelayFixture{proxiesPTYBackend: original}
	m.backend = backend
	const group, node = "PROXY", "Provider node"
	m.snapshot.Groups[0].All = []string{node, node, "HK 01"}
	m.snapshot.ProxyMembers = controller.ProxyMembers{group: {
		node:    {Provider: "remote", Proxy: controller.Proxy{Name: node, Type: "Trojan"}},
		"HK 01": {},
	}}
	prepareProxyTestDirectory(&m)
	cmd := commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestGroup() })
	defer m.proxies.StopTests()
	if cmd == nil || m.proxies.Latency.Groups[group].Total != 1 {
		t.Fatal("batch did not schedule just the resolved provider node")
	}
	completeProxyNodeFixture(t, &m, backend)
	if len(backend.calls) != 1 || backend.calls[0].group != group || backend.calls[0].node != node {
		t.Fatalf("batch requested unexpected nodes: %+v", backend.calls)
	}
	if m.proxyFrame().GroupTesting(group) || m.proxyFrame().Delay(group, node).Result.Delay != 57 {
		t.Fatal("the batch did not finish with the provider measurement")
	}
}
