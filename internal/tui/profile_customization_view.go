package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) customizationFocusOrder() []string {
	if m.profileDialogs.customization.IncrementalPage() {
		return m.incrementalFocusOrder()
	}
	focus := m.profileDialogs.customization.RailIDs(m.customizationWide())
	c := &m.profileDialogs.customization
	if c.AggregatePreview(m.customizationWide()) && c.Draft.Token != "" {
		for _, tab := range overrides.PreviewTabs {
			focus = append(focus, overrides.PreviewPrefix+tab)
		}
		focus = append(focus, overrides.DocumentID)
	} else if c.Page.Name == "rule-placement" {
		focus = append(focus, overrides.ListID)
	}
	if c.Scope() {
		if _, present, _ := c.Override(c.Page.Name == globalOverridePage); present {
			focus = append(focus, overrides.DocumentID)
		}
	} else if c.IncrementalPreview() && c.SavedIncrementalYAML() != "" {
		focus = append(focus, overrides.DocumentID)
	}
	if c.Page.Name == "input" {
		focus = append(focus, customText)
	}
	if m.overrideView().DiffShown() {
		focus = append(focus, customizationDiffLocal, customizationDiffAll)
	}
	for _, button := range m.overrideView().Buttons() {
		focus = append(focus, button.ID)
	}
	return focus
}

func (m *Model) customizationTitle() string {
	c := &m.profileDialogs.customization
	if c.Page.Name == "input" {
		return m.tr("customization." + c.Operation)
	}
	if c.Page.Name == "hub" {
		name := m.customizationProfileName()
		if name != "" {
			return m.tr("profile_menu.override") + " · " + name
		}
		return m.tr("profile_menu.override")
	}
	if c.Page.Name == globalOverridePage {
		return m.tr("customization.global")
	}
	return m.tr("customization." + c.Page.Name)
}

func (m *Model) customizationProfileName() string {
	draft := &m.profileDialogs.customization.Draft
	return profile.DisplayName(draft.ProfileName, draft.ProfileID)
}

func (m *Model) customizationStatus() (string, string) {
	c := &m.profileDialogs.customization
	switch {
	case m.busy:
		return m.message, theme.Muted
	case m.failure != "":
		return m.failure, theme.Error
	case c.Page.Name == globalOverridePage && !c.Dirty:
		return m.message, theme.Muted
	case !c.WorkspacePage() && c.Draft.BuildError != nil && !c.HasUnstagedYAML():
		return m.localizeError(c.Draft.BuildError), theme.Error
	case c.Dirty || c.HasUnstagedYAML():
		return m.tr("customization.dirty"), theme.Warning
	case m.message != "":
		return m.message, theme.Muted
	case !c.WorkspacePage() && len(c.Draft.View.Notices) != 0:
		return m.tr("customization.notices", len(c.Draft.View.Notices)), theme.Warning
	default:
		return "", theme.Muted
	}
}

