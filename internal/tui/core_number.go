package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

type pendingNumberSave struct {
	job           uint64
	width, height int
	settings.NumberChange
}

func (m *Model) openCoreNumber(id string) tea.Cmd {
	_, value, enabled := settings.NumberSetting(id, m.snapshot.CoreSettings)
	if !enabled || !m.snapshot.Installed || !m.snapshotReady || m.snapshotStale || !m.pageSelectionMenuAvailable("settings") {
		return nil
	}
	m.focus = id
	cmd := m.settings.Number.Open(id, value)
	// The editor can wrap onto a new row below the original value.
	m.revealContentFocus()
	return cmd
}

func (m *Model) updateCoreNumber(msg tea.Msg) tea.Cmd {
	// Keyboard, paste and click-away submission all enter here. A notice or
	// a tiny terminal can hide the field without ending the edit.
	key, pressed := msg.(tea.KeyPressMsg)
	if !m.inputVisible(m.settings.Number.ID) && (!pressed || key.String() != "esc") {
		return nil
	}
	change, cmd := m.settings.Number.Update(msg, m.snapshot.CoreSettings, m.snapshot.Installed)
	if change.ID == "" {
		return cmd
	}
	if change.Previous == change.Value {
		m.moveAfterNumber(change.Step)
		return nil
	}
	cmd = m.saveCoreSetting(change.ID, change.Key, change.Previous, change.Value)
	if cmd != nil {
		m.numberSave = &pendingNumberSave{job: m.id, width: m.width, height: m.height, NumberChange: change}
	}
	return cmd
}

// Navigation remains available during a save. Only the editor that still
// owns focus can move it or reopen the original draft on a failed write.
func (m *Model) finishCoreNumber(v resultMsg) tea.Cmd {
	save := m.numberSave
	m.numberSave = nil
	if save.job != v.id || m.quitting {
		return nil
	}
	if !v.actionSucceeded {
		m.settings.Number.Retry = &save.NumberChange
	}
	if m.page != "settings" || m.settings.Tab != settings.Resources || m.focus != save.ID || m.inputLayer() != layerPage {
		return nil
	}
	if !v.actionSucceeded {
		return m.openCoreNumber(save.ID)
	}
	_, _, enabled := settings.NumberSetting(save.ID, m.snapshot.CoreSettings)
	if v.err != nil || !v.hasSnapshot || m.snapshotStale || !m.snapshot.Installed || !enabled {
		return nil
	}
	if save.Step == 0 && (save.width != m.width || save.height != m.height) {
		// Resizing during the write could not reveal a disabled control.
		m.revealContentFocus()
	}
	m.moveAfterNumber(save.Step)
	return nil
}

func (m *Model) moveAfterNumber(step int) {
	if step != 0 {
		m.settings.PointerFocus = false
		m.cycleFocus(step)
	}
}
