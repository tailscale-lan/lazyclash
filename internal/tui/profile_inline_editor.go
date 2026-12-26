package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	profileEditorText     = "profile-editor.text"
	profileEditorPreview  = "profile-editor.preview"
	profileEditorCancel   = "profile-editor.cancel"
	profileEditorSave     = "profile-editor.save"
	profileEditorExternal = "profile-editor.external"
	profileEditorContinue = "profile-editor.continue"
	profileEditorDiscard  = "profile-editor.discard"
)

type inlineProfileEditor struct {
	area           *document.Editor
	original       string
	focus          string
	crlf           bool
	dirty          bool
	clearsOverride bool
	zoomed         bool

	// Only inline override editing uses this fallback/undo state.
	externalDraft []byte
	preview       *document.Viewer
	externalUndo  *inlineProfileEditor
}

func (e *inlineProfileEditor) discardPrompt() bool {
	return e.focus == profileEditorContinue || e.focus == profileEditorDiscard
}

func newInlineProfileEditor(raw []byte) *inlineProfileEditor {
	text := string(raw)
	if strings.Count(text, "\n") >= document.MaxLines {
		return &inlineProfileEditor{focus: profileEditorCancel}
	}
	crlf := strings.Contains(text, "\r\n") && strings.Count(text, "\r\n") == strings.Count(text, "\n")
	if crlf {
		text = strings.ReplaceAll(text, "\r\n", "\n")
	}
	area := document.NewEditor(text)
	if area.Value() != text {
		return &inlineProfileEditor{focus: profileEditorCancel}
	}
	return &inlineProfileEditor{area: &area, original: text, focus: profileEditorText, crlf: crlf}
}

func (m *Model) focusInlineProfileEditor(id string) tea.Cmd {
	e := m.profileDialogs.editor.inline
	m.endProfileTextareaSelection()
	e.focus = id
	if e.area == nil {
		return nil
	}
	if id == profileEditorText {
		return e.area.Focus()
	}
	e.area.Blur()
	return nil
}

func (m *Model) inlineProfileEditorInput(msg tea.Msg) tea.Cmd {
	e := m.profileDialogs.editor.inline
	if e == nil || e.area == nil || e.focus != profileEditorText || m.busy || m.quitting || len(m.targets) == 0 {
		return nil
	}
	before := e.area.Value()
	cmd, failure := e.area.Handle(msg, before)
	if failure != "" {
		m.failure = m.tr(failure)
		return nil
	}
	if next := e.area.Value(); next != before {
		m.syncInlineDraft()
		m.failure = ""
	}
	return cmd
}

func (m *Model) inlineProfileEditorActivate(id string) tea.Cmd {
	e := m.profileDialogs.editor.inline
	if e.discardPrompt() {
		switch id {
		case profileEditorContinue:
			if e.preview != nil {
				return m.focusInlineProfileEditor(profileEditorPreview)
			}
			return m.focusInlineProfileEditor(profileEditorText)
		case profileEditorDiscard:
			m.closeProfileEditor()
		}
		return nil
	}
	switch id {
	case yamlToolZoom, yamlToolPaste, yamlToolFormat:
		if m.busy || m.quitting || e.area == nil || !m.targetVisible(id) {
			return nil
		}
		switch id {
		case yamlToolZoom:
			e.zoomed = !e.zoomed
			m.hover = ""
			if !e.zoomed && !m.canFloatDocument() && e.focus == id {
				return m.focusInlineProfileEditor(profileEditorText)
			}
		case yamlToolPaste:
			focus := m.focusInlineProfileEditor(profileEditorText)
			return tea.Batch(focus, m.requestYAMLClipboard(e.area))
		case yamlToolFormat:
			if m.formatEditableYAML(e.area) {
				m.syncInlineDraft()
			}
		}
	case profileEditorCancel:
		if e.dirty {
			m.hover = ""
			return m.focusInlineProfileEditor(profileEditorContinue)
		}
		m.closeProfileEditor()
	case profileEditorPreview:
		if e.preview != nil {
			return m.focusInlineProfileEditor(profileEditorPreview)
		}
	case profileEditorExternal:
		if m.inlineOverrideEditor() {
			if m.targetVisible(id) {
				return m.prepareOverrideExternal()
			}
			return nil
		}
		if e.area == nil {
			profileID := m.name
			m.closeProfileEditor()
			return m.openProfileEditor(profileID, app.ProfileConfiguration)
		}
	case profileEditorSave:
		if e.dirty && (e.area != nil || e.preview != nil) {
			return m.saveProfileEditor(e.draftBytes())
		}
	}
	return nil
}

