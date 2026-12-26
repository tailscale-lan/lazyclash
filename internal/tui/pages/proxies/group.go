package proxies

import (
	"fmt"
	"image"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/proxyroute"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const maxGroupTypeWidth = len("LoadBalance")

type HeaderColumns struct{ Name, Type, Count, Progress int }

// On wide screens the direct member stays at the same column as the route expands.
func (m *Frame) headerSelection(g controller.Group, width int, hovered bool) string {
	path := proxyroute.Selected(&m.Snapshot, g)
	if path.Issue != "" {
		return m.tr(path.Issue)
	}
	current := layout.Clean(g.Now)
	if len(path.Names) > 1 {
		if m.Narrow() {
			summary := current + " → " + layout.Clean(path.Names[len(path.Names)-1])
			if ansi.StringWidth(summary) <= width {
				return summary
			}
		} else if hovered {
			return layout.Clean(strings.Join(path.Names, " → "))
		}
	}
	return current
}

func proxyFocusMarker(focused bool) string {
	if focused {
		return widget.IconFocus
	}
	return " "
}

func (m *Frame) testProgressLabel(done, total int, canceled bool) string {
	if canceled {
		return m.tr("proxies.test.canceled", done, total)
	}
	return fmt.Sprintf("%s %d/%d", m.tr("proxies.cancel_test"), done, total)
}

func (m *Frame) HeaderColumns() HeaderColumns {
	var cols HeaderColumns
	maxMembers := 0
	for _, g := range m.Snapshot.Groups {
		cols.Name = max(cols.Name, ansi.StringWidth(layout.Clean(g.Name)))
		cols.Type = max(cols.Type, ansi.StringWidth(m.GroupTypeLabel(g.Type)))
		maxMembers = max(maxMembers, len(g.All))
	}
	cols.Type = min(cols.Type, maxGroupTypeWidth)
	cols.Count = len(strconv.Itoa(maxMembers))
	if !m.Narrow() {
		// Reserve the longest possible progress label even while idle. Starting,
		// canceling or completing a test must not move the type column.
		for _, canceled := range []bool{false, true} {
			button := widget.ButtonSpec{
				Label:   m.testProgressLabel(maxMembers, maxMembers, canceled),
				Options: widget.ButtonOptions{Kind: widget.ButtonText},
			}
			cols.Progress = max(cols.Progress, button.Width())
		}
	}
	return cols
}

const narrowHeaderMinWidth = 32

// The keyboard marker and its space precede the back icon and group name.
func (m *Frame) memberHeaderInset() int {
	return 2 + ansi.StringWidth(m.Icons.Prefix(IconBack))
}

// The heading replaces both the page title and the back button only when
// it can identify the group in full, even after the controls scroll away.
func (m *Frame) compactMemberHeader(width int) bool {
	if !m.Narrow() || width < narrowHeaderMinWidth || m.Model.ActiveGroup == "" || m.SearchVisible() || m.MembersNeedRetry() {
		return false
	}
	_, g, ok := m.Group(m.Model.ActiveGroup)
	nameWidth := ansi.StringWidth(layout.Clean(g.Name))
	// Allow for the focus and back markers, the count and the disclosure slot.
	return ok && len(g.All) > 0 && nameWidth > 0 && nameWidth <= width-m.memberHeaderInset()-6-m.HeaderColumns().Count
}

func (m *Frame) GroupHeader(gi, width int, cols HeaderColumns) layout.Block {
	header, _ := m.groupHeader(gi, width, cols)
	return header
}

// Extend only the inline copy. The pinned heading keeps its single-row
// controls, and clipped buttons retain the icon row as their focus anchor.
func appendGroupHeader(b *layout.Block, header layout.Block, width int, surface string, full, extendBelow bool) {
	line := ""
	if full {
		if surface != theme.Background {
			line = theme.Render(strings.Repeat(" ", width), theme.Foreground, surface, false)
		}
		b.Lines = append(b.Lines, line)
	}
	start := len(b.Targets)
	b.Append(header)
	if !full && !extendBelow {
		return
	}
	for i := start; i < start+len(header.Targets); i++ {
		hit := &b.Targets[i]
		if GroupActionPrefix(hit.ID) != "" {
			hit.H, hit.TitleRow = 2, 1
			if full {
				hit.Y--
				hit.H, hit.TitleRow = 3, 2
			}
		} else if full {
			// Copy only the fold targets, leaving disabled action columns inert.
			b.Targets = append(b.Targets,
				layout.Region{ID: hit.ID, X: hit.X, Y: hit.Y - 1, W: hit.W, H: 1},
				layout.Region{ID: hit.ID, X: hit.X, Y: hit.Y + 1, W: hit.W, H: 1})
		}
	}
	if full {
		b.Lines = append(b.Lines, line)
	}
}

func (m *Frame) groupHeader(gi, width int, cols HeaderColumns) (layout.Block, string) {
	g := m.Snapshot.Groups[gi]
	id := fmt.Sprintf("group.%d", gi)
	locateID := fmt.Sprintf("%s%d", LocatePrefix, gi)
	testID, sortID := fmt.Sprintf("proxies.test.%d", gi), fmt.Sprintf("proxies.sort.%d", gi)
	expanded := m.ExpandedGroup(g.Name)
	marker := proxyFocusMarker(m.PointerFocus.Keyboard(m.Focus) == id && m.OpenSelect != id) + " "
	arrow := m.Icons.Slot(GroupArrow(expanded))
	arrowX, arrowWidth := width-2, ansi.StringWidth(arrow)
	back := expanded && m.compactMemberHeader(width)
	if back {
		arrowX = ansi.StringWidth(marker)
		arrowWidth = m.Icons.SlotWidth(IconBack)
		marker += m.Icons.Prefix(IconBack)
		arrow = strings.Repeat(" ", arrowWidth) // Keep the count aligned with the directory.
	}
	color := theme.Foreground
	if expanded {
		color = theme.Accent
	}
	surface := theme.Background
	if m.Hover == id {
		surface = theme.HoverBackground
		if m.Theme == prefs.ThemeDark {
			surface = theme.Raised
		}
	}
	count := fmt.Sprintf("%*d", cols.Count, len(g.All))
	trailing := "  " + count + "  " + arrow + " "
	if width < narrowHeaderMinWidth {
		trailing = " " + count + " " + arrow
		arrowX = width - arrowWidth
	} else if m.Icons == widget.NerdIcons {
		// Leave one space before the trailing chevron without moving its hit area.
		trailing = "   " + count + " " + arrow
	}
	// Keep the name and current selection anchored as the route changes.
	kind := m.GroupTypeLabel(g.Type)
	nameWidth := min(cols.Name, 18)
	nameX := ansi.StringWidth(marker)
	const gap = 2
	minTitle := nameX + nameWidth + gap + 6 + gap + cols.Type + gap
	rightWidth := ansi.StringWidth(trailing)
	actionEnd := width - rightWidth
	wide := !m.Narrow()
	if !wide {
		// The type and selection use the second line. Leave its right edge
		// for the actions even when the title includes a back arrow.
		typeEnd := nameX + min(ansi.StringWidth(kind), maxGroupTypeWidth)
		minTitle = max(typeEnd+1, min(13, width-12))
		if m.Icons == widget.NerdIcons {
			// Even a narrow type label must leave both halves of test and sort clickable.
			minTitle = min(minTitle, max(nameX, width-2*widget.NerdIconSlotWidth))
		}
		actionEnd = width
	}
	actionBudget := max(0, actionEnd-minTitle)
	const iconFaceWidth = 3
	const iconButtonWidth = iconFaceWidth + 2
	if wide {
		// Keep the type aligned even when a row lacks a test or locate button.
		actionBudget = min(actionBudget, max(iconButtonWidth, cols.Progress)+2*iconButtonWidth)
	}
	sortable := m.Sortable(g)
	sortOrder := m.SortOrder(g.Name)
	locateValue := ""
	sortValue := ""
	testValue := ""
	sortBudget := m.Icons.SlotWidth(IconSortDefault)
	// Leave room for both trailing buttons and a complete count before using
	// equal-width faces. The compact layout keeps the text and controls usable.
	countWidth := 2*cols.Count + 1
	equalButtons := (wide || width >= narrowHeaderMinWidth) && actionBudget >= 2*iconButtonWidth+max(iconButtonWidth, countWidth)
	renderIcon := func(label string, options widget.ButtonOptions) string {
		if equalButtons {
			options.Width = iconFaceWidth
			if ansi.StringWidth(label) == 2 {
				// A two-cell label has no exact center in a three-cell face.
				label = " " + label
			}
		}
		return widget.Button(label, options)
	}
	progress := m.Model.Latency.Groups[g.Name]
	testing, showCanceled := progress.Testing, progress.Canceled
	testOptions := m.buttonOptions(testID, surface)
	testOptions.Kind, testOptions.Disabled = widget.ButtonInlineIcon, m.Busy || m.Quitting
	if testing || showCanceled || m.groupHasTestAction(g) {
		testValue = renderIcon(m.Icons.Slot(widget.IconTest), testOptions)
	}

	// Place the controls to the right using the idle test width. During a test,
	// its label can use extra space to their left without displacing them.
	testRoom := actionBudget - sortBudget
	if m.visibleCurrentMember(g) >= 0 {
		o := m.buttonOptions(locateID, surface)
		o.Kind, o.Disabled = widget.ButtonInlineIcon, m.Busy || m.Quitting
		o.Bold = true
		button := renderIcon(m.Icons.Glyph(IconLocate), o)
		minTest := ansi.StringWidth(testValue)
		if m.Icons == widget.NerdIcons {
			minTest = min(minTest, widget.NerdIconSlotWidth)
		}
		if buttonWidth := ansi.StringWidth(button); testRoom >= buttonWidth+minTest {
			locateValue = button
			testRoom -= buttonWidth
		}
	}
	if m.Icons == widget.NerdIcons && testRoom < ansi.StringWidth(testValue) {
		// Drop the button's outer padding before hiding locate. An
		// ellipsis would obscure the right half of the lightning bolt.
		end := 1 + widget.NerdIconSlotWidth
		testValue = ansi.Cut(testValue, end-testRoom, end)
	} else {
		testValue = layout.Crop(testValue, testRoom)
	}
	available := actionBudget - ansi.StringWidth(testValue) - ansi.StringWidth(locateValue)
	if available >= sortBudget {
		o := m.buttonOptions(sortID, surface)
		o.Kind, o.Disabled = widget.ButtonInlineIcon, !sortable || m.Busy || m.Quitting
		o.Width = iconFaceWidth
		icon := m.Icons.Glyph(sortIcon(sortOrder))
		sortValue = renderIcon(icon, o)
		if ansi.StringWidth(sortValue) > available {
			width := min(o.Width, available)
			if width < o.Width {
				icon = ansi.Truncate(icon, 1, "")
			}
			color := theme.Muted
			if o.Disabled {
				color = theme.Disabled
			} else if o.Hovered {
				color = theme.Accent
			}
			sortValue = theme.Render(layout.Pad(icon, width), color, surface, o.Dim)
		}
	}
	// Keep the test icon in its column for groups without a current member.
	locateGap := 0
	if !wide && locateValue == "" && testValue != "" {
		slot := ansi.StringWidth(renderIcon(m.Icons.Glyph(IconLocate), widget.ButtonOptions{Kind: widget.ButtonInlineIcon}))
		if available >= slot+ansi.StringWidth(sortValue) {
			locateGap = slot
		}
	}
	// Keep four cells for the current member before showing a disabled sort icon.
	if !wide && !sortable {
		metaWidth := minTitle + available - locateGap - ansi.StringWidth(sortValue)
		if metaWidth < nameX+ansi.StringWidth(kind)+1+4 {
			sortValue, locateGap = "", 0
		}
	}
	locateWidth, sortWidth := ansi.StringWidth(locateValue), ansi.StringWidth(sortValue)
	if testing || showCanceled {
		testBudget := actionBudget - locateWidth - locateGap - sortWidth
		testOptions.Kind, testOptions.Compact = widget.ButtonText, width < 52
		label := m.testProgressLabel(progress.Completed, progress.Total, showCanceled)
		if showCanceled {
			testOptions.TextColor = theme.Muted
		}
		testValue = widget.Button(label, testOptions)
		if ansi.StringWidth(testValue) > testBudget {
			count := fmt.Sprintf("%d/%d", progress.Completed, progress.Total)
			testValue = widget.Button(count, testOptions)
			if buttonWidth := ansi.StringWidth(testValue); buttonWidth > testBudget {
				// Trim the button padding before clipping any of the progress count.
				end := buttonWidth - 1
				testValue = ansi.Cut(testValue, end-max(testBudget, ansi.StringWidth(count)), end)
			}
		}
		testValue = layout.Crop(testValue, testBudget)
	}
	testWidth := ansi.StringWidth(testValue)
	actionWidth := locateWidth + locateGap + sortWidth + testWidth
	leftWidth := max(0, actionEnd-actionWidth)
	prefix := theme.Render(marker, theme.Focus, surface, false)
	actions := testValue + strings.Repeat(" ", locateGap) + locateValue + sortValue
	countAndArrow := theme.Render(trailing, theme.Muted, surface, false)
	var b layout.Block
	if wide {
		typeColor := theme.Muted
		if g.Type == "Selector" {
			typeColor = theme.Success
		}
		typeX := actionEnd - actionBudget - cols.Type - gap
		name := theme.Render(layout.Clean(g.Name), color, surface, false)
		title := prefix + layout.Pad(name, nameWidth) + strings.Repeat(" ", gap)
		room := max(0, typeX-ansi.StringWidth(title)-gap)
		selection := m.headerSelection(g, room, surface != theme.Background)
		title += theme.Render(layout.Crop(selection, room), theme.Muted, surface, false)
		title = layout.Pad(title, typeX) + theme.Render(layout.Crop(kind, cols.Type), typeColor, surface, false)
		b.Lines = []string{layout.Pad(title, leftWidth) + actions + countAndArrow}
	} else {
		name := theme.Render(lipgloss.NewStyle().Bold(true).Render(layout.Clean(g.Name)), color, surface, false)
		title := prefix + name
		meta := m.narrowGroupMeta(g, kind, surface, nameX, leftWidth)
		b.Lines = []string{layout.Pad(title, width-rightWidth) + countAndArrow, layout.Pad(meta, leftWidth) + actions}
	}
	actionY := len(b.Lines) - 1
	for i, line := range b.Lines {
		b.Lines[i] = theme.Render(layout.Pad(line, width), theme.Foreground, surface, false)
	}

	groupHit := func(x, y, w, h int) layout.Region {
		hit := layout.Region{ID: id, X: x, Y: y, W: w, H: h}
		const arrowY = 0
		if image.Pt(arrowX, arrowY).In(image.Rect(x, y, x+w, y+h)) {
			key := "tooltip.expand"
			if back {
				key = "proxies.back"
			} else if expanded {
				key = "tooltip.collapse"
			}
			hit.Tooltip = layout.Tooltip{
				Owner: id, Text: m.tr(key), KeepKeyHints: true,
				TextAnchor: image.Rect(arrowX-x, arrowY-y, arrowX-x+arrowWidth, arrowY-y+1),
			}
		}
		return hit
	}
	if actionWidth == 0 {
		b.Targets = []layout.Region{groupHit(0, 0, width, len(b.Lines))}
		return b, surface
	}
	if !m.Busy && !m.Quitting {
		if testWidth > 0 {
			hit := layout.Region{ID: testID, X: leftWidth, Y: actionY, W: testWidth, H: 1}
			if !testing && !showCanceled {
				hit.Tooltip = layout.Tooltip{Owner: testID, Text: m.tr("proxies.test_group"), OnFocus: true}
			}
			b.Targets = append(b.Targets, hit)
		}
		if locateWidth > 0 {
			hit := layout.Region{ID: locateID, X: leftWidth + testWidth, Y: actionY, W: locateWidth, H: 1}
			hit.Tooltip = layout.Tooltip{Owner: locateID, Text: m.tr("proxies.locate.tooltip"), OnFocus: true}
			b.Targets = append(b.Targets, hit)
		}
		if sortWidth > 0 && sortable {
			hit := layout.Region{ID: sortID, X: leftWidth + locateWidth + locateGap + testWidth, Y: actionY, W: sortWidth, H: 1}
			hit.Tooltip = layout.Tooltip{Owner: sortID, Text: m.tr("proxies.sort.tooltip", m.tr("proxies.sort."+sortOrder)), OnFocus: true}
			b.Targets = append(b.Targets, hit)
		}
	}
	// Keep the primary group target full-height for keyboard navigation.
	// Disabled actions reserve their cells so a click there cannot fold the group.
	b.Targets = append(b.Targets, groupHit(0, 0, leftWidth, len(b.Lines)))
	for y := range b.Lines {
		x := leftWidth
		if y == actionY {
			x += actionWidth
		}
		if x < width {
			b.Targets = append(b.Targets, groupHit(x, y, width-x, 1))
		}
	}
	return b, surface
}

func (m *Frame) narrowGroupMeta(g controller.Group, kind, surface string, indent, width int) string {
	// Align the current member after the widest standard type, allowing
	// for the return arrow. Prioritize the direct choice on small screens.
	inset := m.memberHeaderInset()
	selectionColumn := inset + maxGroupTypeWidth + 2
	room := max(0, width-indent)
	gap := 2
	if room < 18 {
		gap = 1
	}
	selectionX := min(selectionColumn, width-5)
	if m.BodyWidth >= narrowHeaderMinWidth {
		// Keep room for the back arrow even while the group is folded.
		selectionX = min(width-4, max(selectionX, inset+len("Selector")+gap))
	}
	typeWidth := max(selectionX-indent-gap, min(ansi.StringWidth(kind), maxGroupTypeWidth))
	selectionWidth := max(0, room-typeWidth-gap)
	selection := m.headerSelection(g, selectionWidth, false)
	return strings.Repeat(" ", indent) + theme.Render(layout.Pad(kind, typeWidth), theme.Muted, surface, false) +
		strings.Repeat(" ", gap) + theme.Render(layout.Crop(selection, selectionWidth), theme.ProxyCurrentMember, surface, false)
}

func (m *Frame) halfRowHeaders() bool {
	return !m.Plain && !m.Monochrome && !m.Dim
}

// Mihomo's control API and YAML configuration use different names for these types.
func ConfigType(apiType string) string {
	switch apiType {
	case "Selector":
		return "select"
	case "URLTest":
		return "url-test"
	case "Fallback":
		return "fallback"
	case "LoadBalance":
		return "load-balance"
	case "Relay":
		return "relay"
	}
	return ""
}

func (m *Frame) GroupTypeLabel(apiType string) string {
	if name := layout.Clean(apiType); name != "" {
		return name
	}
	return m.tr("proxies.unknown_type")
}
