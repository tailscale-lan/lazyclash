package tui

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/traffic"
)

// One application session owns all four live sources. Pages only read this
// cache; navigation, overlays and ordinary foreground jobs do not reconnect it.
type runtimeState struct {
	snapshot                  app.RuntimeSnapshot
	history                   traffic.History
	generation, instance      uint64
	source                    app.ConfigSource // Last ready heartbeat, independent of the full snapshot.
	sourceAt                  time.Time
	listsStale                bool
	active, pending, received bool
	refreshNeeded             bool
	cancel                    context.CancelFunc
	task                      *runtimeTask
	retryAt                   time.Time
	ctx                       context.Context
	updates                   <-chan app.RuntimeEvent
	observed                  map[app.RuntimeSource]time.Time
}

// Either the command or cancellation claims responsibility for done. Commands
// that were returned to Bubble Tea but never executed must not block a retry.
type runtimeTask struct {
	claimed  atomic.Bool
	done     chan struct{}
	previous <-chan struct{}
}

func (task *runtimeTask) finish() {
	if task.previous != nil {
		select {
		case <-task.previous:
		default:
			// A cancelled queued command must carry its predecessor's cleanup
			// barrier, so another rapid retry cannot overtake that predecessor.
			go func() { <-task.previous; close(task.done) }()
			return
		}
	}
	close(task.done)
}

type runtimeResultMsg struct {
	generation uint64
	events     []app.RuntimeEvent
}

type runtimeEndedMsg struct {
	generation uint64
	err        error
}

type runtimeRetryMsg struct{ generation uint64 }

func (m *Model) stopRuntime() {
	if m.runtime.cancel != nil {
		m.runtime.cancel()
		m.runtime.cancel = nil
	}
	if m.runtime.active {
		m.runtime.generation++
	}
	if task := m.runtime.task; task != nil && task.claimed.CompareAndSwap(false, true) {
		task.finish()
	}
	m.runtime.active, m.runtime.pending = false, false
	m.logs.StopFeed()
}

func (m *Model) syncRuntime() tea.Cmd {
	if !m.runtime.active {
		m.runtime.history.ObserveSnapshot(m.snapshot)
	}
	if m.quitting || m.ctx.Err() != nil {
		m.stopRuntime()
		return nil
	}
	if m.runtime.refreshNeeded && !m.busy && m.statusCancel == nil {
		return m.refreshCoreStatus()
	}
	if m.runtime.active {
		return nil
	}
	if !m.snapshotReady {
		return nil
	}
	if !m.runtime.retryAt.IsZero() && time.Now().Before(m.runtime.retryAt) {
		return nil
	}
	// Once started, stay subscribed even while stopped so the central owner can
	// detect a restart. A Logs visit also gives unavailable cores a diagnostic.
	if !m.snapshot.Installed && m.page != "logs" && m.runtime.task == nil {
		return nil
	}
	m.runtime.generation++
	m.runtime.instance = 0
	m.runtime.observed = make(map[app.RuntimeSource]time.Time)
	ctx, cancel := context.WithCancel(m.ctx)
	updates := make(chan app.RuntimeEvent, 128)
	previousTask := m.runtime.task
	task := &runtimeTask{done: make(chan struct{})}
	if previousTask != nil {
		task.previous = previousTask.done
	}
	m.runtime.active, m.runtime.pending = true, true
	m.runtime.cancel, m.runtime.ctx, m.runtime.updates = cancel, ctx, updates
	m.runtime.task, m.runtime.retryAt = task, time.Time{}
	id, backend := m.runtime.generation, m.backend
	run := func() tea.Msg {
		if !task.claimed.CompareAndSwap(false, true) {
			return nil
		}
		defer task.finish()
		defer close(updates)
		if previousTask != nil {
			select {
			case <-previousTask.done:
			case <-ctx.Done():
				return nil
			}
		}
		if ctx.Err() != nil {
			return nil
		}
		// StreamRuntime owns endpoint retries and the one shared process watcher.
		err := backend.StreamRuntime(ctx, func(event app.RuntimeEvent) {
			select {
			case updates <- event:
			case <-ctx.Done():
			}
		})
		if ctx.Err() != nil {
			return nil
		}
		if err == nil {
			err = errors.New("Runtime monitoring ended unexpectedly; reconnecting")
		}
		return runtimeEndedMsg{generation: id, err: err}
	}
	return tea.Batch(run, waitRuntime(ctx, id, updates))
}