func (m *Model) inlineProfileEditorKey(key tea.KeyPressMsg) tea.Cmd {
	e := m.profileDialogs.editor.inline
	name := key.String()
	if e.discardPrompt() {
		if name == "esc" {
			return m.inlineProfileEditorActivate(profileEditorContinue)
		}
		if len(m.targets) == 0 {
			return nil
		}
		switch name {
		case "tab", "shift+tab", "left", "right", "up", "down":
			next := profileEditorContinue
			if e.focus == profileEditorContinue {
				next = profileEditorDiscard
			}
			return m.focusInlineProfileEditor(next)
		case "enter", "space", " ":
			return m.inlineProfileEditorActivate(e.focus)
		}
		return nil
	}
	if name == "esc" {
		return m.inlineProfileEditorActivate(profileEditorCancel)
	}
	if len(m.targets) == 0 {
		return nil
	}
	switch name {
	case "tab", "shift+tab":
		var ids []string
		if e.area != nil {
			ids = append(ids, profileEditorText)
		} else if e.preview != nil {
			ids = append(ids, profileEditorPreview)
		}
		ids = m.appendYAMLToolFocus(ids)
		for _, button := range m.inlineProfileEditorButtons() {
			if !button.Options.Disabled {
				ids = append(ids, button.ID)
			}
		}
		if next := widget.NextFocus(ids, e.focus, name == "shift+tab"); next != "" {
			return m.focusInlineProfileEditor(next)
		}
		return nil
	case "ctrl+s":
		return m.inlineProfileEditorActivate(profileEditorSave)
	case "ctrl+z":
		if e.externalUndo != nil {
			return m.undoOverrideExternal()
		}
	}
	if e.preview != nil && e.focus == profileEditorPreview {
		return e.preview.Scroll(key)
	}
	if e.focus == profileEditorText {
		return m.inlineProfileEditorInput(key)
	}
	if name == "enter" || name == "space" || name == " " {
		return m.inlineProfileEditorActivate(e.focus)
	}
	return nil
}

func (m *Model) inlineProfileEditorButtons() []widget.ButtonSpec {
	if m.busy {
		return nil
	}
	e := m.profileDialogs.editor.inline
	cancel := m.modalButton(profileEditorCancel, m.tr("wizard.cancel"), widget.ButtonSecondary, e.focus)
	if e.area == nil && !m.inlineOverrideEditor() {
		external := m.modalButton(profileEditorExternal, m.tr("profile_editor.external"), widget.ButtonPrimary, e.focus)
		return []widget.ButtonSpec{cancel, external}
	}
	save := m.modalButton(profileEditorSave, m.tr("profile_settings.save"), widget.ButtonPrimary, e.focus)
	save.Options.Disabled = !e.dirty
	return []widget.ButtonSpec{cancel, save}
}

