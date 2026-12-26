package tui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) observeConnections(at time.Time) {
	snapshot := m.runtime.snapshot
	if observed := m.runtime.observed[app.RuntimeConnections]; !observed.IsZero() {
		snapshot.ObservedAt = observed
	}
	if m.connections.Observe(snapshot, at, m.runtime.source.Installation) {
		m.hover, m.focus = "", "conn.active"
	}
	m.reconcileConnections()
}

// A foreground service read can observe a stop or replacement before the stream
// receives the corresponding status event and clears its previous sample.
func (m *Model) liveConnectionSnapshot() *controller.ConnectionSnapshot {
	sample := &m.runtime.snapshot
	if !m.runtime.received || sample.State != "ready" || sample.Connections == nil {
		return nil
	}
	if m.snapshotReady {
		if state, _ := m.corePageState(); state != "" {
			return nil
		}
		current, observed := m.snapshot.Service, sample.Service
		if current.PID > 0 && observed.PID > 0 && current.PID != observed.PID {
			return nil
		}
		if current.StartTimestampMonotonic > 0 && observed.StartTimestampMonotonic > 0 && current.StartTimestampMonotonic != observed.StartTimestampMonotonic {
			return nil
		}
	}
	return sample.Connections
}

// Pause freezes the displayed sample. Close actions still use the live one.
func (m *Model) connectionSnapshot() *controller.ConnectionSnapshot {
	return m.connections.Capture.Snapshot(m.liveConnectionSnapshot())
}

func (m *Model) reconcileConnections() {
	previousIndex := m.connections.SelectedIndex
	m.connections.Reconcile(m.filteredConnections(), m.liveConnectionSnapshot())
	if m.page == "connections" && m.connections.Detail == nil && strings.HasPrefix(m.focus, "connection.") {
		previous := m.focus
		m.focus = "content"
		if m.connections.Selected != "" {
			m.focus = "connection." + m.connections.Selected
			if previous != m.focus || previousIndex != m.connections.SelectedIndex {
				m.revealConnection()
			}
		}
	}
}

func (m *Model) detailActive() bool {
	return m.connections.DetailActive(m.liveConnectionSnapshot())
}

func (m *Model) canCloseDetail() bool {
	return !m.busy && !m.quitting && m.connections.CanCloseDetail(m.liveConnectionSnapshot())
}

func (m *Model) connectionActive(connection controller.Connection) bool {
	return connections.Active(m.liveConnectionSnapshot(), connection)
}

func (m *Model) canCloseAllConnections() bool {
	return !m.busy && !m.quitting && m.connections.CanCloseAll(m.liveConnectionSnapshot())
}

func (m *Model) canClearConnectionHistory() bool {
	return !m.busy && !m.quitting && m.connections.CanClearHistory()
}

func (m *Model) canPauseConnections() bool {
	return !m.busy && !m.quitting && !m.connections.Confirming && m.connections.Detail == nil && (m.connections.Capture.Paused() || m.connectionSnapshot() != nil)
}

func (m *Model) focusConnectionSearch() tea.Cmd {
	m.connections.Detail = nil
	m.connections.Confirming = false
	m.connections.Editing = true
	m.focus = "conn.search"
	m.scroll = 0
	return m.connections.Search.Focus()
}

func (m *Model) connectionSearchKey(k tea.KeyPressMsg) tea.Cmd {
	if step, done := widget.InputExit(k); done {
		m.connections.Editing = false
		m.connections.Search.Blur()
		m.reconcileConnections()
		if step != 0 {
			m.focus = "conn.search"
			m.cycleFocus(step)
			return nil
		}
		m.focus = "connection." + m.connections.Selected
		if m.connections.Selected == "" {
			m.focus = "conn.search"
		}
		m.revealConnection()
		return nil
	}
	var cmd tea.Cmd
	m.connections.Search, cmd = m.connections.Search.Update(k)
	m.scroll = 0
	m.reconcileConnections()
	return cmd
}

func (m *Model) connectionKey(k tea.KeyPressMsg) (bool, tea.Cmd) {
	key := k.String()
	if m.connections.Confirming {
		return true, m.connectionConfirmationKey(k)
	}
	if m.connections.Detail != nil {
		return true, m.connectionDetailKey(k)
	}
	switch {
	case shortcuts.ConnectionView.Matches(k):
		id := "conn.closed"
		if m.connections.ClosedView {
			id = "conn.active"
		}
		return true, m.connectionActivate(id)
	case shortcuts.PauseConnections.Matches(k):
		return true, m.connectionActivate("conn.pause")
	case shortcuts.Sort.Matches(k):
		return true, m.connectionActivate("conn.sort")
	case key == "S":
		return true, m.connectionActivate("conn.reverse-sort")
	case shortcuts.Search.Matches(k):
		return true, m.focusConnectionSearch()
	case shortcuts.ReviewConnection.Matches(k):
		if !m.connections.ClosedView {
			m.openSelectedConnection()
		}
		return true, nil
	}
	switch key {
	case "down", "j", "up", "k", "home", "end", "pgup", "pgdown":
		list := m.filteredConnections()
		if len(list) == 0 {
			switch key {
			case "home", "end", "pgup", "pgdown":
				// A short terminal may put the toolbar and empty state in
				// one scrollable document. Let the shell page through it.
				return false, nil
			}
			return true, nil
		}
		index := max(0, m.connections.SelectedRow(list))
		delta := 1
		g := m.viewport()
		page := max(1, g.Height/connections.RowHeight(g.Width))
		switch key {
		case "up", "k":
			delta = -1
		case "pgup":
			delta = -page
		case "pgdown":
			delta = page
		case "home":
			delta = -len(list)
		case "end":
			delta = len(list)
		}
		index = max(0, min(len(list)-1, index+delta))
		m.connections.SelectedIndex = index
		m.connections.Selected = m.connections.RowKey(list.At(index))
		m.focus = "connection." + m.connections.Selected
		m.revealConnection()
		return true, nil
	}
	return false, nil
}

