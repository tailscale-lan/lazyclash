package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func (m *Model) setIncrementalMode(mode overrides.EditMode) tea.Cmd {
	id, err := m.profileDialogs.customization.SwitchMode(mode)
	if err != nil {
		m.failure = m.localizeError(err)
		return nil
	}
	m.failure = ""
	return m.focusIncremental(id)
}

func (m *Model) leaveIncrementalYAML() tea.Cmd {
	c := &m.profileDialogs.customization
	if !c.HasUnstagedYAML() {
		return m.setIncrementalMode(overrides.FormMode)
	}
	draft, err := c.SubmitYAML(true)
	if err != nil {
		m.failure = m.localizeError(err)
		return m.focusIncremental(overrides.YAMLTextID)
	}

	return m.previewCustomization(draft)
}
