package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/pages/logs"
)

func (m *Model) handleKey(v tea.KeyPressMsg) (tea.Cmd, bool) {
	var cmd tea.Cmd
	m.notification.pointerID = 0
	if m.page == "settings" || m.page == "overview" || m.providersOpen || m.form == customizationForm || m.form == "profile-settings" || m.tooltip.pointer.ID != "" {
		m.hover = ""
	}
	key := v.String()
	profileDragging := m.profilesUI.Drag.Active()
	m.cancelProfileDrag()
	if profileDragging && key == "esc" {
		return cmd, false
	}
	if m.overview.Dragging() {
		m.overview.CancelDrag()
		if key == "esc" {
			return cmd, false
		}
	}
	if key == "esc" || key == "?" || key == "？" || key == "f1" {
		_, _, editing := m.activeInputField()
		if m.tooltip.key(v, m.tooltipFocus(), editing || m.network.Open && m.network.EditingText()) {
			if m.tooltip.open != "" && m.tooltip.open == m.tooltip.offscreen.ID {
				if m.network.Open {
					m.network.Reveal = true
				} else {
					m.revealBodyTarget(m.tooltip.offscreen)
				}
			}
			return cmd, false
		}
	} else if shortcuts.Activate.Matches(v) {
		m.tooltip.dismiss()
	}
	layer := m.inputLayer()
	if layer == layerMenu {
		if input, handled := m.menu.SearchKey(v); handled {
			return input, false
		}
		// Let the owner restore the trigger first. A single Tab then follows
		// the same page or dialog order as it would on the closed field.
		traverse := m.menu.HasSelect() && (shortcuts.Next.Matches(v) || shortcuts.Previous.Matches(v))
		result := m.menu.Key(v)
		cmd = m.applyMenuResult(result)
		if !traverse || !result.Closed {
			return cmd, false
		}
		layer = m.inputLayer()
	}
	// A resize notice replaces the dialog controls. Only allow dismissal.
	if m.hiddenDialog(layer) && key != "esc" {
		return nil, false
	}
	// A menu handles its own keys above. Only a key passed on to its
	// owner (for example Tab) should reveal that owner's focus.
	switch layer {
	case layerPage, layerDrawer:
		switch key {
		case "tab", "shift+tab", "enter", " ", "space", "up", "down", "left", "right", "h", "j", "k", "l", "home", "end", "pgup", "pgdown":
			m.pagePointer = ""
		}
	case layerNetwork:
		if !m.network.Access.BindMenu.Open || shortcuts.Next.Matches(v) || shortcuts.Previous.Matches(v) {
			m.network.PointerFocus = ""
		}
	case layerWizard, layerProviders, layerForm, layerConnection:
		m.dialogPointer = ""
	}
	switch layer {
	case layerNumber:
		return m.updateCoreNumber(v), false
	case layerProviders:
		frame := m.providerFrame()
		return m.applyProviderFrame(frame, frame.Key(v)), false
	case layerNetwork:
		return m.networkKey(v), false
	case layerWizard:
		return m.wizardKey(v), false
	case layerMirrorGuide:
		return m.confirmationKey(v, &m.mirrorGuideFocus, "mirror", m.activateMirrorGuide), false
	case layerNotice:
		m.notificationAction(m.notification.Panel.Key(v))
		return nil, false
	case layerForm:
		return m.formKey(v), false
	case layerConnection:
		_, cmd = m.connectionKey(v)
		return cmd, false
	case layerPage:
		if handled, next := m.editorKey(v); handled {
			return next, false
		}
	case layerDrawer:
		// The drawer shares navigation keys with the permanent sidebar.
	default:
		return nil, false
	}
	return m.pageKey(v)
}

func (m *Model) editorKey(v tea.KeyPressMsg) (bool, tea.Cmd) {
	switch {
	case m.page == "overview":
		return m.inlineInstallKey(v)
	case m.page == "profiles":
		return m.profileURLKey(v)
	case m.page == "connections" && m.connections.Editing:
		return true, m.connectionSearchKey(v)
	case m.page == "proxies" && m.proxies.Editing:
		return true, m.proxySearchKey(v)
	case m.page == "rules" && m.rules.Editing:
		return true, m.applyRuleAction(m.rulesView().SearchKey(v))
	case m.page == "logs" && m.logs.Editing():
		return true, m.applyLogs(m.logs.SearchKey(v, m.focus))
	}
	return false, nil
}

// Only page navigation or activation reveals keyboard focus. A key handled
// by a confirmation dialog must leave the opener's focus appearance alone.
func (m *Model) showPageKeyboardFocus() {
	m.pagePointer = ""
	m.settings.PointerFocus = false
}

