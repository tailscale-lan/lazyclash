package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
)

// Exercise the page with the same frame and effect handling as real TUI input.
func updateProxyFrame[T any](m *Model, change func(*proxies.Frame) T) T {
	frame := m.proxyFrame()
	result := change(frame)
	m.applyProxyFrame(frame)
	return result
}

func moveProxyFrame(m *Model, change func(*proxies.Frame)) {
	frame := m.proxyFrame()
	change(frame)
	m.applyProxyFrame(frame)
}

func commandProxyFrame(m *Model, change func(*proxies.Frame) tea.Cmd) tea.Cmd {
	frame := m.proxyFrame()
	cmd := change(frame)
	return tea.Batch(m.applyProxyFrame(frame), cmd)
}
