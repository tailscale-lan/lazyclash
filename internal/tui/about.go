package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/about"
)

func (m *Model) openAbout() tea.Cmd {
	layer := m.inputLayer()
	if m.about != nil || (layer != layerPage && layer != layerDrawer) || m.busy || m.quitting || m.clientUpdate.request != nil {
		return nil
	}
	m.hover = ""
	m.tooltip.dismiss()
	m.about = about.New(m.locale, m.effectiveTheme(), m.colorProfile, m.noColor)
	m.about.EnableUpdates()
	_, cmd := m.about.Handle(tea.WindowSizeMsg{Width: m.width, Height: m.height})
	return cmd
}

// Only input and animation ticks are exclusive to About. Both layers receive
// terminal events so closing after a resize restores the current dashboard.
func (m *Model) updateAbout(msg tea.Msg) (bool, tea.Cmd) {
	if m.about == nil {
		return true, nil // A tick that arrived after closing.
	}
	if m.form == clientUpdateForm {
		// The release notes own input until dismissed.
		if _, tick := msg.(about.Tick); !tick {
			return false, nil
		}
	}
	switch msg.(type) {
	case tea.KeyPressMsg, tea.KeyReleaseMsg, tea.PasteMsg, tea.MouseMsg, about.Tick:
		closePage, cmd := m.about.Handle(msg)
		if m.about.CheckRequested {
			return true, tea.Batch(cmd, m.beginClientUpdate())
		}
		if closePage {
			m.cancelClientUpdate()
			m.about = nil
			m.layout()
		}
		return true, cmd
	}
	return false, nil
}