func (m *Model) pageKey(v tea.KeyPressMsg) (tea.Cmd, bool) {
	var cmd tea.Cmd
	key := v.String()
	// A held Tab must not navigate past a pending save before its result arrives.
	if v.IsRepeat && m.numberSave != nil && (shortcuts.Next.Matches(v) || shortcuts.Previous.Matches(v)) {
		return nil, false
	}
	// Editors have already consumed typed text, including a held g.
	if v.IsRepeat && shortcuts.Refresh.Matches(v) {
		return nil, false
	}
	if shortcuts.OpenAbout.Matches(v) && (m.focus == "menu" || strings.HasPrefix(m.focus, "nav.")) {
		if !v.IsRepeat {
			return m.openAbout(), false
		}
		return nil, false
	}
	if shortcuts.HideHints.Matches(v) {
		if !v.IsRepeat && !m.inlineInstallRunning() {
			cmd = m.activate("key-hints.toggle")
		}
		return cmd, false
	}
	switch key {
	case "tab", "shift+tab", "enter", "space", " ":
		m.showPageKeyboardFocus()
	}
	if m.revealBeforeActivation(v) {
		return nil, false
	}
	if m.page == "settings" && !m.sidebarOpen && shortcuts.Search.Matches(v) {
		if !v.IsRepeat {
			m.openSettingsSections()
		}
		return nil, false
	}
	if m.websiteMenuKey(key) {
		return cmd, false
	}
	if m.settingsTabNavigation(key) || m.settingsDirectionKey(key) || m.segmentNavigation(key) {
		m.showPageKeyboardFocus()
		return cmd, false
	}
	if key == "esc" && m.page == "profiles" && m.importingProfile() && !m.sidebarOpen &&
		!strings.HasPrefix(m.focus, "notification.") && !strings.HasPrefix(m.focus, "nav.") && m.focus != "menu" {
		m.cancelTask(false)
		return cmd, false
	}
	if (key == "left" || key == "h") && (m.page != "proxies" || m.sidebarOpen || m.focus == "menu" || strings.HasPrefix(m.focus, "nav.")) {
		// Editors and overlays above own their keys. Let horizontal controls
		// handle the original key before reusing the existing Escape hierarchy.
		if m.profileGridKey(v) {
			return cmd, false
		}
		v = tea.KeyPressMsg{Code: tea.KeyEscape}
		key = v.String()
	}
	if strings.HasPrefix(m.focus, "notification.") {
		handled := true
		switch key {
		case "enter", "space", " ":
			m.notificationAction(m.focus)
		case "esc":
			m.dismissFocusedNotification()
		case "tab":
			m.cycleFocus(1)
		case "shift+tab":
			m.cycleFocus(-1)
		default:
			handled = false
		}
		if handled {
			return cmd, false
		}
	}
	if m.page == "proxies" && !m.sidebarOpen {
		if shortcuts.Search.Matches(v) {
			return m.focusProxySearch(), false
		}
		if shortcuts.Back.Matches(v) && m.closeProxySearch() {
			return cmd, false
		}
	}
	if shortcuts.Quit.Matches(v) {
		cmd = m.requestQuit()
		if cmd != nil {
			return cmd, true
		}
		return cmd, false
	}
	if m.profileMenuKey(v) {
		return cmd, false
	}
	if m.navigationKey(v) {
		m.showPageKeyboardFocus()
		return cmd, false
	}
	if m.sidebarOpen {
		// The compact navigation popup owns input until a page is opened or
		// it is dismissed. Page searches must not activate behind the menu.
		allowed := false
		switch key {
		case "1", "2", "3", "4", "5", "6", "7", "enter", "space", " ", "esc", "tab", "shift+tab":
			allowed = true
		}
		if !allowed {
			return cmd, false
		}
	}
	if key >= "1" && key <= "7" && len(key) == 1 {
		m.showPageKeyboardFocus()
		m.navigate(prefs.StartPages()[int(key[0]-'1')])
		return cmd, false
	}
	if key == "esc" && m.settings.Shortcut != "" && !m.sidebarOpen {
		m.navigate("overview")
		return cmd, false
	}
	if strings.HasPrefix(m.focus, "nav.") {
		switch key {
		case "enter", "space", " ", "tab", "shift+tab":
			if key == "tab" || key == "shift+tab" {
				if m.sidebarOpen {
					m.enterContent()
				} else if key == "tab" {
					m.cycleFocus(1)
				} else {
					m.cycleFocus(-1)
				}
			} else {
				m.enterContent()
			}
		case "esc":
			if m.sidebarOpen {
				m.sidebarOpen, m.focus = false, "menu"
			}
		}
		return cmd, false
	}
	if m.focus == "menu" && shortcuts.Activate.Matches(v) {
		return m.activate("menu"), false
	}
	if m.busy {
		switch key {
		case "enter", "space", " ":
			if m.pageActionAvailable(m.focus) {
				return m.activateControl(m.focus, &v), false
			}
			return nil, false
		case "up", "down", "left", "right", "j", "k", "h", "l", "home", "end", "pgup", "pgdown", "esc", "tab", "shift+tab":
			// Keep navigation available while a job owns the write path.
		default:
			return nil, false
		}
	}
	if m.page == "proxies" {
		if shortcuts.ReturnRule.Matches(v) && m.ruleOrigin != nil {
			return m.activateControl(returnRuleID, &v), false
		}
		if handled, next := m.proxyKey(v); handled {
			return next, false
		}
	}
	if m.contentNavigationKey(v) {
		return cmd, false
	}
	if handled, next := m.listKey(v, key); handled {
		return next, false
	}
	if shortcuts.Refresh.Matches(v) {
		if m.page != "proxies" && m.page != "connections" && m.page != "logs" {
			return m.refresh(), false
		}
		return nil, false
	}
	switch key {
	case "c":
		m.navigate("connections")
	case "i":
		if m.page != "proxies" {
			cmd = m.openWizard(false)
		}
	case "b":
		cmd = m.openWizard(true)
	case "n":
		m.openDownloads()
	case "a":
		if m.page == "profiles" {
			cmd = m.activate("profiles.url")
		} else {
			cmd = m.openForm()
		}
	case "tab":
		m.cycleFocus(1)
	case "shift+tab":
		m.cycleFocus(-1)
	case "enter", "space", " ":
		cmd = m.activateControl(m.focus, &v)
	default:
		m.scrollContentKey(key)
	}
	return cmd, false
}

