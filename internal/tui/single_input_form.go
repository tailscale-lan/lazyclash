package tui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	formInputID  = "import-input"
	formClearID  = formInputID + ".clear"
	formCancelID = "form.cancel"
	formSubmitID = "form.submit"
)

func (m *Model) textFormInput(id string) *textinput.Model {
	if m.form == clientPreferenceForm {
		for i, key := range m.clientSetting.keys {
			if id == string(key) {
				return &m.clientSetting.inputs[i]
			}
		}
	} else if id == formInputID {
		return &m.input
	}
	return nil
}

func (m *Model) focusFormInput(id string) tea.Cmd {
	if current := m.textFormInput(m.inputFocus); current != nil {
		current.Blur()
	}
	m.inputFocus = id
	if input := m.textFormInput(id); input != nil {
		return input.Focus()
	}
	return nil
}

func (m *Model) textFormField(id string, input *textinput.Model, width int, compact, invalid bool) layout.Block {
	return m.textFormFieldWithStyle(id, input, width, compact, invalid, false)
}

func (m *Model) textFormFieldRounded(id string, input *textinput.Model, width int, invalid bool) layout.Block {
	return m.textFormFieldWithStyle(id, input, width, true, invalid, true)
}

func (m *Model) textFormFieldFramed(id string, input *textinput.Model, width int, invalid bool) layout.Block {
	return m.textFormFieldWithStyle(id, input, width, false, invalid, false)
}

func (m *Model) textFormFieldWithStyle(id string, input *textinput.Model, width int, compact, invalid, rounded bool) layout.Block {
	surface := modalBackground
	if rounded {
		disabled := m.busy || m.quitting
		surface = theme.FilledFieldSurface(m.hover == id, disabled)
		focused := m.inputFocus == id || m.inputFocus == id+".clear" || input.Focused()
		if focused && !disabled {
			surface = theme.ButtonSelectedBackground
		}
	}
	*input = widget.PrepareInput(*input, widget.InputTextWidth(width, 0, true), surface, invalid)
	return widget.Input(*input, widget.InputOptions{
		ID: id, Icons: m.icons(), ClearID: id + ".clear", Width: width, Surface: surface, Compact: compact, Rounded: rounded,
		ClearHovered: m.hover == id+".clear", ClearFocused: m.inputFocus == id+".clear",
		Focused: input.Focused(), Hovered: m.hover == id, Invalid: invalid, Disabled: m.busy || m.quitting,
	})
}

func (m *Model) formSubmitLabel() string {
	if m.form == "editor-preference" || m.form == clientPreferenceForm {
		return m.tr("profile_settings.save")
	}
	return m.tr("profiles.add")
}

func (m *Model) textFormFooter(width int) layout.Block {
	cancel := m.modalButton(formCancelID, m.tr("profiles.create_cancel"), widget.ButtonSecondary, m.inputFocus)
	submit := m.modalButton(formSubmitID, m.formSubmitLabel(), widget.ButtonPrimary, m.inputFocus)
	cancel.Options.Disabled, submit.Options.Disabled = m.busy || m.quitting, m.busy || m.quitting
	return widget.FooterButtons(width, cancel, submit)
}

func (m *Model) textFormHelp() string {
	if m.busy || m.quitting {
		return m.tr("navigation.hints.quit")
	}
	label := m.formSubmitLabel()
	switch {
	case strings.HasSuffix(m.inputFocus, ".clear"):
		label = m.tr("navigation.hints.clear")
	case m.inputFocus == formCancelID:
		label = m.tr("profiles.create_cancel")
	case m.form == clientPreferenceForm && m.clientPreferenceNextField(m.inputFocus) != "":
		label = m.tr("settings.app.next")
	case m.inputFocus == formInputID:
		if m.pathForm() {
			if value, ok := m.paths.SelectedPath(); ok && value != strings.TrimSpace(m.input.Value()) {
				return m.tr("navigation.hints.completePath")
			}
		}
	}
	return m.tr("navigation.hints.form", label)
}

