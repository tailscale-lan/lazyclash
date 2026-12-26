package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) closeIncrementalEditor() {
	c := &m.profileDialogs.customization
	if c.FinishEditor(false) {
		m.failure, m.message = "", ""
		return
	}
	m.closeCustomization()
}

func (m *Model) incrementalLabel(key string, args ...any) string {
	return m.tr("customization.editor."+key, args...)
}

func (m *Model) incrementalFocusOrder() []string {
	c := &m.profileDialogs.customization
	ids := m.overrideView().EditorFocus(m.targets)
	if c.Editor.Mode == overrides.YAMLMode {
		ids = m.appendYAMLToolFocus(ids)
	}
	for _, button := range m.overrideView().Buttons() {
		if !button.Options.Disabled {
			ids = append(ids, button.ID)
		}
	}
	return ids
}

func (m *Model) focusIncremental(id string) tea.Cmd {
	c := &m.profileDialogs.customization
	if c.Editor.Area(c.Page.Focus) != nil {
		m.endProfileTextareaSelection()
	}
	return c.FocusEditor(id)
}

func (m *Model) incrementalTextInput(msg tea.Msg) tea.Cmd {
	if m.busy || m.quitting {
		return nil
	}
	cmd, changed, problem := m.profileDialogs.customization.EditInput(msg)
	if problem != "" {
		m.failure = m.tr(problem)
	} else if changed {
		m.failure = ""
	}
	return cmd
}

func (m *Model) ownsIncrementalMenu() bool {
	switch m.menu.Anchor().ID {
	case overrides.RuleTypeID, overrides.PolicyID, overrides.GroupTypeID:
		return true
	}
	return false
}

func (m *Model) openIncrementalMenu(id string, selector widget.Select) {
	if len(selector.Items) == 0 {
		return
	}
	m.focusIncremental(id)
	m.hover = ""
	m.layout()
	if target, ok := layout.Find(m.targets, id); ok {
		selector.Show(&m.menu, target)
	}
}

func (m *Model) applyIncrementalChoice(result widget.MenuResult) {
	if !result.Closed {
		return
	}
	m.hover = ""
	if result.Action != "" && m.form == customizationForm && !m.busy && !m.quitting {
		m.profileDialogs.customization.ApplyChoice(m.menu.Anchor().ID, result.Action)
	}
}

func (m *Model) incrementalKey(key tea.KeyPressMsg) (bool, tea.Cmd) {
	if strings.HasPrefix(m.hover, overrides.MemberPrefix) {
		m.hover = ""
	}
	c := &m.profileDialogs.customization
	e := &c.Editor
	focus := c.Page.Focus
	name := key.String()
	switch name {
	case "left", "right":
		step := 1
		if name == "left" {
			step = -1
		}
		if next := m.overrideView().ModeTabs(m.controlShape()).NextFocus(step); next != "" {
			return true, m.focusIncremental(next)
		}
	case "esc":
		return true, m.customizationBack()
	case "tab", "shift+tab":
		ids := m.incrementalFocusOrder()
		if next := widget.NextFocus(ids, focus, name == "shift+tab"); next != "" {
			return true, m.focusIncremental(next)
		}
		return true, nil
	case "ctrl+s":
		if e.Mode == overrides.YAMLMode {
			if key.IsRepeat {
				return true, nil
			}
			return true, m.saveCustomization()
		}
	}
	if e.Input(focus) != nil {
		if name == "enter" {
			if key.IsRepeat || !m.targetVisible(focus) {
				e.FollowFocus = true
				return true, nil
			}
			if focus == overrides.FilterID {
				return true, m.focusIncremental(overrides.ListID)
			}
			return m.incrementalKey(tea.KeyPressMsg{Code: tea.KeyTab})
		}
		return true, m.incrementalTextInput(key)
	}
	if e.Area(focus) != nil && (focus == overrides.YAMLTextID || name != "pgup" && name != "pgdown") {
		return true, m.incrementalTextInput(key)
	}
	switch name {
	case "up", "down", "pgup", "pgdown", "home", "end":
		delta := 1
		if name == "up" || name == "pgup" || name == "home" {
			delta = -1
		}
		if name == "up" || name == "down" {
			if selector, ok := c.Selector(focus); ok {
				if key.IsRepeat || !m.targetVisible(focus) {
					e.FollowFocus = true
					return true, nil
				}
				m.openIncrementalMenu(focus, selector)
				return true, nil
			}
		}
		if focus == overrides.ListID || focus == overrides.MemberRowsID {
			m.moveIncrementalSelection(name, delta)
			return true, nil
		}
		if name == "pgup" || name == "pgdown" {
			e.ScrollBy(delta * max(1, e.PageSize-1))
			return true, nil
		}
	case "enter", "space", " ":
		if key.IsRepeat || focus == overrides.ListID {
			return true, nil
		}
		target := c.FocusTarget()
		if target == "" || !m.targetVisible(target) {
			e.FollowFocus = true
			return true, nil
		}
		return true, m.customizationClick(target)
	case "/":
		if e.Mode == overrides.YAMLMode {
			return true, nil
		}
		return true, m.focusIncremental(overrides.FilterID)
	}
	return false, nil
}