func (m *Model) formKey(k tea.KeyPressMsg) tea.Cmd {
	switch m.form {
	case clientUpdateForm:
		if k.IsRepeat && shortcuts.Activate.Matches(k) {
			return nil
		}
		return m.clientUpdateKey(k.String())
	case "runtime-config":
		return m.runtimeConfigKey(k)
	case customizationForm:
		return m.customizationKey(k)
	case "website-list":
		return m.websiteListKey(k.String())
	case "website-editor":
		return m.websiteEditorKey(k)
	case "profile-document":
		return m.profileEditorKey(k)
	case "profile-delete":
		return m.profileDeleteKey(k)
	case "tun-confirm":
		return m.confirmationKey(k, &m.tunFocus, "tun", m.tunConfirmationAction)
	case terminalForm:
		if m.terminalPrompt.command != "" && k.String() == "q" && !k.IsRepeat {
			return m.requestQuit()
		}
		return m.confirmationKey(k, &m.terminalPrompt.focus, "terminalPrompt", m.terminalPromptAction)
	case iconPreviewForm:
		return m.confirmationKey(k, &m.iconPreviewFocus, "icons", m.iconPreviewAction)
	case lingerForm:
		return m.confirmationKey(k, &m.lingerFocus, "linger", m.lingerConfirmationAction)
	case "editor-preference", "source", clientPreferenceForm:
		return m.textFormKey(k)
	}
	_, cmd := m.profileCreateKey(k)
	return cmd
}

func (m *Model) listKey(v tea.KeyPressMsg, key string) (bool, tea.Cmd) {
	var handled bool
	var cmd tea.Cmd
	switch m.page {
	case "connections":
		handled, cmd = m.connectionKey(v)
	case "rules":
		action, handled := m.rulesView().Key(v)
		return handled, m.applyRuleAction(action)
	case "logs":
		if !m.busy || key != "esc" {
			var result logs.Result
			handled, result = m.logs.Key(v, m.logViewport())
			cmd = m.applyLogs(result)
		}
	}
	return handled || m.profileGridKey(v) || m.bodyListKey(v), cmd
}

func (m *Model) scrollContentKey(key string) {
	switch key {
	case "down", "j":
		m.scroll++
	case "up", "k":
		m.scroll = max(0, m.scroll-1)
	case "pgdown":
		g := m.viewport()
		m.scroll += max(1, g.Height-1)
	case "pgup":
		g := m.viewport()
		m.scroll = max(0, m.scroll-max(1, g.Height-1))
	case "home":
		m.scroll = 0
	case "end":
		m.scroll = m.total
	case "esc":
		m.returnToNavigation()
	}
}
