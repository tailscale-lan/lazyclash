package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) rememberWebsiteClick(id string) {
	if m.form == "website-list" {
		m.dialogPointer = widget.PointerFocus(id)
	} else {
		m.pagePointer = widget.PointerFocus(id)
	}
}

func (m *Model) overviewWebsiteDragMouse(event tea.MouseMsg) (bool, tea.Cmd) {
	if _, wheel := event.(tea.MouseWheelMsg); wheel && m.form == "website-list" {
		return false, nil
	}
	count := len(m.overview.Sites())
	columns := overview.WebsitePreviewColumns(m.websiteCardInnerWidth(), count, m.icons())
	if m.form == "website-list" {
		columns = overview.WebsiteListColumns(m.websiteListInnerWidth(), count, m.icons())
	}
	p := event.Mouse()
	result := m.overview.DragMouse(event, m.dragHit(p.X, p.Y).ID, columns, m.websiteInteractionsAvailable() && !m.menu.IsOpen())
	if result.Focus != "" {
		m.tooltip.dismiss()
		m.hover, m.focus = "", result.Focus
		m.rememberWebsiteClick(result.Focus)
	}
	if result.Release {
		m.hover = result.Hover
	}
	if result.From.URL != "" {
		return true, m.relocateWebsite(result.From, result.To, result.After)
	}
	return result.Handled, nil
}
