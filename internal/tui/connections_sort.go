package tui

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
)

// Live zero-row samples may be sorted in advance. Offline history can be sorted
// as long as this session has retained entries.
func (m *Model) canSortConnections() bool {
	return !m.coreListIdle() || (m.connections.ClosedView && len(m.connections.Capture.Archive()) > 0)
}

// Keep keyboard focus on an actionable control if a resize hides its column.
func (m *Model) resizeConnectionSortFocus() {
	if m.focus != "conn.sort" && !strings.HasPrefix(m.focus, "conn.sort.") {
		return
	}
	if !m.canSortConnections() {
		m.focus = "conn.active"
		if m.connections.ClosedView {
			m.focus = "conn.closed"
		}
		return
	}
	width := m.viewport().Width
	if width < connections.TableMinWidth {
		m.focus = "conn.sort"
		return
	}
	if _, ok := connections.SortColumn(m.focus, width, m.connections.ClosedView); ok {
		return
	}
	m.focus = m.connections.Order.Target(width)
	if m.focus == "" {
		m.focus = "conn.sort.destination"
	}
}

func (m *Model) changeConnectionSort(id string) {
	if m.busy || m.quitting || m.connections.Detail != nil || m.connections.Confirming || !m.canSortConnections() {
		return
	}
	width := m.viewport().Width
	order := m.connections.Order
	switch id {
	case "conn.reverse-sort":
		m.connections.Reversed = !m.connections.Reversed
	case "conn.sort":
		// Compact cards have no headers. The next-field shortcut there can
		// also reach columns that only fit in a wider table.
		order = order.Next(width, m.connections.ClosedView)
		m.connections.Order, m.connections.Reversed = order, false
		if target := m.connections.Order.Target(width); target != "" && strings.HasPrefix(m.focus, "conn.sort.") {
			m.focus = target
		}
	default:
		if choice, ok := connections.SortColumn(id, width, m.connections.ClosedView); ok {
			switch {
			case choice != order:
				m.connections.Order, m.connections.Reversed = choice, false
			case !m.connections.Reversed:
				m.connections.Reversed = true
			default:
				m.connections.Order, m.connections.Reversed = connections.ByNewest, false
			}
			m.reconcileConnections()
			m.scroll = 0
		}
		return
	}
	m.reconcileConnections()
	// A click should show the start of the new order. When sorting from
	// a focused row, keep the same connection in view.
	if strings.HasPrefix(m.focus, "connection.") {
		m.revealConnection()
	} else {
		m.scroll = 0
	}
}