func (m *Model) moveIncrementalSelection(key string, delta int) {
	c := &m.profileDialogs.customization
	if c.Page.Focus == overrides.MemberRowsID {
		m.hover = ""
	}
	c.MoveSelection(key, delta)
}

func (m *Model) incrementalClick(id string) (bool, tea.Cmd) {
	c := &m.profileDialogs.customization
	e := &c.Editor
	if !c.IncrementalPage() {
		return false, nil
	}
	if isYAMLTool(id) {
		if m.busy || m.quitting || e.Mode != overrides.YAMLMode || c.Draft.Token == "" || !m.targetVisible(id) {
			return true, nil
		}
		switch id {
		case yamlToolZoom:
			e.Zoomed = !e.Zoomed
			m.hover = ""
			if !e.Zoomed && !m.incrementalYAMLCanZoom() && c.Page.Focus == id {
				return true, m.focusIncremental(overrides.YAMLTextID)
			}
		case yamlToolPaste:
			focus := m.focusIncremental(overrides.YAMLTextID)
			return true, tea.Batch(focus, m.requestYAMLClipboard(&e.YAML))
		case yamlToolFormat:
			if m.formatEditableYAML(&e.YAML) {
				e.YAMLChanged()
			}
		}
		return true, nil
	}
	if action, index, ok := c.Actions().Parse(id); ok {
		edits, focus, changed := c.ApplyRow(action, index)
		if focus == "" {
			return true, nil
		}
		m.hover, m.failure = "", ""
		cmd := m.focusIncremental(focus)
		if changed {
			return true, m.updateCustomizationEdits(edits)
		}
		return true, cmd
	}
	if next := c.FilterAction(id); next != "" {
		m.failure = ""
		return true, m.focusIncremental(next)
	}
	if next := c.MemberAction(id); next != "" {
		return true, m.focusIncremental(next)
	}
	if e.Input(id) != nil || e.Area(id) != nil {
		return true, m.focusIncremental(id)
	}
	if selector, ok := c.Selector(id); ok {
		m.openIncrementalMenu(id, selector)
		return true, nil
	}
	switch id {
	case overrides.ListID:
		return true, m.focusIncremental(overrides.ListID)
	case overrides.FormTabID:
		if e.Mode == overrides.YAMLMode {
			return true, m.leaveIncrementalYAML()
		}
		return true, m.focusIncremental(id)
	case overrides.YAMLTabID:
		if e.Mode == overrides.FormMode {
			return true, m.setIncrementalMode(overrides.YAMLMode)
		}
		return true, m.focusIncremental(id)
	case overrides.PrependID, overrides.AppendID:
		return true, m.addIncremental(id == overrides.PrependID)
	}
	return false, nil
}

func (m *Model) addIncremental(prepend bool) tea.Cmd {
	field, value := m.overrideView().AdditionInput()
	if field == "" {
		return nil
	}
	edits, changed, err := m.profileDialogs.customization.Add(value, prepend)
	if err != nil {
		m.failure = m.localizeError(err)
		return m.focusIncremental(field)
	}
	if !changed {
		return nil
	}
	id := overrides.AppendID
	if prepend {
		id = overrides.PrependID
	}
	m.focusIncremental(id)
	m.failure = ""
	return m.updateCustomizationEdits(edits)
}

func (m *Model) openIncrementalReferences() {
	title, body := m.overrideView().References()
	if title == "" {
		return
	}
	c := &m.profileDialogs.customization
	c.Page.Focus, c.viewerTitle = overrides.ReferencesID, title
	m.form, m.hover = "runtime-config", ""
	m.profileDialogs.runtimeConfig = document.NewPlainViewer(body)
}
