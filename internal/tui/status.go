package tui

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

type coreStatusMsg struct {
	generation uint64
	snapshot   app.Snapshot
	err        error
}

func (m *Model) stopCoreStatus() {
	if m.statusCancel != nil {
		// A foreground job may not return a full snapshot (e.g. a preview).
		// Resume a required read once that job has left the foreground.
		if m.listsStale() {
			m.runtime.refreshNeeded = true
		}
		m.statusCancel()
		m.statusCancel = nil
	}
	m.statusGeneration++
}

// A mutation can finish after a snapshot has started reading the directory.
// Let that read finish and ask syncRuntime for one observation after it.
func (m *Model) requestCoreRefresh() tea.Cmd {
	if m.statusCancel != nil {
		m.runtime.refreshNeeded = true
		return nil
	}
	return m.refreshCoreStatus()
}

// A failed log stream does not establish whether the process stopped. Read the
// shared snapshot without turning a background check into a blocking UI job.
func (m *Model) refreshCoreStatus() tea.Cmd {
	if m.busy {
		m.runtime.refreshNeeded = true
		return nil
	}
	m.stopCoreStatus()
	m.runtime.refreshNeeded = false
	ctx, cancel := context.WithTimeout(m.ctx, 8*time.Second)
	m.statusCancel = cancel
	id, backend := m.statusGeneration, m.backend
	return func() tea.Msg {
		defer cancel()
		s, err := backend.Snapshot(ctx)
		return coreStatusMsg{generation: id, snapshot: s, err: err}
	}
}

func (m *Model) observeCoreState(state string) tea.Cmd {
	// API events can arrive after a process exits. Only an application snapshot
	// may replace systemd state; keep at most one such observation in flight.
	if m.statusCancel != nil {
		return nil
	}
	switch state {
	case "stopped":
		clearRuntimeLists(&m.snapshot)
		if m.snapshot.Service.Active || m.snapshot.Service.State != "inactive" || m.snapshot.ServiceError != "" {
			return m.refreshCoreStatus()
		}
	case "uninstalled":
		clearRuntimeLists(&m.snapshot)
		if m.snapshot.Installed {
			return m.refreshCoreStatus()
		}
	case "ready":
		if !m.snapshot.Service.Active || m.snapshot.ServiceError != "" {
			return m.refreshCoreStatus()
		}
	}
	return nil
}

func sameRuntimeProcess(runtime *app.RuntimeSnapshot, observed *app.Snapshot) bool {
	current, previous := runtime.Service, observed.Service
	return runtime.State == "ready" && previous.Active && current.PID > 0 && current.PID == previous.PID &&
		current.StartTimestampMonotonic == previous.StartTimestampMonotonic && current.Restarts == previous.Restarts
}

func sameTUNSource(runtime *app.RuntimeSnapshot, observed *app.Snapshot) bool {
	return runtime.Service.Active && sameRuntimeProcess(runtime, observed) &&
		runtime.Generation != "" && runtime.Generation == observed.Generation
}

func clearTUNObservation(s *app.Snapshot) {
	s.TUNActual, s.TUNError = nil, ""
	s.TUNDiagnostic = nil
}

// The watcher can confirm a process, but only the listener and network worker together confirm TUN. A hot
// reload can keep the same process and version while changing its TUN state.
func reconcileRuntime(runtime *app.RuntimeSnapshot, observed *app.Snapshot) {
	if runtime.RunningVersion == "" && sameRuntimeProcess(runtime, observed) {
		runtime.RunningVersion = observed.RunningVersion
	}
	if !sameTUNSource(runtime, observed) {
		clearTUNObservation(observed)
	}
}

func (m *Model) hasNewerRuntime(s *app.Snapshot) bool {
	return !s.ServiceObservedAt.IsZero() && m.runtime.observed[app.RuntimeStatus].After(s.ServiceObservedAt)
}

