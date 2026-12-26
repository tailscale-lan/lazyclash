package tui

import (
	"crypto/sha256"
	"time"
	"unicode"
	"unicode/utf8"

	bubbleskey "charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

const yamlClipboardTimeout = 2 * time.Second
const yamlClipboardFallback = "yaml_editor.paste_unavailable"

type yamlPasteTimeout struct{ deadline time.Time }

type yamlPasteRequest struct {
	deadline  time.Time
	editor    *textarea.Model
	context   string
	buffer    [sha256.Size]byte
	selection document.SelectionState
}

// OSC 52 replies contain no request identifier. An abandoned or timed-out
// request remains outstanding until its response is drained, so a delayed
// response cannot be mistaken for a newer request in this or the URL field.
func (r *yamlPasteRequest) outstanding() bool { return !r.deadline.IsZero() }

func (r *yamlPasteRequest) abandon() {
	*r = yamlPasteRequest{deadline: r.deadline}
}

func yamlPasteKey(editor *document.Editor, k tea.KeyPressMsg) bool {
	return bubbleskey.Matches(k, editor.KeyMap.Paste)
}

func (m *Model) activeYAMLClipboardEditor() *document.Editor {
	if m.busy || m.quitting || m.sidebarOpen || m.notification.Panel.Open || m.menu.IsOpen() ||
		m.settings.Number.ID != "" || m.providersOpen || m.network.Open || m.wizard.Open || m.downloads.Open {
		return nil
	}
	var editor *document.Editor
	var textID string
	switch m.form {
	case "profile-document":
		e := m.profileDialogs.editor.inline
		if e != nil && e.focus == profileEditorText {
			editor, textID = e.area, profileEditorText
		}
	case customizationForm:
		c := &m.profileDialogs.customization
		if c.IncrementalPage() && c.Editor.Mode == overrides.YAMLMode && c.Draft.Token != "" && c.Page.Focus == overrides.YAMLTextID {
			editor, textID = &c.Editor.YAML, overrides.YAMLTextID
		}
	}
	if editor != nil && editor.Model != nil && editor.Focused() {
		for _, hit := range m.targets {
			if hit.ID == textID {
				return editor
			}
		}
	}
	return nil
}

func (m *Model) yamlClipboardContext() string {
	if m.form == customizationForm {
		return m.profileDialogs.customization.Draft.Token
	}
	return m.name
}

func (m *Model) requestYAMLClipboard(editor *document.Editor) tea.Cmd {
	if editor == nil || m.activeYAMLClipboardEditor() != editor {
		return nil
	}
	r := &m.profileDialogs.yamlPaste
	if r.outstanding() || m.profileDialogs.urlPastePending {
		// Native terminal paste is always available and is never treated as
		// an OSC reply to the outstanding request.
		m.failure = m.tr(yamlClipboardFallback)
		return nil
	}
	deadline := time.Now().Add(yamlClipboardTimeout)
	*r = yamlPasteRequest{deadline: deadline, editor: editor.Model, context: m.yamlClipboardContext(),
		buffer: sha256.Sum256([]byte(editor.Value())), selection: editor.SelectionState()}
	m.failure = ""
	return tea.Batch(tea.ReadClipboard, tea.Tick(yamlClipboardTimeout, func(time.Time) tea.Msg {
		return yamlPasteTimeout{deadline: deadline}
	}))
}

func (m *Model) acceptTerminalClipboard(content string) tea.Cmd {
	r := m.profileDialogs.yamlPaste
	if !r.outstanding() {
		if m.profileDialogs.urlPastePending {
			m.profileDialogs.urlPastePending = false
			return m.finishProfilePaste(content)
		}
		return nil
	}
	m.profileDialogs.yamlPaste = yamlPasteRequest{}
	if editor := m.matchYAMLClipboard(r); editor != nil {
		switch {
		case content == "" || time.Now().After(r.deadline):
			m.failure = m.tr(yamlClipboardFallback)
		case !yamlClipboardText(content):
			m.failure = m.tr("yaml_editor.paste_invalid")
		default:
			return m.forwardTextInput(tea.PasteMsg{Content: content})
		}
	}
	return nil
}

// Reject input that the textarea would silently strip; accepting it could
// erase an active selection without inserting the promised clipboard text.
func yamlClipboardText(content string) bool {
	for _, char := range content {
		if char == utf8.RuneError || (unicode.IsControl(char) && char != '\n' && char != '\r' && char != '\t') {
			return false
		}
	}
	return true
}

func (m *Model) expireYAMLClipboard(timeout yamlPasteTimeout) {
	r := &m.profileDialogs.yamlPaste
	if timeout.deadline != r.deadline || !r.outstanding() {
		return
	}
	if m.matchYAMLClipboard(*r) != nil {
		m.failure = m.tr(yamlClipboardFallback)
	}
	r.abandon()
}

func (m *Model) matchYAMLClipboard(r yamlPasteRequest) *document.Editor {
	if r.editor == nil {
		return nil
	}
	editor := m.activeYAMLClipboardEditor()
	if editor == nil || editor.Model != r.editor || m.yamlClipboardContext() != r.context ||
		editor.SelectionState() != r.selection || r.buffer != sha256.Sum256([]byte(editor.Value())) {
		return nil
	}
	return editor
}
