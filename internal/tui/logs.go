package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/logs"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) logControls() logs.Controls {
	return logs.Controls{ControlState: m.searchControls(), Locale: m.locale,
		LevelOpen: m.menu.SelectOpen(logs.LevelID), Busy: m.busy}
}

func (m *Model) logStreamAvailable() bool {
	state, _ := m.corePageState()
	return m.snapshotReady && state == "" && m.runtime.active
}

func (m *Model) logContext(width int) logs.ViewOptions {
	o := m.layoutOptions()
	state, label := m.corePageState()
	empty, _ := m.coreEmptyState()
	v := logs.ViewOptions{
		Controls: m.logControls(), Width: width, Height: dashboardGeometry(o).Height, ToolbarPinned: o.BodyTopRows > 0,
		CoreIdle: m.coreListIdle(), CoreState: state, CoreLabel: label, CoreEmpty: empty, StreamAvailable: m.logStreamAvailable(),
	}
	if m.snapshot.ServiceError != "" {
		v.ServiceFailure = m.locale.Diagnostic(m.snapshot.ServiceError, m.snapshot.ServiceDiagnostic)
	}
	s := &m.runtime.snapshot
	if (s.State == "unavailable" || s.State == "unsupported") && s.Error != "" {
		v.RuntimeFailure = m.locale.Diagnostic(s.Error, s.Diagnostic)
	}
	return v
}

func (m *Model) logViewport() logs.ViewOptions {
	return m.logContext(m.viewport().Width)
}

func (m *Model) logsActivate(id string) tea.Cmd {
	return m.applyLogs(m.logs.Activate(id, m.logViewport()))
}

func (m *Model) applyLogs(result logs.Result) tea.Cmd {
	if result.ResetScroll {
		m.scroll = 0
	}
	if result.Focus != "" {
		m.focus = result.Focus
	}
	if result.MoveFocus != 0 {
		m.cycleFocus(result.MoveFocus)
	}
	switch result.Request {
	case logs.OpenLevels:
		m.openPageSelectionMenu("logs", logs.LevelID, m.logs.LevelSelect(m.locale))
	case logs.RetryStream:
		return tea.Batch(result.Cmd, m.retryRuntime(), m.refreshCoreStatus())
	}
	return result.Cmd
}

// Keep the closed menu's anchor until its result has been delivered.
func (m *Model) ownsLogMenu() bool { return m.menu.Anchor().ID == logs.LevelID }

func (m *Model) reconcileLogsLevelMenu() {
	if !m.menu.IsOpen() || !m.pageSelectionMenuAvailable("logs") {
		m.logsLevelMenuResult(widget.MenuResult{Closed: true})
		return
	}
	m.logs.LevelSelect(m.locale).Sync(&m.menu)
}

func (m *Model) logsLevelMenuResult(result widget.MenuResult) tea.Cmd {
	if !result.Closed {
		return nil
	}
	available := m.pageSelectionMenuAvailable("logs")
	m.menu, m.hover = widget.Menu{}, ""
	if m.page == "logs" {
		m.focus = logs.LevelID
	}
	if available && result.Action != "" {
		return m.applyLogs(m.logs.SelectLevel(result.Action, m.focus))
	}
	return nil
}
