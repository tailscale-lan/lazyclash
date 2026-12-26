package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

const customizationWideWidth = 110

func (m *Model) customizationWide() bool {
	return m.width >= customizationWideWidth && m.modalHeight() >= 15
}

// A wide workspace can already be browsing the aggregate pane inline.
// Keep that pane active on resize, instead of dropping back to the narrow list.
func (m *Model) keepWorkspacePreviewOnResize(wasWide bool) {
	c := &m.profileDialogs.customization
	if !wasWide || m.customizationWide() || c.Page.Name != "hub" || m.form != customizationForm && c.viewerTitle == "" {
		return
	}
	focus := c.Page.Focus
	if focus != overrides.DocumentID && focus != overrides.OpenDocumentID && focus != overrides.CloseID && !workspaceDiffScopeID(focus) && !strings.HasPrefix(focus, overrides.PreviewPrefix) {
		return
	}
	c.Page.Focus = overrides.RailPreview
	c.Open("preview", focus)
}

func (m *Model) workspacePreviewInRail() bool {
	c := &m.profileDialogs.customization
	return m.customizationWide() && c.RailVisible(true)
}

func (m *Model) customizationHomeDirection(key string) bool {
	c := &m.profileDialogs.customization
	page := c.Page.Name
	moved := c.MoveRail(key, m.customizationWide())
	if page != c.Page.Name && c.Page.Name != "hub" {
		m.failure = ""
	}
	return moved
}

func (m *Model) openWorkspaceDocument() tea.Cmd {
	if m.overrideView().ExpandLabel() == "" ||
		!m.profileDialogs.customization.Scope() && !m.targetVisible(overrides.OpenDocumentID) {
		return nil
	}
	title, raw, _ := m.overrideView().Document()
	return m.openCustomizationPreview(title, raw)
}
