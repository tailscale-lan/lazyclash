package tui

import (
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const settingsSectionsID = "settings.sections"

func (m *Model) settingsPageHeader() pageHeader {
	var header pageHeader
	if m.snapshot.Capabilities.Scope == "system" {
		header.summary = m.tr("settings.instance.system")
		header.compactSummary = header.summary
	}
	enabled := !m.quitting && m.settings.Number.ID == ""
	if section := m.settings.Shortcut; section != "" {
		id := "settings.returnOverview"
		if section == "settings.network" {
			id = "network.returnOverview"
		}
		header.actions = append(header.actions, headerAction{id, m.tr("dashboard.website.back"), m.icons().Glyph(widget.IconReturn), enabled})
	}
	if m.viewport().Width >= settings.ColumnsMinWidth {
		return header
	}
	label := m.tr(settingsSectionsID)
	arrow := " " + m.icons().SelectGlyph(widget.SelectIcon(m.menu.SelectOpen(settingsSectionsID)))
	header.actions = append(header.actions, headerAction{settingsSectionsID, "/ " + label + arrow, "/ " + label, enabled})
	return header
}

func (m *Model) settingsSectionLinks() []settings.SectionLink {
	o := m.navigationOptions()
	return o.settingsView().SectionLinks(dashboardBodyWidth(o))
}

func (m *Model) settingsSectionSelect() widget.Select {
	var selectSection widget.Select
	for _, link := range m.settingsSectionLinks() {
		id := link.Bounds.ID
		selectSection.Items = append(selectSection.Items, widget.MenuItem{ID: id, Label: m.tr(id)})
		if link.Focused.ID != "" {
			selectSection.Value = id
		}
	}
	return selectSection
}

func (m *Model) openSettingsSections() {
	if !m.pageSelectionMenuAvailable("settings") || m.menu.IsOpen() || m.settings.Number.ID != "" {
		return
	}
	// Keep the previous body focus and scroll when / is dismissed.
	m.hover = ""
	m.settingsSectionSelect().Show(&m.menu, m.settingsSectionsAnchor(m.targets))
}

func (m *Model) settingsSectionsAnchor(targets []layout.Region) layout.Region {
	for _, hit := range targets {
		if hit.ID == settingsSectionsID {
			return hit
		}
	}
	// The keyboard shortcut also works without a visible header button.
	// Position the popup at the right edge without adding a Tab or mouse target.
	g := m.viewport()
	return layout.Region{ID: settingsSectionsID, X: g.HeaderX + g.HeaderWidth - 1, Y: g.HeaderY, W: 1, H: 1, SelectRight: true}
}

func (m *Model) jumpToSettingsSection(section string) {
	for _, link := range m.settingsSectionLinks() {
		if link.Bounds.ID == section {
			m.settings.PointerFocus = false
			m.focus, m.hover = link.First.ID, ""
			link.Focused = link.First
			m.revealSettingsLink(link)
			return
		}
	}
}

func (m *Model) revealSettingsLink(link settings.SectionLink) {
	if link.Focused.ID == link.First.ID || m.settings.Shortcut == link.Bounds.ID && link.Focused.ID == "install" {
		card := link.Bounds
		card.H = min(card.H, max(1, m.viewport().Height))
		m.revealBodyTarget(card)
	}
	m.revealBodyTarget(link.Focused)
}

func (m *Model) openOverviewSettings(section, target string) {
	m.browsePage("settings")
	m.settings.Shortcut = section
	m.settings.PointerFocus = false
	m.focus = target

	m.revealSettingsFocus()
}

func (m *Model) revealSettingsFocus() {
	for _, link := range m.settingsSectionLinks() {
		if link.Focused.ID == "" {
			continue
		}
		m.revealSettingsLink(link)
		return
	}
}
