package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Page navigation or hit testing has already selected the owner. Resolve the
// switch from the current observation even if its last paint was actionable.
func (m *Model) activateSwitch(id string, key *tea.KeyPressMsg) (bool, tea.Cmd) {
	var control widget.Switch
	var found bool
	var apply func(string, bool) tea.Cmd
	switch {
	case m.page == "settings" || id == "key-hints.toggle":
		control, found = m.navigationOptions().settingsView().Switch(id)
		apply = m.applySettingsSwitch
	case m.page == "overview":
		control, found = m.overviewFrame().Switch(id)
		apply = m.applyOverviewSwitch
	}
	if !found {
		return false, nil
	}
	if m.quitting {
		return true, nil
	}
	var on, ok bool
	if key == nil {
		on, ok = control.Intent()
	} else {
		on, ok = control.KeyIntent(*key, m.focus == id)
	}
	if !ok {
		return true, nil
	}
	return true, apply(id, on)
}
