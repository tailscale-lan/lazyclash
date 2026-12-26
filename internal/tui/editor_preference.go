package tui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/editor"
)

type editorPreferenceSavedMsg struct {
	id    uint64
	value string
	err   error
}

func (m *Model) openEditorPreference() tea.Cmd {
	if m.busy || m.quitting || m.page != "settings" {
		return nil
	}
	return m.openValuePreference("editor-preference", m.editorPreference, m.effectiveEditorCommand())
}

func (m *Model) effectiveEditorCommand() string {
	if command, err := editor.Effective(m.editorPreference); err == nil {
		return command
	}
	return m.tr("editor.none")
}

func (m *Model) openValuePreference(form, value, placeholder string) tea.Cmd {
	m.form, m.failure = form, ""
	m.input.Reset()
	m.input.EchoMode = textinput.EchoNormal
	m.input.Placeholder = placeholder
	m.input.SetValue(value)
	return m.focusFormInput(formInputID)
}

func (m *Model) saveEditorPreference() tea.Cmd {
	value := strings.TrimSpace(m.input.Value())
	if value == m.editorPreference {
		m.closeEditorPreference()
		return nil
	}
	ctx := m.newJob("editor-preference")
	id, backend := m.id, m.backend
	return func() tea.Msg {
		return editorPreferenceSavedMsg{id, value, backend.SaveEditorPreference(ctx, value)}
	}
}

func (m *Model) closeEditorPreference() {
	m.form, m.failure, m.focus = "", "", "editor.configure"
	m.input.Reset()
	m.input.Blur()
}

func (v editorPreferenceSavedMsg) preferenceJobID() uint64 { return v.id }

func (v editorPreferenceSavedMsg) applyPreference(m *Model) tea.Cmd {
	if v.err != nil {
		m.failure = m.localizeError(v.err)
	} else {
		m.editorPreference = v.value
		m.closeEditorPreference()
	}
	return nil
}
