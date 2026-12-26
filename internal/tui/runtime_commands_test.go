package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/panels/providers"
)

func pinListSource(s *app.Snapshot, generation string) app.ConfigSource {
	s.Generation = generation
	s.Service.PID, s.Service.StartTimestampMonotonic = 77, 1000
	s.Source = app.ConfigSource{Installation: "fixture", Generation: generation, PID: s.Service.PID, Started: s.Service.StartTimestampMonotonic}
	return s.Source
}

func TestRuntimeCommandsCarryTheDisplayedSource(t *testing.T) {
	t.Run("select", func(t *testing.T) {
		m, b := proxiesModel(t, 160, 40)
		defer m.stopRuntime()
		pinListSource(&m.snapshot, "A")
		want := m.snapshot.ProxySelection("PROXY", "HK 01")
		m.syncProxies()
		setProxyTestGroup(&m, "PROXY")
		queued := m.selectProxyMember(m.snapshot.Groups[0], "HK 01")
		pinListSource(&m.snapshot, "B")
		actionCmd(t, queued)()
		if b.selection != want || b.selections != 1 {
			t.Fatalf("queued selection used %+v, want %+v", b.selection, want)
		}
	})
	for _, kind := range []providers.Kind{providers.Rules, providers.Proxies} {
		t.Run(string(kind), func(t *testing.T) {
			m, b := proxyProviderPanelModel(t)
			defer m.providers.Stop()
			m.closeProviders()
			m.page = string(kind)
			want := pinListSource(&m.snapshot, "A")
			b.snapshot = m.snapshot
			m.updateProviders(m.openProviders(kind)())
			name := b.proxies[0].Name
			if kind == providers.Rules {
				name = b.rules[0].Name
			}
			m.focus = "provider.update." + name
			m.layout()
			findTarget(t, m, m.focus)
			queued, _ := m.handleKey(special(tea.KeyEnter))
			if queued == nil {
				t.Fatal("no provider update queued")
			}
			pinListSource(&m.snapshot, "B")
			queued()
			if b.lastUpdateSource != want || len(b.updates) != 1 {
				t.Fatalf("queued provider update used %+v, want %+v", b.lastUpdateSource, want)
			}
		})
	}
}

func TestProviderSourceDetectsReusedPID(t *testing.T) {
	m, _ := proxyProviderPanelModel(t)
	defer m.providers.Stop()
	before := m.providerFrame().Source
	m.snapshot.Service.StartTimestampMonotonic++
	if before == m.providerFrame().Source {
		t.Fatal("provider panel retained a reused PID")
	}
}
