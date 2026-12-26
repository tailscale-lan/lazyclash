package tui

import (
	"slices"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Each menu shares presentation and input; its owner validates the result
// against current page state before applying an action or selection.
func (m *Model) applyMenuResult(result widget.MenuResult) tea.Cmd {
	switch {
	case m.websiteMenu.URL != "":
		return m.websiteMenuResult(result)
	case m.form == "profile-delete":
		if result.Closed && result.Action != "" && !m.busy && !m.quitting {
			m.profileDialogs.deleteReplacement = result.Action
		}
		return nil
	case m.ownsIncrementalMenu():
		m.applyIncrementalChoice(result)
		return nil
	case m.ownsLogMenu():
		return m.logsLevelMenuResult(result)
	case m.menu.Anchor().ID == core.SourceID:
		if result.Closed && m.replacementSourceMenuAvailable() && result.Action != "" {
			m.hover = ""
			m.wizard.SelectSource(result.Action)
			return textinput.Blink
		}
		return nil
	case m.menu.Anchor().ID == "setup.version" || m.menu.Anchor().ID == "setup.method":
		if result.Closed {
			m.hover = ""
			return m.applyInstallChoice(m.menu.Anchor().ID, result.Action)
		}
		return nil
	case m.menu.Anchor().ID == overview.RouteMemberID:
		return m.applyRouteMember(result)
	case m.menu.Anchor().ID == overview.RouteGroupID:
		m.applyOverviewGroupChoice(result)
		return nil
	case m.page == "settings":
		if result.Closed {
			m.hover = ""
			if result.Action != "" && m.pageSelectionMenuAvailable("settings") {
				switch m.menu.Anchor().ID {
				case settingsSectionsID:
					if m.settings.Number.ID == "" {
						m.jumpToSettingsSection(result.Action)
					}
				case "settings.language":
					return m.changeLanguage(result.Action)
				case "settings.startPage":
					return m.changeStartPage(result.Action)
				case "settings.theme":
					return m.changeTheme(result.Action)
				case "settings.iconStyle":
					return m.chooseIconStyle(result.Action)
				case "settings.logLevel":
					return m.saveCoreSetting(m.menu.Anchor().ID, "log-level", m.snapshot.CoreSettings.LogLevel, result.Action)
				case "settings.geodataLoader":
					return m.saveCoreSetting(m.menu.Anchor().ID, "geodata-loader", m.snapshot.CoreSettings.GeodataLoader, result.Action)
				case "settings.findProcessMode":
					return m.saveCoreSetting(m.menu.Anchor().ID, "find-process-mode", m.snapshot.CoreSettings.FindProcessMode, result.Action)
				}
			}
		}
		return nil
	default:
		return m.profileMenuResult(result)
	}
}

func (m *Model) reconcileMenu() {
	if !m.menu.SelectOpen(overview.RouteMemberID) {
		m.routeMembers = nil
	}
	switch {
	case m.websiteMenu.URL != "":
		if !m.menu.IsOpen() || !slices.Contains(m.overview.Sites(), m.websiteMenu) || !m.websiteInteractionsAvailable() {
			m.dismissWebsiteMenu()
		}
	case m.form == "profile-delete":
		if m.menu.IsOpen() {
			m.profileReplacementSelect().Sync(&m.menu)
		}
	case m.menu.IsOpen() && m.ownsIncrementalMenu():
		if m.form != customizationForm || m.busy || m.quitting || !m.profileDialogs.customization.HasChoice(m.menu.Anchor().ID) {
			m.dismissMenu()
		}
	case m.ownsLogMenu():
		m.reconcileLogsLevelMenu()
	case m.menu.SelectOpen(core.SourceID):
		if !m.replacementSourceMenuAvailable() {
			m.menu.Dismiss()
		}
	case m.menu.SelectOpen("setup.version") || m.menu.SelectOpen("setup.method"):
		if !m.wizard.Inline || m.wizard.Step != core.Source || !m.pageSelectionMenuAvailable("overview") {
			m.menu.Dismiss()
		} else {
			m.installSelect(m.menu.Anchor().ID).Sync(&m.menu)
		}
	case m.menu.SelectOpen(overview.RouteMemberID):
		if !m.routeMembersCurrent() {
			m.dismissMenu()
			m.hover = ""
			if m.focus == overview.RouteMemberID {
				m.focus = "overview.card.dashboard.control.routingMode"
			}
		}
	case m.menu.SelectOpen(overview.RouteGroupID):
		m.reconcileOverviewGroupMenu()
	case m.menu.SelectOpen(settingsSectionsID):
		if !m.pageSelectionMenuAvailable("settings") || m.settings.Number.ID != "" {
			m.menu.Dismiss()
		} else {
			m.settingsSectionSelect().Sync(&m.menu)
		}
	case m.page == "settings":
		if m.menu.IsOpen() {
			if !m.pageSelectionMenuAvailable("settings") {
				m.menu.Dismiss()
			} else {
				m.navigationOptions().settingsView().Select(m.menu.Anchor().ID).Sync(&m.menu)
			}
		}
	default:
		m.reconcileProfileMenu()
	}
}

func (m *Model) dismissMenu() {
	m.routeMembers = nil
	if m.websiteMenu.URL != "" {
		m.dismissWebsiteMenu()
		return
	}
	if m.ownsIncrementalMenu() {
		m.menu.Dismiss()
		m.hover = ""
		return
	}
	if m.form == "profile-delete" || m.page == "settings" || m.routeMenuOpen() || m.menu.SelectOpen(core.SourceID) {
		m.menu.Dismiss()
		return
	}
	if m.ownsLogMenu() {
		m.applyMenuResult(widget.MenuResult{Closed: true})
		return
	}
	m.dismissProfileMenu()
}

func (m *Model) pageSelectionMenuAvailable(page string) bool {
	lookup := page == "overview" && m.wizard.Inline && m.wizard.Step == core.Source && m.job == "check-update"
	return m.page == page && (!m.busy || lookup) && !m.quitting && !m.sidebarOpen &&
		!m.providersOpen && !m.network.Open && !m.wizard.Open &&
		!m.downloads.Open && m.form == "" && !m.notification.Panel.Open
}

func (m *Model) openPageSelectionMenu(page, trigger string, control widget.Select) bool {
	if m.menu.IsOpen() || !m.pageSelectionMenuAvailable(page) {
		return false
	}
	m.focus, m.hover = trigger, ""
	m.revealContentFocus()
	m.layout()
	for _, target := range m.targets {
		if target.ID == trigger {
			control.Show(&m.menu, target)
			return m.menu.IsOpen()
		}
	}
	return false
}

func (m *Model) reanchorMenu(targets []layout.Region) {
	if m.menu.SelectOpen(settingsSectionsID) {
		m.menu.SetAnchor(m.settingsSectionsAnchor(targets))
		return
	}
	if !m.menu.IsAnchored() {
		return
	}
	for _, target := range targets {
		if target.ID == m.menu.Anchor().ID {
			m.menu.SetAnchor(target)
			return
		}
	}
	// A hidden trigger must not leave a floating, unreachable menu behind.
	m.dismissMenu()
}

func (m *Model) renderMenu(base string, contentBottom int) string {
	m.menu.Icons = m.icons()
	return m.menu.View(base, m.width, m.height, contentBottom, m.monochrome() || m.effectiveTheme() == prefs.ThemeLight)
}
