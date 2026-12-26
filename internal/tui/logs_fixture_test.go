package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/logs"
)

func changeLogFilters(m *Model, change func(*logs.Filters)) {
	f := m.logs.Filters()
	change(&f)
	m.applyLogs(m.logs.SetFilters(f, m.focus))
}

func setLogQuery(m *Model, query string) {
	changeLogFilters(m, func(f *logs.Filters) { f.Query = query })
}

func setLogLevel(m *Model, level int) {
	changeLogFilters(m, func(f *logs.Filters) { f.Level = level })
}

func logKey(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	handled, result := m.logs.Key(k, m.logViewport())
	return handled, m.applyLogs(result)
}

func retryLogs(m *Model) tea.Cmd {
	_, cmd := logKey(m, tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	return cmd
}

func pauseLogFixture(m *Model) {
	v := m.logViewport()
	v.StreamAvailable = true
	if !m.logs.Feed().Live {
		m.logs.Connected(time.Now())
	}
	m.applyLogs(m.logs.Activate("logs.follow", v))
}

func logReadingView(m Model) string {
	return renderedLogs(m, m.logViewport())
}

func renderedLogs(m Model, v logs.ViewOptions) string {
	body := m.logs.View(v)
	for _, region := range body.Targets {
		if region.ID == "logs.list" {
			return ansi.Strip(strings.Join(body.Lines[region.Y:min(len(body.Lines), region.Y+region.H)], "\n"))
		}
	}
	return ""
}

func logBar(m Model, width int) layout.Block {
	controls := m.logControls()
	return m.logs.Toolbar(width, m.logs.ToolbarRows(width, controls), controls)
}