// A full settings/profile read can finish after a newer live ownership check.
// Merge that newer process observation while keeping the read's profile data.
func (m *Model) adoptSnapshot(snapshot app.Snapshot) {
	wasStale := m.listsStale()
	obsolete := m.runtime.listsObsolete(&snapshot)
	if !obsolete {
		m.resolveNotificationIssue(savedProfileObservationKey)
	}
	var searchFocus pageViewState
	if m.page == "proxies" && m.proxies.SearchReturn != nil {
		// The temporary result list does not update the remembered page focus.
		searchFocus = proxyPageView(m.proxyFrame().FocusIdentity())
	}
	if m.hasNewerRuntime(&snapshot) {
		runtime := &m.runtime.snapshot
		reconcileRuntime(runtime, &snapshot)
		if runtime.Service.State != "" {
			snapshot.Service = runtime.Service
			snapshot.ServiceError, snapshot.ServiceDiagnostic = "", nil
		} else if runtime.State == "unavailable" || runtime.State == "unsupported" {
			snapshot.ServiceError, snapshot.ServiceDiagnostic = runtime.Error, runtime.Diagnostic
		}
		snapshot.ServiceObservedAt = m.runtime.observed[app.RuntimeStatus]
		snapshot.RunningVersion = runtime.RunningVersion
		if runtime.State == "ready" || runtime.State == "stopped" {
			snapshot.Installed = true
		}
		if runtime.State == "stopped" || runtime.State == "uninstalled" {
			clearRuntimeLists(&snapshot)
		}
		if runtime.State == "uninstalled" {
			snapshot.Installed, snapshot.ConfigReady = false, false
		}
	}
	if obsolete {
		clearRuntimeLists(&snapshot)
	}
	m.overview.ObserveRoute(snapshot)
	view := m.proxyFrame().ObserveDirectory(&snapshot)
	m.snapshot, m.snapshotReady, m.snapshotStale = snapshot, true, obsolete && m.snapshotStale
	if m.settings.Number.ID != "" {
		if _, _, editable := settings.NumberSetting(m.settings.Number.ID, snapshot.CoreSettings); !editable || !snapshot.Installed {
			m.settings.Number = settings.NumberEditor{}
		}
	}
	if view != nil {
		if m.pageViews == nil {
			m.pageViews = make(map[string]pageViewState)
		}
		m.pageViews["proxies"] = proxyPageView(*view)
		if m.page == "proxies" {
			m.scroll = view.Scroll
			if m.focus == "content" || m.focus == "proxies.retry" {
				m.focus = cmp.Or(m.proxyFrame().RestoreFocus(*view), "content")
			}
		}
	}
	m.reconcileRuntimeLists(obsolete, wasStale)
	if d := m.profilesUI.Drag; d.Active() && !slices.Equal(d.Order, profileview.IDs(m.snapshot.Profiles)) {
		m.cancelProfileDrag()
	}
	if searchFocus.group != "" {
		m.focus = cmp.Or(m.restoredContentFocus(searchFocus), "content")
	}
	m.syncNetworkActionFocus()
	if !m.runtime.active || !snapshot.ServiceObservedAt.IsZero() {
		m.runtime.history.ObserveSnapshot(snapshot)
	}
}

func (m *Model) acceptCoreStatus(v coreStatusMsg) {
	if v.generation == m.statusGeneration {
		if m.statusCancel != nil {
			m.statusCancel()
			m.statusCancel = nil
		}
		if v.err == nil {
			if at := v.snapshot.ServiceObservedAt; !at.IsZero() && at.Before(m.snapshot.ServiceObservedAt) {
				if m.listsStale() {
					m.runtime.refreshNeeded = true
				}
				return
			}
			m.adoptSnapshot(v.snapshot)
		} else if !errors.Is(v.err, context.Canceled) {
			clearTUNObservation(&m.snapshot)
			if m.listsStale() {
				m.listRefreshFailed(v.err)
			} else {
				m.snapshot.ServiceError = "Service status unavailable; refresh or check doctor"
			}
		}
	}
}
