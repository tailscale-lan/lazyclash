package tui

import (
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
)

func (m *Model) connectionSource() connections.Source {
	return m.connections.Source(m.liveConnectionSnapshot(), m.connectionObservedAt())
}

func (m *Model) connectionListView() connections.ListView {
	return connections.ListView{Source: m.connectionSource(), Locale: m.locale, ControlState: m.searchControls(),
		Selected: m.connections.Selected, Detail: m.connections.Detail, DetailCurrent: m.connections.DetailGeneration == m.connections.Capture.Generation(),
		Order: m.connections.Order, Reversed: m.connections.Reversed, CanSort: m.canSortConnections(), Light: m.effectiveTheme() == prefs.ThemeLight}
}

func (m *Model) beginConnectionFrame() func() {
	rows, err := m.connectionSource().Filter(m.connections.Filter(), m.connections.Order, m.connections.Reversed)
	m.connections.Frame = &connections.Frame{Rows: rows, InvalidFilter: err != nil}
	return func() { m.connections.Frame = nil }
}

func (m *Model) filteredConnections() connections.Matches {
	if frame := m.connections.Frame; frame != nil {
		return frame.Rows
	}
	return m.connections.Rows(m.connectionSource())
}

func (m *Model) connectionView() connections.View {
	return connections.View{
		ListView: m.connectionListView(), State: &m.connections, Current: m.liveConnectionSnapshot(),
		Shape: m.controlShape(), Monochrome: m.monochrome(), Idle: m.coreListIdle(),
	}
}

func (m *Model) connectionHints() shortcuts.Hints {
	return m.connectionView().Hints(m.viewport().Width)
}

func (m *Model) connectionTotals(compact bool) string {
	return connections.Totals(m.connectionSnapshot(), m.locale, m.width, compact)
}