func (m *Model) renderCustomization(base string) (string, []layout.Region) {
	c := &m.profileDialogs.customization
	if c.IncrementalPage() {
		return m.renderIncremental(base)
	}
	rows := c.placements()
	width, height := m.width, m.modalHeight()
	wide := m.customizationWide()
	showRail := c.RailVisible(wide)
	if m.canFloatDocument() {
		width, height = min(120, width-10), min(34, height-4)
		if c.Page.Name != "input" && c.Page.Name != "preview" && !showRail && !c.Scope() && !c.IncrementalPreview() {
			height = min(height, max(8, len(rows)+5))
		}
	}
	if width < 24 || height < 7 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	inner := width - 2*widget.DialogPadding
	x, paneWidth := widget.DialogPadding, inner
	railWidth := inner
	if showRail && wide {
		railWidth = min(34, max(28, inner/3))
		x += railWidth + 3
		paneWidth -= railWidth + 3
	}
	focus := m.customizationFocusOrder()
	if !m.busy && len(focus) > 0 && !slices.Contains(focus, c.Page.Focus) {
		c.Page.Focus = focus[0]
	}
	footer := m.customizationFooter(paneWidth, height-3)
	footerRow := height - len(footer.Lines) - 1
	if footerRow < 3 && !(c.WorkspacePage() && footerRow == 2) {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	surface := m.newModalSurface(width, height)
	put := func(row int, value string) { surface.Put(x, row, layout.Crop(value, paneWidth)) }
	status, ink := m.customizationStatus()
	compactStatus := status != "" && c.Page.Name == "hub" && showRail && !wide && height <= 16
	row := 2
	if showRail || c.Scope() || c.IncrementalPreview() || c.Page.Name == "preview" {
		caption := m.tr("profile_menu.override")
		if c.Page.Name == globalOverridePage {
			caption = m.tr("customization.workspace.global_title")
		} else if name := m.customizationProfileName(); name != "" {
			caption += " · " + name
		}
		header := lipgloss.NewStyle().Bold(true).Render(layout.Crop(caption, inner))
		if c.Page.Name == globalOverridePage {
			if _, present, enabled := c.Override(true); present {
				header = layout.Pair(header, m.overrideView().GlobalStatus(enabled), inner)
			}
		}
		surface.Put(widget.DialogPadding, 1, header)
		if !compactStatus && footerRow > 2 {
			surface.Divider(2)
		}
		row = 3
	} else {
		put(1, m.customizationTitle())
	}
	documentEnd := footerRow
	documentPane := c.IncrementalPreview() || c.AggregatePreview(wide) || c.Scope()
	if compactStatus {
		put(2, theme.Render(layout.Clean(status), ink, modalBackground, false))
	} else if status != "" && footerRow-row >= 2 {
		if documentPane {
			documentEnd--
			put(documentEnd, theme.Render(layout.Clean(status), ink, modalBackground, false))
		} else {
			put(row, theme.Render(layout.Clean(status), ink, modalBackground, false))
			row++
		}
	}
	var hits []layout.Region
	if showRail {
		railTop := 3
		if !wide {
			railTop = row
		}
		hits = append(hits, surface.PutBlock(widget.DialogPadding, railTop, m.overrideView().Rail(railWidth, footerRow-railTop))...)
		if wide {
			for y := railTop; y < footerRow; y++ {
				surface.Put(x-2, y, theme.Render("│", theme.Divider, modalBackground, false))
			}
		}
	}
	switch {
	case c.WorkspacePage() || c.Scope():
		hits = append(hits, m.overrideView().PaintPreview(surface, x, row, paneWidth, documentEnd-row)...)
	case c.Page.Name == "confirm":
		message := "customization.confirm." + c.Confirmation
		if c.Confirmation == "delete" {
			message = "customization.confirm.delete_global"
		}
		for _, line := range strings.Split(layout.Wrap(m.tr(message), inner), "\n") {
			if row >= footerRow {
				break
			}
			put(row, line)
			row++
		}
	case c.Page.Name == "input":
		if footerRow-row >= 2 {
			put(row, theme.Render(layout.Crop(m.tr("customization.input."+c.Operation), inner), theme.Muted, modalBackground, false))
			row++
		}
		if footerRow > row {
			edge := widget.InputBorder(c.Page.Focus == customText, m.hover == customText, false)
			block := layout.Block{Lines: widget.ModalTextarea(&c.Text, inner, footerRow-row, edge)}
			if !m.busy {
				block.Targets = []layout.Region{{ID: customText, W: inner, H: len(block.Lines)}}
			}
			hits = append(hits, surface.PutBlock(widget.DialogPadding, row, block)...)
		}
	default:
		available := footerRow - row
		if available > 0 {
			hits = append(hits, m.paintCustomizationRows(surface, x, row, paneWidth, available, rows, put)...)
		}
	}
	hits = append(hits, surface.PutBlock(x, footerRow, footer)...)
	return surface.Render(base), hits
}

func (m *Model) customizationFooter(width, maxRows int) layout.Block {
	if m.busy {
		return layout.Block{}
	}
	actions := m.overrideView().Buttons()
	footer := widget.FooterButtons(width, actions...)
	if m.overrideView().DiffShown() {
		control := m.workspaceDiffScopeControl(false)
		if control.Rows(width) > 1 {
			control = m.workspaceDiffScopeControl(true)
		}
		scoped := segmentedWorkspaceFooter(width, control, actions...)
		if len(scoped.Lines) <= maxRows {
			return scoped
		}
	}
	return footer
}

func segmentedWorkspaceFooter(width int, control widget.Segmented, actions ...widget.ButtonSpec) layout.Block {
	if len(actions) > 0 {
		control.Reserve = 1 // Gap between the segments and the trailing actions.
		for _, action := range actions {
			control.Reserve += action.Width()
		}
	}
	return splitWorkspaceFooter(width, control.Layout(width), actions...)
}

// splitWorkspaceFooter lets editor tools use the left edge without moving
// the normal actions on the right; stack the groups when they do not fit.
func splitWorkspaceFooter(width int, left layout.Block, actions ...widget.ButtonSpec) layout.Block {
	if len(left.Lines) == 1 && len(actions) > 0 {
		// Reserve the tools before allocating optional padding on the right.
		room := width - ansi.StringWidth(left.Lines[0]) - 1
		if room >= actions[0].Width() {
			if right := widget.FooterButtons(room, actions...); len(right.Lines) == 1 {
				return widget.Join(1, left, right)
			}
		}
	}
	left.Append(widget.FooterButtons(width, actions...))
	return left
}

func (m *Model) paintCustomizationRows(surface widget.Surface, x, row, inner, available int, items []string, put func(int, string)) []layout.Region {
	c := &m.profileDialogs.customization
	if len(items) == 0 {
		if c.Page.Name != "hub" || c.Draft.Token != "" {
			put(row, theme.Render(m.tr("customization.empty"), theme.Muted, modalBackground, false))
		}
		return nil
	}
	c.Page.Selected = min(c.Page.Selected, len(items)-1)
	c.Page.Top = min(max(c.Page.Top, c.Page.Selected-available+1), c.Page.Selected)
	c.Page.Top = min(c.Page.Top, max(len(items)-available, 0))
	var hits []layout.Region
	for index := c.Page.Top; index < min(len(items), c.Page.Top+available); index++ {
		item := items[index]
		id := overrides.RowID(index)
		marker, bg := "  ", modalBackground
		if index == c.Page.Selected && m.dialogPointer.Keyboard(c.Page.Focus) == overrides.ListID {
			marker, bg = widget.IconFocus+" ", theme.SelectionBackground
		} else if m.hover == id {
			bg = theme.SelectionBackground
		}
		space := inner - 2
		line := theme.Render(marker+layout.Pad(layout.Crop(m.tr("customization."+item), space), space), theme.Foreground, bg, false)
		put(row, line)
		if !m.busy {
			hits = append(hits, surface.PutBlock(x, row, layout.Block{
				Targets: []layout.Region{{ID: id, W: inner, H: 1}},
			})...)
		}
		row++
	}
	return hits
}

func (m *Model) customizationHelp() string {
	c := &m.profileDialogs.customization
	if m.busy {
		if c.IncrementalPage() && m.job == "profile.customization.save" {
			return ""
		}
		return m.tr("navigation.hints.busy")
	}
	if c.IncrementalPage() {
		if c.Page.Focus == overrides.MemberRowsID {
			return m.incrementalLabel("member_keys")
		}
		if c.Page.Focus == overrides.YAMLTextID {
			return m.incrementalLabel("yaml_keys")
		}
		if c.Page.Focus == overrides.ListID {
			if c.Actions() == overrides.RuleActions {
				return m.incrementalLabel("rule_list_keys")
			}
			if c.Actions() == overrides.OutboundActions {
				return m.incrementalLabel("outbound_list_keys")
			}
		}
		return m.incrementalLabel("keys")
	}
	if c.Page.Focus == overrides.DocumentID {
		if label := m.overrideView().ExpandLabel(); label != "" {
			if c.Scope() {
				return m.tr("customization.workspace.document_keys")
			}
			if m.targetVisible(overrides.OpenDocumentID) {
				return m.tr("customization.workspace.document_action_keys", m.tr("customization."+label))
			}
		}
		return m.tr("customization.workspace.scroll_keys")
	}
	if c.Scope() {
		if c.Page.Name == globalOverridePage && c.Depth() == 0 {
			return m.tr("customization.workspace.global_keys")
		}
		return m.tr("customization.workspace.scope_keys")
	}
	if c.Page.Name == "input" {
		return m.tr("customization.input_keys")
	}

	return m.tr("customization.keys")
}

func (m *Model) customizationWheel(wheel tea.MouseWheelMsg) {
	c := &m.profileDialogs.customization
	if m.busy || m.quitting || c.Page.Name == "input" {
		return
	}
	key, delta := "down", 1
	switch wheel.Button {
	case tea.MouseWheelUp:
		key, delta = "up", -1
	case tea.MouseWheelDown:
	default:
		return
	}
	if c.IncrementalPage() {
		m.hover = ""
		for _, target := range m.targets {
			if !target.Contains(wheel.X, wheel.Y) {
				continue
			}
			if _, row := overrides.RowIndex(target.ID); row || target.ID == overrides.ListID {
				m.focusIncremental(overrides.ListID)
			} else if strings.HasPrefix(target.ID, overrides.MemberPrefix) {
				m.focusIncremental(overrides.MemberRowsID)
			} else {
				continue
			}
			m.moveIncrementalSelection(key, delta)
			return
		}
		c.Editor.ScrollBy(delta * 3)
		return
	}
	for _, target := range m.targets {
		if target.ID == overrides.DocumentID && target.Contains(wheel.X, wheel.Y) {
			c.Inline.Viewport, _ = c.Inline.Viewport.Update(wheel)
			return
		}
	}
	if c.Page.Name == "hub" || m.workspacePreviewInRail() {
		m.hover = ""
		m.customizationHomeDirection(key)
		return
	}
	c.movePlacement(key)
}
