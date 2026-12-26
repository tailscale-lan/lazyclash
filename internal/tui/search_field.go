package tui

import "github.com/nelvko/lazyclash/internal/tui/widget"

func searchClearID(id string) string {
	switch id {
	case "proxies.search":
		return "proxies.clear"
	case "conn.search":
		return "conn.clear"
	case "rules.search":
		return "rules.clear"
	case "logs.search":
		return "logs.reset-search"
	}
	return ""
}

func (m *Model) filterToolbarRows(width int) int {
	if m.page == "logs" {
		return m.logs.ToolbarRows(width, m.logControls())
	}
	return m.ruleFrame(width, 0, 0).ToolbarRows(width)
}

func (m *Model) searchControls() widget.ControlState {
	return widget.ControlState{Icons: m.icons(), PointerFocus: m.pagePointer, Focus: m.focus, Hover: m.hover, Plain: m.lowColor(), Dim: m.dashboardDimmed(), Disabled: m.busy || m.quitting}
}
