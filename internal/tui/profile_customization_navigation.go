package tui

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (c *customizationEditor) placements() []string {
	if c.Page.Name == "rule-placement" {
		return []string{"prepend", "append"}
	}
	return nil
}

func (m *Model) activateCustomizationRow(index int) tea.Cmd {
	c := &m.profileDialogs.customization
	if c.IncrementalPage() {
		if index < 0 || index >= c.RowCount() {
			return nil
		}
		c.Page.Selected = index
		return m.focusIncremental(overrides.ListID)
	}
	if c.Page.Name == "hub" {
		if index == overrides.GlobalItem {
			return m.openWorkspaceGlobalOverride(overrides.RowID(index))
		}
		if c.SelectRail(index, m.customizationWide(), false) {
			m.failure = ""
		}
		return nil
	}
	rows := c.placements()
	if index < 0 || index >= len(rows) {
		return nil
	}
	c.Page.Selected, c.Page.Focus = index, overrides.ListID
	return m.openCustomizationInput(rows[index], m.tr("customization.rule_placeholder"))
}

func (m *Model) openWorkspaceGlobalOverride(trigger string) tea.Cmd {
	c := &m.profileDialogs.customization
	if !c.WorkspacePage() || !m.targetVisible(trigger) {
		return nil
	}
	if c.Dirty {
		m.failure = m.tr("customization.finish_draft")
		return nil
	}
	c.Page.Focus = trigger
	c.SyncRailFocus()
	return m.openGlobalOverride()
}

func (m *Model) customizationConfirm() tea.Cmd {
	c := &m.profileDialogs.customization
	switch c.Confirmation {
	case "discard":
		if c.ParentIsEditor() {
			c.Back()
			m.closeIncrementalEditor()
		} else {
			m.closeCustomization()
		}
	case "delete":
		return m.changeGlobalCustomizationOverride(true)
	}
	return nil
}

func (m *Model) customizationClick(id string) tea.Cmd {
	c := &m.profileDialogs.customization
	if m.busy || m.quitting {
		return nil
	}
	if handled, cmd := m.incrementalClick(id); handled {
		return cmd
	}
	if raw, ok := strings.CutPrefix(id, overrides.RailPrefix); ok {
		if index, err := strconv.Atoi(raw); err == nil && m.workspacePreviewInRail() && c.Depth() == 1 && m.targetVisible(id) {
			if index == overrides.GlobalItem {
				return m.openWorkspaceGlobalOverride(id)
			}
			if c.SelectRail(index, true, false) {
				m.failure = ""
			}
		}
		return nil
	}
	if i, ok := overrides.RowIndex(id); ok {
		if c.Page.Name != "hub" || m.targetVisible(id) {
			return m.activateCustomizationRow(i)
		}
		return nil
	}
	if tab, ok := strings.CutPrefix(id, overrides.PreviewPrefix); ok && c.AggregatePreview(m.customizationWide()) && m.targetVisible(id) && slices.Contains(overrides.PreviewTabs[:], tab) {
		c.PreviewTab, c.Page.Focus = tab, id
		return nil
	}
	switch id {
	case customizationDiffLocal, customizationDiffAll:
		if m.overrideView().DiffShown() && m.targetVisible(id) {
			c.FullDiff = id == customizationDiffAll
			c.Page.Focus = id
		}
	case overrides.RailPreview:
		if c.Page.Name == "hub" && m.targetVisible(id) {
			c.Page.Focus = id
			if !m.customizationWide() {
				c.Open("preview", c.PreviewFocus)
				if c.Page.Focus == "" {
					c.Page.Focus = overrides.PreviewPrefix + c.PreviewTab
				}
			}
		}
	case overrides.IncrementalEditID:
		if kind := c.PreviewKind(); kind != "" && m.targetVisible(id) {
			m.failure, m.message = "", ""
			c.Page.Focus = id
			c.Open(kind, overrides.ListID)
			return c.BeginEditor(m.locale)
		}
	case overrides.DocumentID:
		c.Page.Focus = overrides.DocumentID
	case overrides.OpenDocumentID:
		if cmd := m.openWorkspaceDocument(); cmd != nil {
			c.Page.Focus = overrides.OpenDocumentID
			return cmd
		}
	case overrides.ToggleID:
		if c.Page.Name != globalOverridePage {
			return nil
		}
		c.Page.Focus = overrides.ToggleID
		return m.changeGlobalCustomizationOverride(false)
	case overrides.DeleteID:
		if c.Page.Name != globalOverridePage || c.Global == nil || len(c.Global.Bytes) == 0 {
			return nil
		}
		if c.Dirty {
			m.failure = m.tr("customization.finish_draft")
			return nil
		}
		c.Page.Focus = overrides.DeleteID
		c.Confirmation = "delete"
		c.Open("confirm", overrides.BackID)
	case overrides.EditID:
		return m.editCustomizationOverride()
	case customText:
		c.Page.Focus = customText
		return c.Text.Focus()
	case overrides.ReferencesID:
		m.openIncrementalReferences()
	case overrides.BackID:
		return m.customizationBack()
	case overrides.CloseID:
		if c.WorkspacePage() && m.targetVisible(id) {
			m.requestCustomizationClose()
		}
	case overrides.SaveID:
		switch c.Page.Name {
		case "confirm":
			return m.customizationConfirm()
		case "input":
			return m.submitCustomizationText()
		}
		return m.saveCustomization()
	case customAdd:
		switch c.Page.Name {
		case "rules":
			c.Open("rule-placement", overrides.ListID)
		case "proxies", "groups":
			key := "proxy_placeholder"
			if c.Page.Name == "groups" {
				key = "group_placeholder"
			}
			return m.openCustomizationInput("add-outbound", m.tr("customization."+key))
		}
	}
	return nil
}

