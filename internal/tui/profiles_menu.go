package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) profileMenuAvailable() bool {
	return m.page == "profiles" && m.snapshotReady && !m.busy && !m.quitting &&
		!m.sidebarOpen && !m.network.Open && !m.wizard.Open && !m.downloads.Open && m.form == ""
}

func (m *Model) profileMenuItems(id string) []widget.MenuItem {
	info := profileview.Info(&m.snapshot, id)
	var items []widget.MenuItem
	current := id == m.snapshot.Applied
	if !current {
		apply := widget.MenuItem{ID: "apply", Label: m.tr("profile_menu.use"), Icon: widget.IconCheck}
		if !m.snapshot.Installed {
			apply.DisabledReason = m.tr("profile_menu.install_first")
		}
		items = append(items, apply)
	}
	if !info.Validated && !m.profilesNeedCore() {
		items = append(items, widget.MenuItem{ID: "validate", Label: m.tr("profiles.retry_validation"), Icon: widget.IconTest})
	}
	items = append(items,
		widget.MenuItem{ID: "edit-config", Label: m.tr("profile_menu.edit_config"), Icon: widget.IconConfig},
		widget.MenuItem{ID: "edit-config-external", Label: m.tr("profile_menu.edit_config_external"), Icon: widget.IconExternal},
		widget.MenuItem{ID: "customize", Label: m.tr("profile_menu.override"), Icon: widget.IconTune},
	)
	refresh := widget.MenuItem{ID: "refresh", Label: m.tr("profile_menu.update"), Icon: widget.IconRefresh}
	if m.profilesNeedCore() {
		refresh.DisabledReason = m.tr("profiles.install_required")
	}
	items = append(items, refresh)
	return append(items,
		widget.MenuItem{ID: "settings", Label: m.tr("profile_menu.settings"), Icon: widget.IconAdjust},
		widget.MenuItem{ID: "delete", Label: m.tr("profile_menu.delete"), Icon: widget.IconClose, Danger: true},
	)
}

func (m *Model) openProfileMenu(index, x, y int) {
	ids := profileview.IDs(m.snapshot.Profiles)
	if !m.profileMenuAvailable() || index < 0 || index >= len(ids) {
		return
	}
	id := ids[index]
	m.profilesUI.Blur()
	m.profileDialogs.menuProfile = id
	m.focus, m.hover = fmt.Sprintf("profile.%d", index), ""
	m.menu.Show(m.profileMenuItems(id), x, y)
}

func (m *Model) openProfileMenuAt(x, y int) {
	if !m.profileMenuAvailable() || m.notification.Covers(x, y) {
		return
	}
	for _, hit := range m.profileMenuCardRegions() {
		if x < hit.X || x >= hit.X+hit.W || y < hit.Y || y >= hit.Y+hit.H {
			continue
		}
		if m.revealCardFragment(hit.ID) {
			return
		}
		if _, index, ok := profiles.CardAction(hit.ID); ok {
			m.openProfileMenu(index, x, y)
			m.pagePointer = widget.PointerFocus(m.focus)
		}
		return
	}
}

// Use the whole visible card, including its buttons, for menu positioning.
// A click beside an overlapping notice must still pass the visibility check.
func (m *Model) profileMenuCardRegions() []layout.Region {
	g := m.viewport()
	grid := m.profileView().Grid(g.Width)
	cards := grid.VisibleCards(m.scroll, m.scroll+g.Height)
	regions := cards[:0]
	for _, hit := range cards {
		hit.X += g.X
		hit.Y += g.Y - m.scroll
		if visible, ok := layout.Clip(hit, g.X, g.Y, g.Width, g.Height); ok {
			regions = append(regions, visible)
		}
	}
	return regions
}

func (m *Model) openProfileMenuForCard(index int) bool {
	if !m.profileMenuAvailable() || index < 0 || index >= len(profileview.IDs(m.snapshot.Profiles)) {
		return false
	}
	cardID := fmt.Sprintf("profile.%d", index)
	if m.pagePointer == widget.PointerFocus(fmt.Sprintf("profiles.menu.%d", index)) {
		m.pagePointer = widget.PointerFocus(cardID)
	}
	m.focusBodyControl(cardID)
	m.layout()
	for _, hit := range m.profileMenuCardRegions() {
		if hit.ID == cardID {
			m.openProfileMenu(index, hit.X+hit.W-1, hit.Y+1)
			break
		}
	}
	return true
}

func (m *Model) profileMenuKey(k tea.KeyPressMsg) bool {
	if !m.profileMenuAvailable() || m.profilesUI.Editing {
		return false
	}
	switch k.String() {
	case "m", "shift+f10", "menu":
		if _, index, ok := profiles.CardAction(m.focus); ok {
			m.showPageKeyboardFocus()
			return m.openProfileMenuForCard(index)
		}
	}
	return false
}

func (m *Model) dismissProfileMenu() {
	id := m.profileDialogs.menuProfile
	m.menu.Dismiss()
	m.profileDialogs.menuProfile, m.hover = "", ""
	if id == "" || m.page != "profiles" {
		return
	}
	for index, profile := range profileview.IDs(m.snapshot.Profiles) {
		if profile == id {
			m.focusBodyControl(fmt.Sprintf("profile.%d", index))
			return
		}
	}
	m.enterContent()
}

func (m *Model) reconcileProfileMenu() {
	if !m.menu.IsOpen() {
		return
	}
	if !m.profileMenuAvailable() {
		m.dismissProfileMenu()
		return
	}
	for index, id := range profileview.IDs(m.snapshot.Profiles) {
		if id != m.profileDialogs.menuProfile {
			continue
		}
		m.focus = fmt.Sprintf("profile.%d", index)
		// The menu may fall back to another action (including Apply) when
		// validation completes. Do not transfer a pending Enter to it.
		selected := m.menu.SelectedItem().ID
		m.menu.SetItems(m.profileMenuItems(id))
		if !m.menu.IsOpen() || m.menu.SelectedItem().ID != selected {
			m.dismissProfileMenu()
		}
		return
	}
	m.dismissProfileMenu()
}

func (m *Model) profileMenuResult(result widget.MenuResult) tea.Cmd {
	if !result.Closed {
		return nil
	}
	id := m.profileDialogs.menuProfile
	m.dismissProfileMenu()
	if result.Action == "" || !m.profileMenuAvailable() {
		return nil
	}
	for _, item := range m.profileMenuItems(id) {
		if item.ID != result.Action || item.DisabledReason != "" {
			continue
		}
		for index, profile := range profileview.IDs(m.snapshot.Profiles) {
			if profile != id {
				continue
			}
			switch result.Action {
			case "edit-config":
				return m.openInlineProfileEditor(id)
			case "edit-config-external":
				return m.openProfileEditor(id, app.ProfileConfiguration)
			case "customize":
				return m.openProfileCustomization(id, "profile-card")
			}
			prefix := map[string]string{
				"validate": "profiles.validate.", "apply": "profiles.apply.", "refresh": "profiles.update.",
				"settings": "profile.", "delete": "profiles.delete.",
			}[result.Action]
			_, cmd := m.profileAction(fmt.Sprintf("%s%d", prefix, index))
			return cmd
		}
	}
	return nil
}