func (m *Model) textFormKey(k tea.KeyPressMsg) tea.Cmd {
	key := k.String()
	if m.busy || m.quitting {
		return nil
	}
	if key == "esc" {
		return m.textFormAction(formCancelID)
	}
	if m.width < 24 || m.modalHeight() < 6 || m.hiddenDialog(layerForm) {
		return nil
	}
	switch key {
	case "tab", "shift+tab":
		if key == "tab" && m.input.Focused() && m.pathForm() {
			if value, ok := m.paths.SelectedPath(); ok && value != strings.TrimSpace(m.input.Value()) {
				m.setPathInputValue(value)
				m.failure = ""
				return nil
			}
		}
		var controls []string
		add := func(id string) {
			controls = append(controls, id)
			if m.textFormInput(id).Value() != "" {
				controls = append(controls, id+".clear")
			}
		}
		if m.form == clientPreferenceForm {
			for _, key := range m.clientSetting.keys {
				add(string(key))
			}
		} else {
			add(formInputID)
		}
		controls = append(controls, formCancelID, formSubmitID)
		return m.focusFormInput(widget.NextFocus(controls, m.inputFocus, key == "shift+tab"))
	case "enter":
		if m.form == clientPreferenceForm {
			if next := m.clientPreferenceNextField(m.inputFocus); next != "" {
				return m.focusFormInput(next)
			}
		}
		if m.textFormInput(m.inputFocus) != nil {
			return m.textFormAction(formSubmitID)
		}
		return m.textFormAction(m.inputFocus)
	case "up", "down":
		if m.input.Focused() && m.pathForm() {
			delta := 1
			if key == "up" {
				delta = -1
			}
			m.paths.Move(delta)
			return nil
		}
	}
	return m.updateTextForm(k)
}

func (m *Model) clientPreferenceNextField(id string) string {
	for i, key := range m.clientSetting.keys {
		if string(key) == id && i+1 < len(m.clientSetting.keys) {
			return string(m.clientSetting.keys[i+1])
		}
	}
	return ""
}

func (m *Model) updateTextForm(msg tea.Msg) tea.Cmd {
	input := m.textFormInput(m.inputFocus)
	if input == nil || !input.Focused() || m.busy || m.quitting {
		return nil
	}
	before := input.Value()
	var cmd tea.Cmd
	*input, cmd = input.Update(msg)
	if before != input.Value() {
		m.failure = ""
	}
	return cmd
}

func (m *Model) textFormAction(id string) tea.Cmd {
	if m.busy || m.quitting {
		return nil
	}
	if m.textFormInput(id) != nil {
		return m.focusFormInput(id)
	}
	if field, clear := strings.CutSuffix(id, ".clear"); clear && m.form == clientPreferenceForm {
		if input := m.textFormInput(field); input != nil {
			input.Reset()
			m.failure = ""
			return m.focusFormInput(field)
		}
	}
	switch id {
	case formClearID:
		_, cmd := m.clearInputField(id)
		return cmd
	case formCancelID:
		if m.form == clientPreferenceForm {
			m.closeClientSetting()
		} else if m.form == "editor-preference" {
			m.closeEditorPreference()
		} else {
			m.closeProfileForm()
			m.message, m.failure = "", ""
		}
	case formSubmitID:
		if m.form == clientPreferenceForm {
			return m.saveClientSetting()
		}
		if m.form == "editor-preference" {
			return m.saveEditorPreference()
		}
		return m.submitPathForm()
	}
	return nil
}

func (m *Model) submitPathForm() tea.Cmd {
	if m.profilesNeedCore() {
		m.failure = m.tr("profiles.install_required")
		return nil
	}
	if m.browsePathDirectory() {
		return m.focusFormInput(formInputID)
	}
	source, err := profile.NormalizeSource(m.input.Value())
	if err != nil {
		m.failure = m.localizeError(err)
		return m.focusFormInput(formInputID)
	}
	m.closeProfileForm()
	return m.beginProfileImport(app.ProfileDraft{Address: source}, "profile.add")
}
