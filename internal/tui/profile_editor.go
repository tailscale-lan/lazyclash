package tui

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/editor"
	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/tui/internal/terminal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type profileEditorState struct {
	document app.ProfileDocument
	path     string
	tempDir  string
	action   int
	inline   *inlineProfileEditor
}

type profileEditorOpenedMsg struct {
	request uint64
	state   profileEditorState
	err     error
}

type profileEditorExitedMsg struct {
	request uint64
	edited  []byte
	err     error
}

func prepareEditorFile(doc app.ProfileDocument) (profileEditorState, error) {
	state := profileEditorState{document: doc, path: doc.LocalPath, action: editorRecoveryEdit}
	if doc.LocalPath != "" {
		return state, nil
	}
	// Editors such as vi can create swap and backup files beside the document.
	// Place all of them in the same private directory.
	dir, err := os.MkdirTemp("", "lazyclash-profile-*")
	if err != nil {
		return state, err
	}
	state.tempDir = dir
	state.path = filepath.Join(dir, string(doc.Kind)+".yaml")
	if err = os.WriteFile(state.path, doc.Bytes, 0600); err != nil {
		state.cleanup()
		return profileEditorState{}, err
	}
	return state, nil
}

func (s profileEditorState) cleanup() {
	if s.tempDir != "" {
		os.RemoveAll(s.tempDir)
	}
}

func (m *Model) openProfileEditor(id string, kind app.ProfileDocumentKind) tea.Cmd {
	return m.readProfileEditor(id, kind, false)
}

func (m *Model) openInlineProfileEditor(id string) tea.Cmd {
	return m.readProfileEditor(id, app.ProfileConfiguration, true)
}

func (m *Model) readProfileEditor(id string, kind app.ProfileDocumentKind, inline bool) tea.Cmd {
	m.form, m.name = "profile-document", id
	m.message = m.tr("profile_editor.opening")
	if inline {
		m.message = m.tr("profile_editor.loading")
		if kind == app.ProfileOverrides {
			m.message = m.tr("profile_editor.override_loading")
		}
	}
	ctx := m.newJob("profile.document.read", m.profileNotification("document.read."+string(kind), m.tr("settings.editor"), id))
	request, backend := m.id, m.backend
	return func() tea.Msg {
		doc, err := backend.GetProfileDocument(ctx, id, kind)
		if err != nil {
			return profileEditorOpenedMsg{request: request, err: err}
		}
		if inline {
			editor := newInlineProfileEditor(doc.Bytes)
			if kind == app.ProfileOverrides && editor.area == nil {
				editor.setOverridePreview(doc.Bytes)
			}
			state := profileEditorState{document: doc, inline: editor}
			return profileEditorOpenedMsg{request, state, ctx.Err()}
		}
		state, err := prepareEditorFile(doc)
		if err == nil {
			err = ctx.Err()
		}
		return profileEditorOpenedMsg{request, state, err}
	}
}

func (m *Model) acceptProfileEditor(msg profileEditorOpenedMsg) tea.Cmd {
	if msg.request != m.id || m.form != "profile-document" {
		msg.state.cleanup()
		return nil
	}
	m.cancel()
	m.busy, m.job = false, ""
	if m.quitting || msg.err != nil {
		msg.state.cleanup()
		m.closeProfileEditor()
		if m.quitting {
			return tea.Quit
		}
		if !errors.Is(msg.err, context.Canceled) {
			m.notification.operation.Dialog = false
			m.failure = m.localizeError(msg.err)
		}
		return nil
	}
	m.resolveNotificationIssue(m.notification.operation.Key)
	m.profileDialogs.editor = msg.state
	if msg.state.inline != nil {
		m.message = ""
		return m.focusInlineProfileEditor(msg.state.inline.focus)
	}
	return m.launchProfileEditor()
}

