package tui

import (
	"errors"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// The snapshot pins the controller source before its HTTP reads. Its service
// fields can subsequently be replaced by a more recent heartbeat.
func matchesListSource(s *app.Snapshot, source app.ConfigSource) bool {
	if s.Source != (app.ConfigSource{}) {
		return s.Source == source
	}
	// A snapshot without a controller read may only have service metadata.
	return source.Installation == "" && (source.Generation == "" || source.Generation == s.Generation) &&
		source.PID == s.Service.PID && source.Started == s.Service.StartTimestampMonotonic
}

// Keep the last ready source across watcher reconnects. Ending the stream
// does not make a previously rejected configuration current again.
func (m *Model) observeListSource(event app.RuntimeEvent, at time.Time) bool {
	r := &m.runtime
	old, source := r.source, event.ConfigSource()
	if old.Installation != "" && old.Installation != source.Installation ||
		old.PID > 0 && (old.PID != source.PID || old.Started != source.Started) {
		r.history.Clear()
	}
	r.source, r.sourceAt = source, at
	if r.listsStale {
		if old == source && r.snapshot.State == "ready" {
			return false
		}
	} else if matchesListSource(&m.snapshot, source) && m.snapshot.Service.Restarts == event.Snapshot.Service.Restarts {
		return false
	}
	m.invalidateRuntimeLists()
	return true
}

func (r *runtimeState) listsObsolete(s *app.Snapshot) bool {
	if !r.sourceAt.After(s.ServiceObservedAt) || s.ServiceObservedAt.IsZero() && !r.listsStale {
		return false
	}
	return !matchesListSource(s, r.source) || r.snapshot.State == "ready" && r.snapshot.Service.Restarts != s.Service.Restarts
}

func clearRuntimeLists(s *app.Snapshot) {
	s.Groups, s.Proxies, s.ProxyMembers = nil, nil, nil
	s.ProxyMembersDiagnostic = nil
}

func (m *Model) discardRuntimeLists() {
	clearRuntimeLists(&m.snapshot)
	m.proxies.StopTests()
	m.proxies.InvalidateDirectory(true)
	m.rules.Invalidate()
	m.providers.Invalidate()
}

// A heartbeat can invalidate lists but only a matching full read can re-enable
// them. Keep live metric and log subscriptions independent of this transition.
func (m *Model) invalidateRuntimeLists() {
	m.runtime.listsStale = true
	m.snapshotReadError = nil
	m.discardRuntimeLists()
}

// A list read can discover a new source before its heartbeat. Retire any
// earlier background observation and request a full snapshot after this read.
func (m *Model) listSourceChanged() {
	m.invalidateRuntimeLists()
	m.stopCoreStatus()
	m.runtime.refreshNeeded = true
}

func (m *Model) listsStale() bool { return m.snapshotStale || m.runtime.listsStale }

func (m *Model) reconcileRuntimeLists(obsolete, wasStale bool) {
	m.snapshotReadError = nil
	switch {
	case obsolete:
		m.invalidateRuntimeLists()
		m.runtime.refreshNeeded = true
	case wasStale && m.snapshot.ServiceError != "":
		// Verify and Inspect can fail without failing the rest of Snapshot.
		err := m.snapshot.ServiceDiagnostic
		if err == nil {
			err = errors.New(m.snapshot.ServiceError)
		}
		m.invalidateRuntimeLists()
		m.listRefreshFailed(err)
	default:
		if wasStale {
			m.runtime.refreshNeeded = false
		}
		m.runtime.listsStale = false
		m.proxies.InvalidateDirectory(false)
	}
}

func (m *Model) listRefreshFailed(err error) {
	m.snapshotReadError = err
	if m.providersOpen {
		m.closeProviders()
		m.focus = "snapshot.retry"
	} else if (m.page == "rules" || m.page == "proxies") && (m.focus == "content" || listTarget(m.focus)) {
		// The failed read removed the focused row. Keep navigation, modal
		// and search focus untouched when the user has already moved away.
		m.focus = "snapshot.retry"
	}
}

func (m *Model) listEmptyState() (widget.EmptyStateOptions, bool) {
	if !m.listsStale() || m.coreListIdle() {
		return m.coreEmptyState()
	}
	if m.statusCancel != nil || m.runtime.refreshNeeded || m.busy {
		return widget.EmptyStateOptions{Title: m.tr("empty.loading")}, true
	}
	return m.initialSnapshotState(), true
}

func (m *Model) markOperationStateUnknown() {
	m.snapshotStale = true
	message := m.tr("notification.state_unknown")
	m.snapshot.ServiceError, m.snapshot.ServiceDiagnostic = message, nil
	m.snapshot.Service.State = "unknown"
	m.discardRuntimeLists()
	m.snapshot.APIError, m.snapshot.APIDiagnostic = message, nil
	clearTUNObservation(&m.snapshot)
	m.snapshot.Mode.Actual = ""
	m.snapshot.RunningVersion = ""
}
