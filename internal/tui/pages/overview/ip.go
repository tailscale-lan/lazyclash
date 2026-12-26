package overview

import (
	"context"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/netprobe"
)

type ipState struct {
	info            netprobe.IPInfo
	loading, failed bool
	checkedAt       time.Time
	request         uint64
	cancel          context.CancelFunc
}

type IPResult struct {
	request uint64
	info    netprobe.IPInfo
	err     error
}

func ProxyAvailable(s app.Snapshot) bool {
	return s.Installed && s.Service.Active && s.Service.State == "active" && s.ServiceError == "" &&
		(s.MixedPort > 0 || s.RuntimeSettings.HTTPPort > 0 || s.RuntimeSettings.SOCKSPort > 0)
}

type proxyRoute struct {
	pid                   int
	started               uint64
	profile, recipe, mode string
	groups                []controller.Group
	groupsKnown           bool
}

// The pinned profile, mode and proxy groups come from independent reads.
func (r *proxyRoute) observeRoute(snapshot app.Snapshot) bool {
	if !ProxyAvailable(snapshot) {
		return false
	}
	changed := r.profile != snapshot.Applied || r.recipe != snapshot.AppliedRecipeHash
	if changed {
		r.profile, r.recipe = snapshot.Applied, snapshot.AppliedRecipeHash
		r.mode, r.groups, r.groupsKnown = "", nil, false
	}
	if mode := snapshot.Mode.Actual; mode != "" && snapshot.Mode.Error == "" {
		changed = changed || (r.mode != "" && r.mode != mode)
		r.mode = mode
	}
	if snapshot.APIError == "" || snapshot.Groups != nil {
		if r.groupsKnown && !slices.EqualFunc(r.groups, snapshot.Groups, func(a, b controller.Group) bool {
			return a.Name == b.Name && a.Now == b.Now
		}) {
			changed = true
		}
		r.groups, r.groupsKnown = snapshot.Groups, true
	}
	return changed
}

func (s *ipState) stop() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.loading = false
}

func (s *ipState) clearResult() {
	s.stop()
	s.info, s.checkedAt, s.failed = netprobe.IPInfo{}, time.Time{}, false
}

func (m *Model) clearLookups() {
	m.ipInfo.clearResult()
	m.websiteTests.clear()
}

func (m *Model) ObserveCore(snapshot app.Snapshot) {
	service := snapshot.Service
	if !ProxyAvailable(snapshot) || m.route.pid != service.PID || m.route.started != service.StartTimestampMonotonic {
		m.clearLookups()
		m.route = proxyRoute{pid: service.PID, started: service.StartTimestampMonotonic}
	}
}

func (m *Model) ObserveRoute(snapshot app.Snapshot) {
	m.ObserveCore(snapshot)
	if m.route.observeRoute(snapshot) {
		m.clearLookups()
	}
}

func (m *Model) SyncIP(ctx context.Context, lookup func(context.Context) (netprobe.IPInfo, error), snapshot app.Snapshot, ready, active, busy, force bool) tea.Cmd {
	m.ObserveCore(snapshot)
	s := &m.ipInfo
	if !ready || !ProxyAvailable(snapshot) {
		return nil
	}
	if !active || ctx.Err() != nil {
		s.stop()
		return nil
	}
	if busy || s.loading || (!force && !s.checkedAt.IsZero()) {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	s.cancel, s.loading = cancel, true
	s.request++
	id := s.request
	return func() tea.Msg {
		info, err := lookup(ctx)
		return IPResult{request: id, info: info, err: err}
	}
}

func (m *Model) AcceptIP(msg IPResult) {
	s := &m.ipInfo
	if !s.loading || msg.request != s.request {
		return
	}
	s.stop()
	s.checkedAt, s.failed = time.Now(), msg.err != nil
	s.info = msg.info
}

func (o View) IPRefreshAvailable() bool {
	return !o.Busy && !o.ipInfo.loading && ProxyAvailable(o.Snapshot)
}