func (m *Model) launchProfileEditor() tea.Cmd {
	ctx := m.newJob("profile.document.edit")
	command, err := editor.Command(ctx, m.editorPreference, m.profileDialogs.editor.path)
	if err != nil {
		if m.inlineOverrideEditor() {
			return m.finishOverrideExternal(profileEditorExitedMsg{request: m.id, err: err})
		}
		m.cancel()
		m.busy, m.job = false, ""
		m.failure = m.localizeError(err)
		return nil
	}
	m.message = m.tr("profile_editor.opening")
	request, path, override := m.id, m.profileDialogs.editor.path, m.inlineOverrideEditor()
	return terminal.ExecProcess(command, func(err error) tea.Msg {
		if err != nil {
			if override {
				return profileEditorExitedMsg{request: request, err: diag.New("profile_editor.override_external_failed", "The external editor did not finish. The previous draft was kept.")}
			}
			return profileEditorExitedMsg{request: request, err: diag.New("profile_editor.process_failed", "The editor exited with an error. Your file is available for editing or retry.")}
		}
		return readEditorOutput(request, path)
	})
}

func readEditorOutput(request uint64, path string) profileEditorExitedMsg {
	raw, err := store.Read(path)
	if err != nil {
		err = diag.New("profile_editor.read_failed", "Cannot read the edited file. Use a regular YAML file.")
	}
	return profileEditorExitedMsg{request, raw, err}
}

func (m *Model) finishProfileEditor(msg profileEditorExitedMsg) tea.Cmd {
	if msg.request != m.id || m.form != "profile-document" {
		return nil
	}
	if m.inlineOverrideEditor() {
		if m.job != "profile.document.edit" {
			return nil
		}
		return m.finishOverrideExternal(msg)
	}
	m.cancel()
	m.busy, m.job, m.message = false, "", ""
	if m.quitting || m.ctx.Err() != nil {
		// A failed editor can leave a recoverable swap file even when the
		// original bytes appear unchanged. Preserve the whole working directory.
		if msg.err == nil && bytes.Equal(msg.edited, m.profileDialogs.editor.document.Bytes) {
			m.closeProfileEditor()
		}
		m.quitting = true
		if m.keyHints.pending {
			return nil
		}
		return tea.Quit
	}
	if msg.err != nil {
		m.failure = m.localizeError(msg.err)
		return nil
	}
	if bytes.Equal(msg.edited, m.profileDialogs.editor.document.Bytes) {
		m.closeProfileEditor()
		return nil
	}
	return m.saveProfileEditor(msg.edited)
}

func (m *Model) saveProfileEditor(raw []byte) tea.Cmd {
	state := m.profileDialogs.editor
	label := m.tr("profile_editor.saving")
	success := m.tr("profile_editor.saved")
	if state.document.Remote {
		success += " · " + m.tr("profile_editor.replaced")
	}
	save := m.backend.SaveProfileDocument
	if state.inline != nil {
		save = m.backend.WriteProfileDocument
	}
	return m.begin(label, success, func(ctx context.Context) error {
		return save(ctx, state.document, raw)
	}, m.profileNotification("document.save."+string(state.document.Kind), m.tr("profile_settings.save"), state.document.ID))
}

func (m *Model) closeProfileEditor() {
	id := m.name
	m.endProfileTextareaSelection()
	m.profileDialogs.editor.cleanup()
	m.profileDialogs.editor = profileEditorState{}
	m.form, m.name, m.failure, m.message = "", "", "", ""
	if m.customizationBackFromDocument() {
		return
	}
	m.focusProfileByID(id)
}

const (
	editorRecoveryClose = iota
	editorRecoveryEdit
	editorRecoveryRetry
)

type editorRecoveryAction struct {
	id, labelKey string
	kind         widget.ButtonKind
}

var profileEditorActions = [...]editorRecoveryAction{
	editorRecoveryClose: {"profile-editor.close", "profiles.close", widget.ButtonSecondary},
	editorRecoveryEdit:  {"profile-editor.edit", "profile_editor.continue", widget.ButtonSecondary},
	editorRecoveryRetry: {"profile-editor.retry", "profile_editor.retry", widget.ButtonPrimary},
}

func (m *Model) profileEditorAction(index int) editorRecoveryAction {
	action := profileEditorActions[index]
	if index == editorRecoveryClose && m.profileDialogs.editor.tempDir != "" {
		action.labelKey, action.kind = "profile_editor.discard", widget.ButtonDanger
	}
	return action
}