// Endpoint failures are retried by the application. This path handles only an
// unexpected end of the entire session, and leaves one guarded retry scheduled.
func (m *Model) acceptRuntimeEnded(msg runtimeEndedMsg) tea.Cmd {
	if !m.runtime.active || msg.generation != m.runtime.generation {
		return nil
	}
	m.stopRuntime()
	now := time.Now()
	err := msg.err
	if err == nil {
		err = errors.New("Runtime monitoring ended unexpectedly; reconnecting")
	}
	previous := m.runtime.snapshot
	m.runtime.snapshot = app.RuntimeSnapshot{
		State: "unavailable", Service: previous.Service, RunningVersion: previous.RunningVersion,
		ObservedAt: now, Error: err.Error(), Diagnostic: err,
	}
	m.runtime.received = true
	m.runtime.history.Observe(m.runtime.snapshot, now)
	m.overview.PauseTraffic()
	m.observeConnections(now)
	clearTUNObservation(&m.snapshot)
	m.runtime.observed[app.RuntimeStatus] = now
	m.snapshot.APIError, m.snapshot.APIDiagnostic = err.Error(), err
	m.logs.StartReconnect(err)
	m.runtime.retryAt = now.Add(time.Second)
	id := m.runtime.generation
	return tea.Tick(time.Until(m.runtime.retryAt), func(time.Time) tea.Msg { return runtimeRetryMsg{generation: id} })
}

// Drain a bounded batch without merging traffic or log events: every real
// observation reaches its history even when redraw notifications are batched.
func waitRuntime(ctx context.Context, generation uint64, updates <-chan app.RuntimeEvent) tea.Cmd {
	return func() tea.Msg {
		result := runtimeResultMsg{generation: generation}
		select {
		case <-ctx.Done():
			return nil
		case event, ok := <-updates:
			if !ok {
				return nil
			}
			result.events = append(result.events, event)
		}
		for len(result.events) < 32 {
			select {
			case event, ok := <-updates:
				if !ok {
					return result
				}
				result.events = append(result.events, event)
			default:
				return result
			}
		}
		return result
	}
}

// A steady log stream only changes the hidden log buffer. Handshakes, errors,
// mixed batches and pending lifecycle work still use normal reconciliation.
func (m *Model) backgroundLogBatch(msg runtimeResultMsg) bool {
	r := &m.runtime
	if m.page == "logs" || !r.active || !r.received || r.pending || r.refreshNeeded ||
		r.snapshot.State != "ready" || !m.logs.Feed().Live || m.quitting || m.ctrlQuit.waiting ||
		m.ctx.Err() != nil || r.generation != msg.generation || len(msg.events) == 0 {
		return false
	}
	for _, e := range msg.events {
		if e.Source != app.RuntimeLogs || e.Instance != r.instance || e.Connected || e.Err != nil || e.Log == nil {
			return false
		}
	}
	return true
}

func (m *Model) acceptRuntime(msg runtimeResultMsg) tea.Cmd {
	if !m.runtime.active || msg.generation != m.runtime.generation {
		return nil
	}
	var refresh tea.Cmd
	previousRecovery := m.logs.Feed().RecoveryUntil
	for _, event := range msg.events {
		if m.acceptRuntimeEvent(event) {
			m.runtime.refreshNeeded = true
		}
	}
	if m.runtime.refreshNeeded && !m.busy && m.statusCancel == nil {
		refresh = m.refreshCoreStatus()
	}
	return tea.Batch(waitRuntime(m.runtime.ctx, m.runtime.generation, m.runtime.updates), refresh, m.logs.RecoveryExpiry(previousRecovery))
}

