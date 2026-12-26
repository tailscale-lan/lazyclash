package tui

import tea "charm.land/bubbletea/v2"

// inputLayer selects the same owner for shortcuts, mouse events, pasted
// text and the terminal cursor. A popup owns input before its parent editor.
type inputLayer uint8

const (
	layerPage inputLayer = iota
	layerMenu
	layerNetwork
	layerWizard
	layerMirrorGuide
	layerNotice
	layerForm
	layerProviders
	layerConnection
	layerNumber
	layerDrawer
)

func (m *Model) inputLayer() inputLayer {
	switch {
	case m.menu.IsOpen():
		return layerMenu
	case m.notification.Panel.Open:
		// Notification details open above the page or any dialog.
		return layerNotice
	}
	return m.contentLayer()
}

// A menu or expanded notification takes input above the surface it covers.
// Keep the underlying dialog visible while that happens.
func (m *Model) contentLayer() inputLayer {
	switch {
	case m.mirrorGuideFocus != "":
		return layerMirrorGuide
	case m.network.Open:
		return layerNetwork
	case m.wizard.Open || m.downloads.Open:
		return layerWizard
	case m.form != "":
		return layerForm
	case m.providersOpen:
		return layerProviders
	case m.page == "connections" && (m.connections.Detail != nil || m.connections.Confirming):
		return layerConnection
	case m.settings.Number.ID != "":
		return layerNumber
	case m.sidebarOpen:
		return layerDrawer
	default:
		return layerPage
	}
}

// A resize notice has replaced the form. There is no visible input until
// the layout can expose its controls again.
func (m *Model) hiddenDialog(layer inputLayer) bool {
	if layer == layerNetwork {
		return len(m.network.Controls) == 0
	}
	return (layer == layerWizard || layer == layerForm || layer == layerMirrorGuide) && len(m.targets) == 0
}

// Bracketed paste is text, never a sequence of shortcuts.
func (m *Model) forwardTextInput(msg tea.Msg) tea.Cmd {
	paste, pasted := msg.(tea.PasteMsg)
	layer := m.inputLayer()
	// Bubbles also delivers clipboard data asynchronously in private messages.
	if m.hiddenDialog(layer) {
		return nil
	}
	switch layer {
	case layerMenu:
		return m.menu.SearchInput(msg)
	case layerNumber:
		return m.updateCoreNumber(msg)
	case layerProviders:
		frame := m.providerFrame()
		return m.applyProviderFrame(frame, frame.UpdateInput(msg))
	case layerNetwork:
		return m.updateNetworkInput(msg)
	case layerWizard:
		return m.updateWizardInput(msg)
	case layerForm:
		return m.forwardFormInput(msg, pasted)
	case layerPage:
		if m.inlineInputActive() {
			return m.updateInlineInput(msg)
		}
		if m.page != "profiles" || m.focus != "profiles.url" {
			return m.forwardPageSearch(msg, pasted)
		}
		if m.busy || m.quitting {
			return nil
		}
		if !m.inputVisible("profiles.url") {
			if pasted {
				return m.focusProfileURL()
			}
			return nil
		}
		if pasted {
			return m.profilesUI.Paste(paste)
		}
		var cmd tea.Cmd
		m.profilesUI.URL, cmd = m.profilesUI.URL.Update(msg)
		return cmd
	}
	return nil
}

func (m *Model) forwardFormInput(msg tea.Msg, pasted bool) tea.Cmd {
	switch m.form {
	case clientPreferenceForm:
		return m.updateTextForm(msg)
	case "website-editor":
		return m.updateWebsiteEditorInput(msg)
	case customizationForm:
		return m.customizationTextInput(msg)
	case "runtime-config":
		return m.profileDialogs.runtimeConfig.UpdateInput(msg)
	case "profile-document":
		return m.inlineProfileEditorInput(msg)
	case clientUpdateForm, "website-list", "tun-confirm", lingerForm, iconPreviewForm, terminalForm, "profile-delete":
		return nil
	}
	var cmd tea.Cmd
	if m.profileFieldsForm() {
		if m.busy || m.quitting {
			return nil
		}
		return m.updateProfileInput(msg)
	}
	if pasted && (!m.input.Focused() || m.busy || m.quitting) {
		return nil
	}
	before := m.input.Value()
	m.input, cmd = m.input.Update(msg)
	if pasted && before != m.input.Value() {
		m.failure = ""
	}
	return cmd
}

func (m *Model) forwardPageSearch(msg tea.Msg, pasted bool) tea.Cmd {
	var cmd tea.Cmd
	switch {
	case m.page == "proxies" && m.proxies.Editing:
		frame := m.proxyFrame()
		cmd = frame.UpdateSearchInput(msg, pasted)
		return tea.Batch(m.applyProxyFrame(frame), cmd)
	case m.page == "connections" && m.connections.Editing:
		m.connections.Search, cmd = m.connections.Search.Update(msg)
		if pasted {
			m.reconcileConnections()
		}
	case m.page == "rules" && m.rules.Editing:
		cmd = m.rules.UpdateInput(msg)
		if pasted {
			m.reconcileRules()
		}
	case m.page == "logs" && m.logs.Editing():
		cmd = m.applyLogs(m.logs.UpdateInput(msg, m.focus))
	}
	return cmd
}
