package tui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

// clearInputField routes the shared field's clear button through the same
// editing handlers as Ctrl+U, so validation and draft invalidation stay local
// to each form. Clearing never activates the field's submission action.
func (m *Model) clearInputField(id string) (bool, tea.Cmd) {
	field, clear := strings.CutSuffix(id, ".clear")
	if !clear {
		return false, nil
	}
	clearKey := tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
	prepare := func(input *textinput.Model) {
		input.Focus()
		input.CursorEnd()
	}
	if m.network.Open {
		input := m.network.Field(field)
		if input == nil {
			return false, nil
		}
		if m.busy || m.quitting || m.network.Step != "edit" {
			return true, nil
		}
		m.network.Focus = field
		prepare(input)
		return true, m.updateNetworkInput(clearKey)
	}
	if m.wizard.Open || m.downloads.Open {
		if (m.downloads.Open && field != "prefix" && field != "proxy-url") || (!m.downloads.Open && field != "local" && field != "version-input") {
			return false, nil
		}
		if m.busy && m.job != "network" || m.quitting {
			return true, nil
		}
		m.wizard.Focus, m.wizard.Reveal = field, true
		if input := m.wizardInput(); input != nil {
			prepare(input)
			return true, m.updateWizardInput(clearKey)
		}
		return true, nil
	}
	if m.form != "" && m.form != "tun-confirm" && m.form != lingerForm && m.form != iconPreviewForm && m.form != terminalForm {
		if m.form == "profile-delete" {
			return true, nil
		}
		if m.profileFieldsForm() {
			var selected int
			switch field {
			case "profile-create.name":
				selected = profileCreateName
			case "profile-create.description":
				selected = profileCreateDescription
			case "profile-create.source":
				selected = profileCreateSource
			case "profile-create.user-agent":
				selected = profileCreateUserAgent
			default:
				return false, nil
			}
			if m.busy || m.quitting || m.profileDialogs.fields.submitting || m.profileSourceReadOnly(selected) {
				return true, nil
			}
			m.profileCreateSetField(selected)
			prepare(m.profileCreateActive())
			_, cmd := m.profileCreateKey(clearKey)
			return true, cmd
		}
		if field != "import-input" {
			return false, nil
		}
		if m.busy || m.quitting {
			return true, nil
		}
		m.inputFocus = field
		m.paths.Reset()
		prepare(&m.input)
		return true, m.formKey(clearKey)
	}
	if m.page == "overview" && m.inlineInstallVisible() && m.inlineField(field) != nil {
		if m.busy || m.quitting {
			return true, nil
		}
		m.focus = field
		m.wizard.Focus = strings.TrimPrefix(field, "setup.")
		if input := m.wizardInput(); input != nil {
			prepare(input)
			return true, m.updateInlineInput(clearKey)
		}
		return true, nil
	}
	if m.page == "profiles" && field == "profiles.url" {
		if m.busy || m.quitting || m.profilesNeedCore() {
			return true, nil
		}
		m.focus, m.profilesUI.Editing = field, true
		prepare(&m.profilesUI.URL)
		_, cmd := m.profileURLKey(clearKey)
		m.profilesUI.ClearValidation()
		return true, cmd
	}
	return false, nil
}