func (m *Model) profileEditorActivate(id string) tea.Cmd {
	if m.busy || m.quitting {
		return nil
	}
	if m.profileDialogs.editor.inline != nil {
		return m.inlineProfileEditorActivate(id)
	}
	switch id {
	case "profile-editor.edit":
		return m.launchProfileEditor()
	case "profile-editor.retry":
		m.newJob("profile.document.read-edit")
		request, path := m.id, m.profileDialogs.editor.path
		m.message = m.tr("profile_editor.saving")
		return func() tea.Msg { return readEditorOutput(request, path) }
	case "profile-editor.close":
		m.closeProfileEditor()
	}
	return nil
}

func (m *Model) profileEditorKey(k tea.KeyPressMsg) tea.Cmd {
	if m.busy || m.quitting {
		if k.String() == "esc" && m.job != "profile.document.edit" {
			m.cancelTask(false)
		}
		return nil
	}
	if m.profileDialogs.editor.inline != nil {
		return m.inlineProfileEditorKey(k)
	}
	switch k.String() {
	case "tab", "right", "down":
		m.profileDialogs.editor.action = (m.profileDialogs.editor.action + 1) % len(profileEditorActions)
	case "shift+tab", "left", "up":
		m.profileDialogs.editor.action = (m.profileDialogs.editor.action + len(profileEditorActions) - 1) % len(profileEditorActions)
	case "esc":
		// Select the explicit close/discard action; a stray Escape never
		// deletes a private working copy after an unsuccessful save.
		m.profileDialogs.editor.action = editorRecoveryClose
	case "enter":
		if len(m.targets) == 0 {
			return nil
		}
		return m.profileEditorActivate(profileEditorActions[m.profileDialogs.editor.action].id)
	}
	return nil
}

func (m *Model) renderProfileEditor(base string) (string, []layout.Region) {
	if m.profileDialogs.editor.inline != nil {
		return m.renderInlineProfileEditor(base)
	}
	w := min(72, m.width)
	if w < 10 || m.modalHeight() < 5 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	inner := w - 2*widget.DialogPadding
	title := m.tr("profile_editor.title", m.profileDisplayName(m.name))
	if m.profileDialogs.customization.returnFromDoc {
		title = m.customizationTitle()
	}
	lines := []string{theme.Render(layout.Crop(title, inner), theme.Foreground, modalBackground, false)}
	if m.busy {
		lines = append(lines, theme.Render(layout.Crop(m.message, inner), theme.Muted, modalBackground, false))
	} else {
		for _, line := range strings.Split(layout.Wrap(layout.Clean(m.failure), inner), "\n") {
			lines = append(lines, theme.Render(layout.Crop(line, inner), theme.Error, modalBackground, false))
		}
		// The path also lets the user save a copy in their editor if another
		// interface has changed the profile and this session can no longer commit.
		for _, line := range strings.Split(layout.Wrap(m.tr("profile_editor.file", layout.Clean(m.profileDialogs.editor.path)), inner), "\n") {
			lines = append(lines, theme.Render(layout.Crop(line, inner), theme.Muted, modalBackground, false))
		}
	}
	var actions []widget.ButtonSpec
	if !m.busy {
		focusID := profileEditorActions[m.profileDialogs.editor.action].id
		for i := range profileEditorActions {
			action := m.profileEditorAction(i)
			actions = append(actions, m.modalButton(action.id, m.tr(action.labelKey), action.kind, focusID))
		}
	}
	buttons := widget.FooterButtons(inner, actions...)
	available := m.modalHeight() - 2 - len(buttons.Lines)
	if available < 1 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	lines = lines[:min(len(lines), available)]
	surface := m.newModalSurface(w, 2+len(lines)+len(buttons.Lines))
	for i, line := range lines {
		surface.Put(widget.DialogPadding, 1+i, layout.Crop(line, inner))
	}
	hits := surface.PutBlock(widget.DialogPadding, 1+len(lines), buttons)
	return surface.Render(base), hits
}