func (m *Model) revealConnection() {
	if m.connections.Selected == "" {
		return
	}
	g := m.viewport()
	prefix := m.connectionBodyPrefix(g.Width, true)
	height := connections.RowHeight(g.Width)
	hit := layout.Region{Y: len(prefix.Lines) + m.connections.SelectedIndex*height, H: height}
	m.scroll = layout.RevealScroll(m.scroll, max(1, g.Height), 0, hit)
}

func (m *Model) openSelectedConnection() {
	if m.connections.Inspect(m.filteredConnections(), m.liveConnectionSnapshot()) {
		m.hover, m.focus = "", "conn.back"
	}
}

func (m *Model) selectConnectionView(id string) tea.Cmd {
	if m.connections.Confirming {
		return nil
	}
	m.connections.SelectView(id == "conn.closed")
	m.scroll, m.focus = 0, id
	m.reconcileConnections()
	return nil
}

func (m *Model) connectionActivate(id string) tea.Cmd {
	if id != "conn.search" {
		m.connections.Editing = false
		m.connections.Search.Blur()
	}
	switch {
	case id == "conn.active" || id == "conn.closed":
		if m.connectionView().Tabs().Enabled(id) {
			return m.selectConnectionView(id)
		}
	case strings.HasPrefix(id, "connection."):
		m.connections.Selected = strings.TrimPrefix(id, "connection.")
		m.openSelectedConnection()
	case id == "conn.search":
		return m.focusConnectionSearch()
	case id == "conn.reset-filter":
		m.connections.MatchOptions = widget.MatchOptions{}
		return m.connectionActivate("conn.clear")
	case id == "conn.case" || id == "conn.word" || id == "conn.regex":
		if !m.busy && !m.quitting && m.connections.Detail == nil && !m.connections.Confirming {
			m.connections.Toggle("conn", id)
			m.scroll = 0
			m.reconcileConnections()
		}
	case id == "conn.retry":
		if !m.busy && !m.quitting && !m.runtime.pending && !m.connections.ClosedView && m.connections.Detail == nil && !m.connections.Confirming && len(m.filteredConnections()) == 0 && m.connectionsEmptyState().ActionID == id {
			return tea.Batch(m.retryRuntime(), m.refreshCoreStatus())
		}
		return nil
	case id == "conn.clear":
		m.connections.Search.Reset()
		m.scroll = 0
		m.reconcileConnections()
		return m.focusConnectionSearch()
	case id == "conn.sort" || id == "conn.reverse-sort" || strings.HasPrefix(id, "conn.sort."):
		m.changeConnectionSort(id)
	case id == "conn.pause":
		if !m.canPauseConnections() {
			return nil
		}
		if m.connections.Capture.Paused() {
			m.connections.Capture.Resume()
		} else {
			m.connections.Capture.Pause(m.runtime.snapshot, m.connectionObservedAt())
		}
		m.reconcileConnections()
		m.revealConnection()
	case id == "conn.clear-history":
		if m.canClearConnectionHistory() {
			m.connections.Capture.ClearArchive()
			m.connections.Selected, m.connections.SelectedIndex = "", 0
			m.scroll, m.focus = 0, "conn.closed"
		}
	case id == "conn.close-all":
		if !m.connections.Confirming && m.canCloseAllConnections() {
			m.connections.Confirming = true
			m.hover, m.focus = "", "conn.cancel"
		}
	case id == "conn.back":
		m.connections.Detail = nil
		m.connections.DetailViewport = nil
		m.hover = ""
		m.focus = "connection." + m.connections.Selected
		m.reconcileConnections()
		if m.connections.Selected == "" {
			m.focus = "conn.active"
			if m.connections.ClosedView {
				m.focus = "conn.closed"
			}
		} else {
			m.revealConnection()
		}
	case id == "conn.close":
		if !m.canCloseDetail() || !m.targetVisible(id) {
			return nil
		}
		c := m.connections.Detail
		id, start, source := c.ID, c.Start, m.runtime.source
		m.hover, m.focus = "", "conn.back"
		cmd := m.begin(m.tr("connections.closing"), m.tr("connections.close_requested"), func(ctx context.Context) error {
			return m.backend.CloseObservedConnection(ctx, id, start, source)
		}, notificationOperation{Key: notificationKey("connection.close", id), Context: m.tr("connections.close") + " · " + id})
		m.connections.StartClose(id, start, m.id)
		return cmd
	case id == "conn.cancel":
		m.connections.Confirming = false
		m.hover, m.focus = "", "conn.close-all"
	case id == "conn.confirm":
		if !m.connections.Confirming || m.busy || !m.targetVisible(id) {
			return nil
		}
		available := m.canCloseAllConnections()
		m.connectionActivate("conn.cancel")
		if !available {
			m.prepareNotification("connections.close-all", m.tr("connections.close_all"))
			m.failure = m.tr("connections.close_all_unavailable")
			return nil
		}
		// The operation affects the live core, including connections hidden by
		// filtering or pause. Resume the live view to observe its result.
		m.connections.Capture.Resume()
		source := m.runtime.source
		return m.begin(m.tr("connections.closing_all"), m.tr("connections.close_all_requested"), func(ctx context.Context) error {
			return m.backend.CloseAllConnections(ctx, source)
		}, notificationOperation{Key: "connections.close-all", Context: m.tr("connections.close_all")})
	}
	return nil
}
