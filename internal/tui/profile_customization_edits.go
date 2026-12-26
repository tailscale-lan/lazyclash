package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) openCustomizationInput(operation, placeholder string) tea.Cmd {
	c := &m.profileDialogs.customization
	c.Open("input", customText)
	c.Operation = operation
	c.Text = *widget.NewTextarea("", placeholder, 4)
	m.failure = ""
	return c.Text.Focus()
}

func (m *Model) customizationTextInput(msg tea.Msg) tea.Cmd {
	c := &m.profileDialogs.customization
	if c.IncrementalPage() {
		return m.incrementalTextInput(msg)
	}
	if c.Page.Name != "input" || c.Page.Focus != customText || m.busy || m.quitting {
		return nil
	}
	previous := c.Text.Value()
	var cmd tea.Cmd
	c.Text, cmd = c.Text.Update(msg)
	if previous != c.Text.Value() {
		m.failure = ""
	}
	return cmd
}

func (m *Model) submitCustomizationText() tea.Cmd {
	edits, changed, err := m.profileDialogs.customization.StageText()
	if err != nil {
		m.failure = m.localizeError(err)
		return nil
	}
	if !changed {
		return nil
	}
	return m.updateCustomizationEdits(edits)
}