// Returns true only for a service transition that needs a full settings/profile
// refresh. Per-source failures never erase another source's successful values.
func (m *Model) acceptRuntimeEvent(event app.RuntimeEvent) bool {
	now := time.Now()
	at := event.ObservedAt
	if at.IsZero() {
		at = now
	}
	if at.After(now) {
		return false
	}
	if event.Source == app.RuntimeStatus {
		// The foreground action can finish its service read while an older
		// heartbeat is still queued in the runtime stream.
		if event.Instance < m.runtime.instance || at.Before(m.snapshot.ServiceObservedAt) {
			return false
		}
	} else if event.Instance != m.runtime.instance {
		return false
	}
	// Handshakes report connectivity, not an observed metric. In particular a
	// reconnection must not advance the connections clock for an old snapshot.
	if event.Connected {
		if event.Source == app.RuntimeLogs {
			m.logs.Connected(now)
		}
		return false
	}
	if last := m.runtime.observed[event.Source]; !last.IsZero() && !at.After(last) {
		return false
	}
	if m.runtime.observed == nil {
		m.runtime.observed = make(map[app.RuntimeSource]time.Time)
	}
	m.runtime.observed[event.Source] = at
	m.runtime.pending, m.runtime.received = false, true
	s := &m.runtime.snapshot
	switch event.Source {
	case app.RuntimeStatus:
		previous := *s
		previousService := m.snapshot.Service
		current := event.Snapshot
		if event.Err != nil {
			current = app.RuntimeSnapshot{State: "unavailable", Error: event.Err.Error(), Diagnostic: event.Err}
		}
		reconcileRuntime(&current, &m.snapshot)
		changed := event.Instance != m.runtime.instance
		instanceChanged := changed && m.runtime.instance != 0
		idle := current.State == "stopped" || current.State == "uninstalled"
		invalidate := false
		if current.State == "ready" {
			invalidate = m.observeListSource(event, at)
		} else if instanceChanged || idle && previous.State != current.State {
			m.discardRuntimeLists()
		}
		if changed || current.State != "ready" {
			*s = current
			m.runtime.instance = event.Instance
			// A new process must not inherit another process's ordering watermarks.
			m.runtime.observed = map[app.RuntimeSource]time.Time{app.RuntimeStatus: at}
			m.observeConnections(at)
		} else {
			s.State, s.Service, s.Error, s.Diagnostic = current.State, current.Service, current.Error, current.Diagnostic
			s.Generation = current.Generation
			if current.RunningVersion != "" {
				s.RunningVersion = current.RunningVersion
			}
		}
		s.ObservedAt = at
		if current.Service.State != "" {
			m.snapshot.Service = current.Service
			m.snapshot.ServiceError, m.snapshot.ServiceDiagnostic = "", nil
		} else if current.State == "unavailable" || current.State == "unsupported" {
			m.snapshot.ServiceError, m.snapshot.ServiceDiagnostic = current.Error, current.Diagnostic
		}
		if current.State == "ready" || current.State == "stopped" {
			m.snapshot.Installed = true
		}
		if current.State == "ready" {
			if previous.State != "ready" || previousService.State == "unknown" || m.snapshot.APIError == previous.Error {
				m.snapshot.APIError, m.snapshot.APIDiagnostic = "", nil
			}
		} else {
			m.snapshot.APIError, m.snapshot.APIDiagnostic = current.Error, current.Diagnostic
		}
		if current.State == "uninstalled" {
			m.snapshot.Installed, m.snapshot.ConfigReady, m.snapshot.Service.Active = false, false, false
		}
		m.logs.ObserveCore(changed, idle, current.State == "ready")
		if current.State != "ready" {
			m.overview.PauseTraffic()
		}
		if current.State == "stopped" {
			// These heartbeats continue after the traffic reader closes.
			m.runtime.history.Stop(now)
		} else {
			m.runtime.history.ObserveSnapshot(m.snapshot)
		}
		m.snapshot.RunningVersion = s.RunningVersion
		// The anchor is recalibrated on each ownership check; its tiny clock
		// differences must not trigger a full profile/settings read every second.
		currentService := m.snapshot.Service
		if m.runtime.listsStale && previous.State == "ready" {
			// A failed inspection can leave partial service metadata in the
			// full snapshot. Compare heartbeats to avoid a retry loop.
			previousService = previous.Service
		}
		previousService.StartedAt, currentService.StartedAt = time.Time{}, time.Time{}
		return instanceChanged || invalidate || previous.State != current.State || previousService != currentService
	case app.RuntimeVersion:
		if event.Err == nil {
			s.RunningVersion = event.Snapshot.RunningVersion
			m.snapshot.RunningVersion = s.RunningVersion
			if s.RunningVersion != "" {
				m.snapshot.HasRun = true
			}
		}
	case app.RuntimeTraffic:
		if s.State != "ready" || m.runtime.history.Stopped() {
			return false
		}
		s.Traffic, s.TrafficError, s.TrafficDiagnostic = event.Traffic, "", nil
		if event.Err != nil {
			s.Traffic, s.TrafficError, s.TrafficDiagnostic = nil, event.Err.Error(), event.Err
		}
		sample := *s
		sample.ObservedAt = at
		if m.runtime.history.Observe(sample, now) {
			m.overview.ObserveTraffic(m.runtime.history.Points(), at)
		}
	case app.RuntimeMemory:
		if s.State != "ready" {
			return false
		}
		s.Memory, s.MemoryError, s.MemoryDiagnostic = event.Memory, "", nil
		if event.Err != nil {
			s.Memory, s.MemoryError, s.MemoryDiagnostic = nil, event.Err.Error(), event.Err
		}
	case app.RuntimeConnections:
		if s.State != "ready" {
			return false
		}
		s.Connections, s.ConnectionsError, s.ConnectionsDiagnostic = event.Connections, "", nil
		if event.Err != nil {
			s.Connections, s.ConnectionsError, s.ConnectionsDiagnostic = nil, event.Err.Error(), event.Err
		} else if s.Connections != nil {
			m.connections.AllowCloseRetry(at)
		}
		// Per-connection rates use this source's timestamp, never the most recent
		// traffic/memory/status notification.
		s.ObservedAt = at
		m.observeConnections(at)
	case app.RuntimeLogs:
		m.logs.Observe(event.Log, event.Err, now)
	}
	return false
}

func (m *Model) retryRuntime() tea.Cmd {
	m.stopRuntime()
	m.runtime.retryAt = time.Time{}
	return m.syncRuntime()
}