func (m *Model) renderInlineProfileDiscard(base string) (string, []layout.Region) {
	e := m.profileDialogs.editor.inline
	width := min(60, m.width)
	const padding = widget.DialogPadding
	inner := width - 2*padding
	keep := m.modalButton(profileEditorContinue, m.tr("profile_editor.continue"), widget.ButtonSecondary, e.focus)
	discard := m.modalButton(profileEditorDiscard, m.tr("customization.discard"), widget.ButtonDanger, e.focus)
	if inner < max(keep.Width(), discard.Width()) {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	buttons := widget.FooterButtons(inner, keep, discard)
	lines := strings.Split(layout.Wrap(m.tr("customization.confirm.discard"), inner), "\n")
	height := 3 + len(lines) + len(buttons.Lines)
	if height > m.modalHeight() {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	surface := m.newModalSurface(width, height)
	for i, line := range lines {
		surface.Put(padding, 1+i, theme.Render(line, theme.Foreground, modalBackground, false))
	}
	hits := surface.PutBlock(padding, 2+len(lines), buttons)
	return surface.Render(base), hits
}

func (m *Model) renderInlineProfileEditor(base string) (string, []layout.Region) {
	e := m.profileDialogs.editor.inline
	if e.discardPrompt() {
		return m.renderInlineProfileDiscard(base)
	}
	width, height := m.width, m.modalHeight()
	if m.canFloatDocument() && !e.zoomed {
		width, height = min(112, width-10), min(34, height-4)
	}
	if width < 24 || height < 8 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	const padding = widget.DialogPadding
	inner := width - 2*padding
	actions := m.inlineProfileEditorButtons()
	buttons := widget.FooterButtons(inner, actions...)
	if (e.area != nil || e.preview != nil) && !m.busy && !m.quitting {
		showZoom := e.area != nil && (e.zoomed || m.canFloatDocument())
		if !showZoom && e.focus == yamlToolZoom {
			m.focusInlineProfileEditor(profileEditorText)
		}
		buttons = m.yamlFooter(inner, e.focus, yamlFooterTools{
			editable: e.area != nil, showZoom: showZoom, zoomed: e.zoomed, external: m.inlineOverrideEditor(),
		}, actions...)
	}
	status, color := m.failure, theme.Error
	if m.busy {
		status, color = m.message, theme.Muted
	} else if status == "" && m.inlineOverrideEditor() && e.dirty {
		status, color = m.tr("customization.dirty"), theme.Warning
		if m.profileDialogs.editor.document.ID != "" && e.clearsOverride {
			status = m.tr("profile_editor.override_remove_on_save")
		}
	}
	if e.area == nil && e.preview == nil {
		width = min(width, 72)
		inner = width - 2*padding
		buttons = widget.FooterButtons(inner, m.inlineProfileEditorButtons()...)
		status, color = m.tr("profile_editor.inline_unavailable"), theme.Muted
		height = min(height, 4+len(buttons.Lines)+strings.Count(layout.Wrap(status, inner), "\n"))
	}
	var statusLines []string
	for _, line := range strings.Split(layout.Wrap(layout.Clean(status), inner), "\n") {
		if line != "" {
			statusLines = append(statusLines, theme.Render(line, color, modalBackground, false))
		}
	}
	if e.preview != nil && !m.busy {
		hint := m.tr("profile_editor.override_preview")
		for _, line := range strings.Split(layout.Wrap(hint, inner), "\n") {
			statusLines = append(statusLines, theme.Render(line, theme.Muted, modalBackground, false))
		}
	}
	footerY := height - 1 - len(buttons.Lines)
	bodyTop := 3
	if m.inlineOverrideEditor() {
		bodyTop = 2 // Only the scope title above the YAML.
	}
	if (e.area != nil || e.preview != nil) && footerY-bodyTop-len(statusLines) < 2 {
		// Reclaim the blank row before the editor at the bottom size limit.
		bodyTop = 2
		statusLines = statusLines[:min(len(statusLines), max(0, footerY-bodyTop-2))]
		if footerY-bodyTop-len(statusLines) < 2 {
			return m.renderModalNotice(m.resizeDialogMessage())
		}
	}
	areaHeight := footerY - bodyTop - len(statusLines)
	surface := m.newModalSurface(width, height)
	name := m.profileDisplayName(m.name)
	title := m.tr("profile_editor.inline_title", name)
	if m.inlineOverrideEditor() {
		title = m.tr("profile_editor.override_local_title", name)
		if m.profileDialogs.editor.document.ID == "" {
			title = m.tr("profile_editor.override_global_title")
		}
	}
	surface.Put(padding, 1, lipgloss.NewStyle().Bold(true).Render(layout.Crop(title, inner)))
	var hits []layout.Region
	if e.area != nil {
		block := layout.Block{Lines: e.area.Lines(inner, areaHeight)}
		if !m.busy {
			block.Targets = []layout.Region{{ID: profileEditorText, W: inner, H: len(block.Lines)}}
		}
		hits = surface.PutBlock(padding, bodyTop, block)
	} else if e.preview != nil {
		e.preview.SetSize(inner, areaHeight)
		block := layout.Block{Lines: strings.Split(e.preview.YAMLView(e.focus == profileEditorPreview), "\n")}
		if !m.busy {
			block.Targets = []layout.Region{{ID: profileEditorPreview, W: inner, H: areaHeight}}
		}
		hits = surface.PutBlock(padding, bodyTop, block)
	}
	for i, line := range statusLines {
		surface.Put(padding, footerY-len(statusLines)+i, line)
	}
	// Keep validation and fallback explanations clear, but let help sit
	// directly above the tool when the yellow unsaved status is showing.
	if m.inlineOverrideEditor() && color != theme.Warning {
		for i := range buttons.Targets {
			if buttons.Targets[i].Tooltip.MessageKey != "" {
				buttons.Targets[i].Tooltip.AvoidAbove = len(statusLines)
			}
		}
	}
	hits = append(hits, surface.PutBlock(padding, footerY, buttons)...)
	return surface.Render(base), hits
}
