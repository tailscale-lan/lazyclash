package tui

import (
	"bytes"
	"context"
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
)

type overrideEditorPreparedMsg struct {
	request uint64
	temp    profileEditorState
	err     error
}

func (m *Model) inlineOverrideEditor() bool {
	state := &m.profileDialogs.editor
	return state.inline != nil && state.document.Kind == app.ProfileOverrides
}

// A long or otherwise non-round-trippable document can still be reviewed as
// plain text and edited explicitly in the external editor. Keep the complete
// bytes separately; the preview is never a source for Save.
func (e *inlineProfileEditor) setOverridePreview(raw []byte) {
	e.externalDraft = raw
	text, _ := document.PreviewText(raw)
	view := document.NewPlainViewer(text)
	e.preview = &view
	e.focus = profileEditorPreview
}

func (e *inlineProfileEditor) draftBytes() []byte {
	if e.area == nil {
		return e.externalDraft
	}
	text := e.area.Value()
	if e.crlf {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	return []byte(text)
}

func (e *inlineProfileEditor) compareOverrideDraft(original []byte) {
	draft := e.draftBytes()
	e.dirty = !bytes.Equal(draft, original)
	e.clearsOverride = e.dirty && len(bytes.TrimSpace(original)) != 0 && len(bytes.TrimSpace(draft)) == 0
}

func (m *Model) syncInlineDraft() {
	state := &m.profileDialogs.editor
	e := state.inline
	e.externalUndo = nil
	if m.inlineOverrideEditor() {
		e.compareOverrideDraft(state.document.Bytes)
	} else {
		e.dirty = e.area.Value() != e.original
	}
}

func (m *Model) prepareOverrideExternal() tea.Cmd {
	state := &m.profileDialogs.editor
	m.focusInlineProfileEditor(profileEditorExternal)
	doc := app.ProfileDocument{Kind: app.ProfileOverrides, Bytes: state.inline.draftBytes()}
	ctx := m.newJob("profile.document.override-external")
	request := m.id
	m.message = m.tr("profile_editor.opening")
	return func() tea.Msg {
		temp, err := prepareEditorFile(doc)
		if err == nil {
			err = ctx.Err()
		}
		return overrideEditorPreparedMsg{request, temp, err}
	}
}

func (m *Model) acceptOverrideExternal(msg overrideEditorPreparedMsg) tea.Cmd {
	if msg.request != m.id || m.form != "profile-document" || m.job != "profile.document.override-external" || !m.inlineOverrideEditor() {
		msg.temp.cleanup()
		return nil
	}
	if msg.err != nil || m.quitting || m.ctx.Err() != nil || m.opCtx.Err() != nil {
		msg.temp.cleanup()
		return m.finishOverrideExternal(profileEditorExitedMsg{request: msg.request, err: msg.err})
	}
	state := &m.profileDialogs.editor
	state.path, state.tempDir = msg.temp.path, msg.temp.tempDir
	return m.launchProfileEditor()
}

func (m *Model) finishOverrideExternal(msg profileEditorExitedMsg) tea.Cmd {
	state := &m.profileDialogs.editor
	state.cleanup()
	state.path, state.tempDir = "", ""
	cancelled := m.opCtx != nil && m.opCtx.Err() != nil
	m.finishJob(msg.request)
	m.message = ""
	if m.quitting || m.ctx.Err() != nil {
		m.quitting = true
		if m.keyHints.pending {
			return nil
		}
		return tea.Quit
	}
	if cancelled || errors.Is(msg.err, context.Canceled) {
		return nil
	}
	if msg.err != nil {
		m.failure = m.localizeError(msg.err)
		return nil
	}
	if len(msg.edited) > profile.MaxDocumentSize {
		m.failure = m.localizeError(diag.New("diagnostic.profile.overridesSize", "overrides exceed 8 MiB"))
		return nil
	}

	e := state.inline
	if bytes.Equal(msg.edited, e.draftBytes()) {
		return nil
	}
	next := newInlineProfileEditor(msg.edited)
	if next.area == nil {
		next.setOverridePreview(msg.edited)
	}
	previous := *e
	previous.externalUndo = nil
	next.externalUndo = &previous
	next.zoomed = e.zoomed
	next.compareOverrideDraft(state.document.Bytes)
	state.inline = next
	return m.focusInlineProfileEditor(next.focus)
}

func (m *Model) undoOverrideExternal() tea.Cmd {
	state := &m.profileDialogs.editor
	undo := state.inline.externalUndo
	undo.zoomed = state.inline.zoomed
	state.inline = undo
	m.failure = ""
	focus := profileEditorText
	if undo.area == nil {
		focus = profileEditorPreview
	}
	return m.focusInlineProfileEditor(focus)
}
