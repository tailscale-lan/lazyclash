package app

import (
	"context"
	"maps"
	"sync"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

// Mutable proxy objects can change without a new configuration generation.
// Each operation can check just the revisions involved in its observation.
type proxyScope struct{ kind, name string }

type proxyRevision struct {
	version uint64
	changes int
}

type proxyMutations struct {
	mu      sync.Mutex
	sources map[proxyScope]proxyRevision
}

var proxyCoreScope = proxyScope{}

// The revision mutex only protects the counters and is released before I/O.
func (a *App) beginProxyChange(scope proxyScope) func() {
	m := &a.proxyMutations
	advance := func(delta int) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.sources == nil {
			m.sources = make(map[proxyScope]proxyRevision)
		}
		if scope == proxyCoreScope && delta > 0 {
			for key, revision := range m.sources {
				if key != proxyCoreScope && revision.changes == 0 {
					delete(m.sources, key)
				}
			}
		}
		revision := m.sources[scope]
		revision.version++
		revision.changes += delta
		m.sources[scope] = revision
	}
	advance(1)
	return func() { advance(-1) }
}

func (a *App) proxyRevisions() map[proxyScope]proxyRevision {
	m := &a.proxyMutations
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.sources)
}

func (m *proxyMutations) currentLocked(scope proxyScope, version uint64) bool {
	r := m.sources[scope]
	return r.changes == 0 && r.version == version
}

type proxyMemberIdentity struct {
	Name, Provider, ID string
	Updated            time.Time
	ProviderRevision   uint64
}

func memberIdentity(name string, member controller.ProxyMember, version uint64) proxyMemberIdentity {
	id := proxyMemberIdentity{Name: name, Provider: member.Provider, ID: member.Proxy.ID, ProviderRevision: version}
	if id.ID == "" {
		id.Updated = member.ProviderUpdatedAt.UTC()
	}
	return id
}

// Observe a named adapter once. Older cores omit its ID, so use the provider
// update time when available. Route checks may also need the live selection
// or dialer, even for an adapter without an ID.
func (id proxyMemberIdentity) observe(ctx context.Context, client controller.Client, needRoute bool) (controller.Proxy, bool, error) {
	if id.Provider != "" && !id.Updated.IsZero() {
		updated, err := client.ProxyProviderUpdatedAt(ctx, id.Provider)
		if err != nil || !updated.Equal(id.Updated) {
			return controller.Proxy{}, false, err
		}
	}
	if id.ID == "" && !needRoute {
		return controller.Proxy{}, true, nil
	}
	object, err := client.ProxyObject(ctx, id.Provider, id.Name)
	return object, err == nil && (id.ID == "" || object.ID == id.ID), err
}
