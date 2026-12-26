package tui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) incrementalYAMLCanZoom() bool {
	// Mid-width views can also reclaim the two rows above the editor.
	return m.canFloatDocument() || m.width >= 60 && m.height >= 24
}

func (m *Model) renderIncremental(base string) (string, []layout.Region) {
	c := &m.profileDialogs.customization
	e := &c.Editor
	width, height := m.width, m.modalHeight()
	editingYAML := e.Mode == overrides.YAMLMode
	expanded := editingYAML && e.Zoomed
	wide := m.canFloatDocument() && !expanded
	headerRows := 0
	if wide {
		width, height = min(120, width-10), min(34, height-4)
		if frame.SidebarVisible(m.width, m.height) {
			width = min(width, m.width-frame.SidebarWidth-2)
		}
	} else if !expanded && width >= 60 && m.height >= 24 {
		headerRows = 2
		height -= headerRows
	}
	if width < 28 || height < 10 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	const pad = widget.DialogPadding
	inner := width - 2*pad
	showList := !editingYAML
	caption := m.incrementalLabel(c.Page.Name)
	if name := m.customizationProfileName(); name != "" {
		caption += "  ·  " + name
	}
	tabs := m.overrideView().ModeTabs(m.controlShape())
	tabs.Reserve = ansi.StringWidth(caption) + 1
	mode := tabs.Layout(inner)
	tabWidth := lipgloss.Width(mode.Lines[0])
	buttons := m.overrideView().Buttons()
	actions := widget.FooterButtons(inner, buttons...)
	if editingYAML && c.Draft.Token != "" && !m.busy && !m.quitting {
		showZoom := expanded || m.incrementalYAMLCanZoom()
		if !showZoom && c.Page.Focus == yamlToolZoom {
			m.focusIncremental(overrides.YAMLTextID)
		}
		actions = m.yamlFooter(inner, c.Page.Focus, yamlFooterTools{editable: true, showZoom: showZoom, zoomed: expanded}, buttons...)
	}
	footerRow := height - max(1, len(actions.Lines)) - 1
	bodyTop := 1 + len(mode.Lines)
	status, statusColor := m.customizationStatus()
	if !m.busy && m.failure == "" && c.Draft.BuildError == nil && !c.HasUnstagedYAML() && (c.Dirty || m.message == "") && c.Page.Name == "rules" &&
		slices.ContainsFunc(c.Draft.View.Notices, func(notice mihomo.EditNotice) bool { return notice.Code == "diagnostic.edits.afterMatch" }) {
		status, statusColor = m.tr("diagnostic.edits.afterMatch"), theme.Warning
	}
	if !m.busy {
		if warning := m.overrideView().DeleteWarning(); warning != "" {
			status, statusColor = warning, theme.Warning
		}
	}
	// Keep the editor viewport stable while a preview starts or finishes.
	reserveStatus := status != "" || showList
	if reserveStatus {
		footerRow--
	}
	bodyHeight := footerRow - bodyTop
	if bodyHeight < 2 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	surface := m.newModalSurface(width, height)
	if headerRows > 0 {
		bounds := surface.Bounds
		bounds.Y = headerRows
		surface = widget.NewSurface(bounds, m.width, m.height, modalBackground, false)
	}

	var hits []layout.Region
	hits = append(hits, surface.PutBlock(pad+inner-tabWidth, 1, mode)...)
	captionWidth := max(1, inner-tabWidth-1)
	surface.Put(pad, 1, lipgloss.NewStyle().Bold(true).Render(layout.Crop(caption, captionWidth)))

	if c.Draft.Token != "" {
		hits = append(hits, m.overrideView().PaintEditor(surface, pad, bodyTop, inner, bodyHeight, wide)...)
	}
	if status != "" {
		surface.Put(pad, footerRow, theme.Render(layout.Crop(layout.Clean(status), inner), statusColor, modalBackground, false))
	}
	if reserveStatus {
		footerRow++
	}
	hits = append(hits, surface.PutBlock(pad, footerRow, actions)...)
	if m.busy {
		hits = nil
	}
	if wide && frame.SidebarVisible(m.width, m.height) && surface.Bounds.X < frame.SidebarWidth {
		// A centered dialog can cut through the navigation at intermediate widths.
		// Use a uniform backdrop beside the dialog so partial labels never show.
		row := theme.Backdrop(strings.Repeat(" ", m.width))
		band := strings.Repeat(row+"\n", height-1) + row
		base = layout.Overlay(base, band, 0, surface.Bounds.Y, m.width, m.height)
	}
	screen := surface.Render(base)
	if m.menu.IsOpen() && m.ownsIncrementalMenu() {
		m.reanchorMenu(hits)
		screen = m.renderMenu(screen, surface.Bounds.Y+bodyTop+bodyHeight)
	}
	return screen, hits
}

func (m *Model) overrideView() overrides.View {
	c := &m.profileDialogs.customization
	expanded := ""
	if m.menu.IsOpen() && m.ownsIncrementalMenu() {
		expanded = m.menu.Anchor().ID
	}
	return overrides.View{
		Workspace: &c.Workspace, Wide: m.customizationWide(), Locale: m.locale, Expanded: expanded,
		LocalDiff: c.localDiff.LocalDiff, Saving: m.busy && m.job == "profile.customization.save",
		ControlState: widget.ControlState{Icons: m.icons(), PointerFocus: m.dialogPointer, Focus: c.Page.Focus, Hover: m.hover, Surface: modalBackground, Plain: m.lowColor(), Disabled: m.busy || m.quitting || m.form != customizationForm},
	}
}
