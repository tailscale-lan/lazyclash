package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
)

// openProfileLibrary takes an empty-state action directly to its next step.
func (m *Model) openProfileLibrary() tea.Cmd {
	if m.busy || m.quitting {
		return nil
	}
	m.navigate("profiles")
	if m.snapshot.Applied != "" || m.profilesNeedCore() {
		return nil
	}
	if !profileview.HasSaved(m.snapshot.Profiles) {
		m.scroll = 0
		_, cmd := m.profileAction("profiles.url")
		return cmd
	}
	if !strings.HasPrefix(m.focus, "profile.") {
		m.profilesUI.Blur()
		m.focusBodyControl("profile.0")
	}
	return nil
}

func (m *Model) profileGridKey(k tea.KeyPressMsg) bool {
	if m.page != "profiles" || m.form != "" || m.profilesUI.Editing ||
		m.sidebarOpen || strings.HasPrefix(m.focus, "nav.") || m.quitting ||
		m.network.Open || m.wizard.Open || m.downloads.Open {
		return false
	}
	grid := m.profileView().Grid(m.viewport().Width)
	if m.focus == profileGlobalOverrideAction && (k.String() == "down" || k.String() == "j") {
		if len(grid.Names) > 0 {
			card := grid.Card(0)
			m.focus, m.profilesUI.Editing = card.ID, false
			m.revealBodyTarget(card)
			return true
		}
		if m.profilesNeedCore() && m.profileInstallFocus() == "profiles.install" {
			m.focusBodyControl("profiles.install")
			return true
		}
	}
	if m.focus == "profiles.install" && (k.String() == "up" || k.String() == "k") && m.pageHeader().enabled(profileGlobalOverrideAction) {
		m.focus = profileGlobalOverrideAction
		return true
	}
	card, ok := grid.Move(k.String(), m.focus)
	if ok {
		m.focus = card.ID
		m.revealBodyTarget(card)
	}
	return ok
}