func (m *Model) customizationKey(key tea.KeyPressMsg) tea.Cmd {
	c := &m.profileDialogs.customization
	if c.IncrementalPage() && !m.busy && !m.quitting {
		if handled, cmd := m.incrementalKey(key); handled {
			return cmd
		}
	}
	if key.String() == "esc" {
		return m.customizationBack()
	}
	if m.busy || m.quitting {
		return nil
	}
	if key.String() == "ctrl+s" && c.Page.Name == "input" {
		return m.submitCustomizationText()
	}
	if c.Page.Focus == customText && key.String() != "tab" && key.String() != "shift+tab" {
		return m.customizationTextInput(key)
	}
	// A short workspace can still paint its return and edit actions
	// when there is no room for a document or all its controls.
	workspace := c.WorkspacePage()
	if c.Page.Focus == overrides.DocumentID {
		switch key.String() {
		case "up", "down", "left", "right", "h", "j", "k", "l", "pgup", "pgdown", "home", "end":
			if !workspace || m.targetVisible(overrides.DocumentID) {
				return c.Inline.Scroll(key)
			}
			return nil
		}
	}
	if m.overrideView().DiffShown() && workspaceDiffScopeID(c.Page.Focus) &&
		(key.String() == "left" || key.String() == "right") {
		step := 1
		if key.String() == "left" {
			step = -1
		}
		if id := m.workspaceDiffScopeControl(false).NextFocus(step); m.targetVisible(id) {
			c.Page.Focus = id
		}
		return nil
	}
	if (c.Page.Name == "hub" || m.workspacePreviewInRail()) && m.customizationHomeDirection(key.String()) {
		return nil
	}
	switch key.String() {
	case "tab", "shift+tab":
		focus := m.customizationFocusOrder()
		if workspace {
			rail := m.profileDialogs.customization.RailIDs(m.customizationWide())
			focus = slices.DeleteFunc(focus, func(id string) bool { return !m.targetVisible(id) && !slices.Contains(rail, id) })
			if len(focus) == 0 {
				return nil
			}
		}
		c.Page.Focus = widget.NextFocus(focus, c.Page.Focus, key.String() == "shift+tab")
		if c.Page.Name == "hub" {
			c.SyncRailFocus()
		}
		if c.Page.Focus == customText {
			return c.Text.Focus()
		}
		if c.Page.Name == "input" {
			c.Text.Blur()
		}
	case "up", "k", "down", "j", "pgup", "pgdown", "home", "end":
		c.movePlacement(key.String())
	case "enter", "space":
		// Navigation in a compact list opens a new screen only on Enter or click.
		if key.String() == "space" && c.Page.Name == "hub" && !m.customizationWide() && slices.Contains(m.profileDialogs.customization.RailIDs(m.customizationWide()), c.Page.Focus) {
			return nil
		}
		if workspace && !m.targetVisible(c.Page.Focus) {
			return nil
		}
		if c.Page.Focus == overrides.DocumentID {
			return m.openWorkspaceDocument()
		}
		if c.Page.Focus == overrides.ListID {
			return m.activateCustomizationRow(c.Page.Selected)
		}
		return m.customizationClick(c.Page.Focus)
	case "a":
		return m.customizationClick(customAdd)
	}
	return nil
}

func (c *customizationEditor) movePlacement(key string) {
	if c.Page.Name != "rule-placement" {
		return
	}
	switch key {
	case "up", "k", "pgup", "home":
		c.Page.Selected = 0
	case "down", "j", "pgdown", "end":
		c.Page.Selected = 1
	}
	c.Page.Focus = overrides.ListID
}
