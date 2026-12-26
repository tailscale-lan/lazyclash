package overview

import (
	"context"
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	WebsiteDragPrefix  = "website.drag."
	websiteDropPrefix  = "website.drop."
	websiteColumnGap   = 2
	websiteInlineWidth = 20
	WebsiteRowStep     = 2 // One site line and one gap for drag feedback.
)

func WebsiteCapacity(inner int, icons widget.Icons) int {
	// Keep all four default sites reachable on very small screens.
	return max(4, 2*WebsitePreviewColumns(inner, 6, icons))
}

// The scrollable list keeps the name and its reading on one line.
func WebsiteListColumns(inner, count int, icons widget.Icons) int {
	// Reserve the drop arrow and focus marker between the name and its reading.
	columnWidth := icons.DragGripWidth() + len("Cloudflare") + 2 + 1 + len("Timed out")
	if count > 3 && inner >= 2*columnWidth+websiteColumnGap {
		return 2
	}
	return 1
}

// The overview puts readings below the site names. Four sites use
// the same two-by-two grid as the exit IP card.
func WebsitePreviewColumns(inner, count int, icons widget.Icons) int {
	columnWidth := icons.DragGripWidth() + len("Cloudflare")
	columns := min(3, count, (inner+websiteColumnGap)/(columnWidth+websiteColumnGap))
	if count == 4 {
		columns = min(columns, 2)
	}
	return max(1, columns)
}

func WebsiteDragID(site prefs.Website) string {
	return WebsiteDragPrefix + site.URL
}

func overviewWebsiteCard(o View, width int) cardBlock {
	inner := overviewInnerWidth(width)
	visible := o.websites[:min(len(o.websites), WebsiteCapacity(inner, o.Icons))]
	heading := overviewWebsiteHeading(o, inner)
	grid := o.websiteGrid(visible, inner, theme.Panel, true)
	bodyHeight := max(len(grid.Lines), o.overviewPairedBodyHeight(heading))
	if len(visible) == 0 {
		return overviewEmptyPanel(o, width, heading, grid, bodyHeight)
	}
	content := layout.Center(grid, inner, bodyHeight)
	// An offline notice uses the line between the heading and the sites,
	// keeping both the names and the neighboring IP card in place.
	if !o.WebsiteProxyAvailable() {
		o.compactSummary = true
		notice := o.websiteNotice(inner, theme.Panel)
		notice.Append(content)
		content = notice
	}
	card := overviewPanel(o, width, heading, content, nil)
	o.paintWebsiteDropArrow(&card.Block, width, theme.Panel)
	return card
}

func (o View) websiteNotice(width int, surface string) layout.Block {
	message := o.Locale.T("dashboard.ip.unavailable")
	if _, state := o.coreStatus(); state == "OFF" {
		message = o.Locale.T("dashboard.website.afterStart")
	}
	notice := overviewTextBlock([]string{theme.Render(message, theme.Muted, surface, o.Dim)}, width)
	return layout.Center(notice, width, len(notice.Lines))
}

func (o View) websiteGrid(sites []prefs.Website, inner int, surface string, preview bool) layout.Block {
	if len(sites) == 0 {
		return overviewTextBlock([]string{theme.Render(o.Locale.T("dashboard.website.empty"), theme.Muted, surface, o.Dim)}, inner)
	}
	var content layout.Block
	if !preview && !o.WebsiteProxyAvailable() {
		content = o.websiteNotice(inner, surface)
	}
	cols := WebsiteListColumns(inner, len(sites), o.Icons)
	valueRow := 0
	if preview {
		cols = WebsitePreviewColumns(inner, len(sites), o.Icons)
		valueRow = 1
		if len(sites) <= cols {
			valueRow = 2
		}
	}
	space := inner - websiteColumnGap*(cols-1)
	highlight := !preview && !o.PlainButtons && !o.Monochrome && !o.Busy && !o.websiteDrag.active()
	previous := make([]string, cols)
	for i := 0; i < len(sites); i += cols {
		if i > 0 {
			content.Blank()
		}
		cells := make([]layout.Block, cols)
		for col := range cols {
			width := (col+1)*space/cols - col*space/cols
			x := col*space/cols + col*websiteColumnGap
			background := surface
			if i+col < len(sites) {
				site := sites[i+col]
				if highlight && o.PointerFocus.Keyboard(o.Focus) == WebsiteActionID(site) {
					background = theme.SelectionBackground
				}
				cell := o.websiteCell(site, width, background, valueRow)
				if background != surface {
					for y, line := range cell.Lines {
						cell.Lines[y] = theme.Render(layout.Pad(line, width), theme.Foreground, background, false)
					}
				}
				cells[col] = cell
			} else {
				// Keep an incomplete final row aligned with its columns.
				cells[col].Lines = []string{strings.Repeat(" ", width)}
			}
			// Share the gap vertically within this column, never across the gutter.
			if highlight && i > 0 && (previous[col] != surface || background != surface) {
				edge := widget.HalfRow(width, previous[col], background, surface)
				layout.PutRows(content.Lines, x, len(content.Lines)-1, edge, inner)
			}
			previous[col] = background
		}
		content.Append(widget.Join(websiteColumnGap, cells...))
	}
	return content
}

func (o View) paintWebsiteDropArrow(card *layout.Block, width int, surface string) {
	drag := o.websiteDrag
	if drag.direction == "" {
		return
	}
	for _, name := range card.Targets {
		if name.ID == WebsiteDragID(drag.neighbor) {
			for _, hit := range card.Targets {
				if hit.ID == WebsiteActionID(drag.neighbor) {
					name.H = hit.Y - name.Y + 1
					break
				}
			}
			widget.PaintGridDropArrow(card, width, name, websiteDropPrefix+drag.neighbor.URL, drag.direction, surface, o.Dim)
			return
		}
	}
}

func overviewWebsiteHeading(o View, width int) layout.Block {
	title := o.Locale.T("dashboard.website.title")
	add := overviewControlButton{id: "website.add", label: o.Icons.Slot(widget.IconAdd), enabled: !o.Busy}
	all := overviewControlButton{id: "website.all", label: o.Icons.Slot(widget.IconTest)}
	batchPending := o.WebsiteProxyAvailable() && o.websiteTests.batchPending()
	if batchPending {
		all.label = theme.Render(o.probeFrame(), theme.ProxyNodeEmphasizedBlue, theme.Panel, o.Dim)
	}
	canTestAll := o.websiteTests.canTestAll(o.websites)
	all.enabled = o.WebsiteTestsAvailable() && len(o.websites) > 0 && (canTestAll || o.Focus == all.id)
	overflow := len(o.websites) > WebsiteCapacity(width, o.Icons)
	more := overviewControlButton{id: "website.viewAll", label: o.Locale.T("dashboard.website.viewAll"), enabled: overflow && !o.Busy}
	iconFace := func(button overviewControlButton) string {
		options := o.buttonOptions(button.id, widget.ButtonInlineIcon, theme.Panel)
		options.Width, options.Disabled = 3, !button.enabled
		options.Busy = button.id == all.id && batchPending
		return widget.Button(" "+button.label, options)
	}
	addFace, allFace := iconFace(add), iconFace(all)
	var moreFace, counted string
	if overflow {
		options := o.buttonOptions(more.id, widget.ButtonText, theme.Panel)
		options.Compact, options.Disabled = true, !more.enabled
		moreFace = widget.Button(more.label, options)
		counted = widget.Button(fmt.Sprintf("%s (%d)", more.label, len(o.websites)), options)
	}
	room := width - ansi.StringWidth(title+addFace) - 2
	if overflow && ansi.StringWidth(counted+allFace) <= room {
		moreFace = counted
	}

	// Group actions from the right so Add and Test all stay adjacent when wrapping.
	type slot struct {
		control overviewControlButton
		face    string
	}
	slots := []slot{{add, addFace}, {all, allFace}}
	if overflow {
		slots = slices.Insert(slots, 0, slot{more, moreFace})
	}
	var rows []layout.Block
	for end := len(slots); end > 0; {
		start := end - 1
		face := layout.Crop(slots[start].face, width)
		for start > 0 && ansi.StringWidth(slots[start-1].face+face) <= width {
			start--
			face = slots[start].face + face
		}
		x := width - ansi.StringWidth(face)
		row := layout.Block{Lines: []string{strings.Repeat(" ", x) + face}}
		if start == 0 {
			label := overviewActionTitle(o, width, widget.CardLatency, title, face)
			row = overviewLabelSlot(o, width, label, face, "")
		}
		for _, action := range slots[start:end] {
			w := min(width, ansi.StringWidth(action.face))
			if action.control.enabled {
				hit := layout.Region{ID: action.control.id, X: x, Y: len(row.Lines) - 1, W: w, H: 1}
				if hit.ID == add.id {
					hit = hit.WithTooltip("dashboard.website.add")
				}
				if o.Tooltips && hit.ID == all.id && canTestAll {
					hit = hit.WithTooltip("dashboard.website.all")
				}
				row.Targets = append(row.Targets, hit)
			}
			x += w
		}
		rows = append(rows, row)
		end = start
	}
	var b layout.Block
	for _, row := range slices.Backward(rows) {
		b.Append(row)
	}
	return b
}

func (o View) WebsiteTestsAvailable() bool {
	return !o.Busy && o.WebsiteProxyAvailable()
}

func (o View) WebsiteProxyAvailable() bool {
	return !o.StateUnavailable && ProxyAvailable(o.Snapshot)
}

// valueRow is zero in the full list and one or two in the overview.
func (o View) websiteCell(site prefs.Website, width int, background string, valueRow int) layout.Block {
	dragID, id := WebsiteDragID(site), WebsiteActionID(site)
	showResult := o.WebsiteProxyAvailable()
	centered := valueRow > 0
	if !centered && width < websiteInlineWidth {
		valueRow = 1
	}
	gripWidth := o.Icons.DragGripWidth()
	inset := min(gripWidth, max(0, (width-1)/2))
	nameWidth := width - inset
	resultWidth := max(7, ansi.StringWidth(o.Locale.T("dashboard.website.timeout")), ansi.StringWidth(o.Locale.T("dashboard.status.failed")))
	if showResult && valueRow == 0 {
		nameWidth -= resultWidth + 3 // Drop arrow, space and focus marker.
	}
	source := o.websiteDrag.source == site
	hovered := !o.websiteDrag.active() && !o.Busy && o.Hover == dragID && len(o.websites) > 1
	marker := ""
	if inset == gripWidth {
		marker = o.Icons.DragGrip(source, hovered, background, o.Dim)
	}
	if !showResult && o.PointerFocus.Keyboard(o.Focus) == id && marker == "" && inset > 0 {
		marker = strings.Repeat(" ", max(0, inset-2)) + theme.Render(widget.IconFocus, theme.Focus, background, o.Dim)
	}
	surface, style := background, lipgloss.NewStyle()
	switch {
	case source:
		surface, style = theme.SelectionBackground, style.Bold(true)
	case o.websiteDrag.neighbor == site:
		surface, style = theme.HoverBackground, style.Underline(true)
	}
	fullName := layout.Clean(site.Name)
	name := layout.Crop(fullName, max(1, nameWidth))
	x, nameColor := inset, theme.Foreground
	if centered {
		x = max(inset, (width-ansi.StringWidth(name))/2)
		if showResult && !source && o.websiteDrag.neighbor != site {
			nameColor = theme.Muted
		}
	}
	face := strings.Repeat(" ", x-inset) + layout.Pad(marker, inset) + theme.Render(style.Render(name), nameColor, surface, o.Dim)
	b := layout.Block{Lines: []string{layout.Pad(face, width)}}
	if cells := ansi.StringWidth(name); !o.Busy && cells > 0 {
		hit := layout.Region{ID: dragID, X: x, W: cells, H: 1}
		if marker != "" {
			hit.X, hit.W = x-inset, inset+cells
			if hovered {
				hit = hit.WithTooltip("dashboard.website.dragName")
				hit.Tooltip.TextAnchor = image.Rect(0, 0, ansi.StringWidth(marker), 1)
			}
		}
		if o.Tooltips && name != fullName && !o.websiteDrag.active() {
			hit.Tooltip = layout.Tooltip{Owner: dragID, Text: fullName, TextAnchor: image.Rect(x-hit.X, 0, hit.W, 1)}
		}
		b.Targets = append(b.Targets, hit)
		if !showResult {
			// Keyboard management follows the name. Mouse presses still drag.
			b.Targets = append(b.Targets, layout.Region{ID: id, X: x, W: cells, H: 1})
		}
	}
	// Keep the grid stable while the core stops and starts.
	if centered || showResult {
		for range valueRow {
			b.Blank()
		}
	}
	if !showResult {
		return b
	}

	status, color, testIcon := o.websiteTestStatus(site.URL)
	available := o.WebsiteTestsAvailable()
	pointed := available && o.Hover == id && !o.websiteDrag.active()
	if pointed && testIcon {
		color = theme.Accent
	} else if !available && o.Focus != id && !o.websiteTests.rows[site.URL].pending() {
		color = theme.Disabled
	}
	if valueRow > 0 {
		face = ""
	}
	y := valueRow
	value := layout.Crop(status, max(1, width-1))
	valueWidth := ansi.StringWidth(value)
	start := width - valueWidth
	focusX := max(0, width-max(valueWidth, resultWidth)-1)
	if centered {
		start = min(start, max(1, start/2))
		focusX = max(0, start-1)
	}
	resultHovered := pointed && !o.PlainButtons && !o.Monochrome && !o.Dim
	if (centered || resultHovered) && !testIcon && !o.websiteTests.rows[site.URL].pending() {
		value = lipgloss.NewStyle().Bold(true).Render(value)
	}
	if o.PointerFocus.Keyboard(o.Focus) == id && start > 0 {
		face = layout.Pad(face, focusX) + theme.Render(widget.IconFocus, theme.Focus, background, o.Dim)
	}
	line := layout.Pad(face, start) + theme.Render(value, color, background, o.Dim)
	b.Lines[y] = theme.Render(layout.Pad(line, width), theme.Foreground, background, o.Dim)
	if !o.Busy && valueWidth > 0 {
		hit := layout.Region{ID: id, X: start, Y: y, W: valueWidth, H: 1}
		row := o.websiteTests.rows[site.URL]
		if testIcon && value == status {
			hit = hit.WithTooltip("tooltip.testLatency")
		} else if !testIcon && available && !row.pending() && !o.websiteDrag.active() && row.history.Len() >= 2 {
			tr := o.Locale.T
			hit.Tooltip = layout.Tooltip{Owner: id, AvoidAbove: valueRow, Text: row.history.Tooltip(
				tr("tooltip.latencyHistory"), tr("dashboard.website.timeout"), tr("dashboard.status.failed"), o.Monochrome, websiteDelayColor,
			)}
		}
		b.Targets = append(b.Targets, hit)
	}
	return b
}

func websiteDelayColor(ms int) string {
	switch {
	case ms <= 0:
		return theme.Error
	case ms >= 500:
		return theme.WebsiteSlowLatency
	default:
		return theme.Success
	}
}

func (o View) websiteTestStatus(site string) (label, foreground string, testIcon bool) {
	tr := o.Locale.T
	row := o.websiteTests.rows[site]
	switch {
	case row.queued:
		return o.probeFrame(), theme.Muted, false
	case row.pending():
		return o.probeFrame(), theme.ProxyNodeEmphasizedBlue, false
	case row.result.StatusCode > 0:
		ms := row.millis()
		return fmt.Sprintf("%d ms", ms), websiteDelayColor(ms), false
	case errors.Is(row.err, context.DeadlineExceeded):
		return tr("dashboard.website.timeout"), theme.Error, false
	case row.err != nil:
		return tr("dashboard.status.failed"), theme.Error, false
	default:
		return o.Icons.Slot(widget.IconTest), theme.Muted, true
	}
}

func (o View) WebsiteList(width int, surface string) layout.Block {
	b := o.websiteGrid(o.websites, width, surface, false)
	o.paintWebsiteDropArrow(&b, width, surface)
	return b
}

func (o View) ShowTestAll() bool {
	return o.WebsiteTestsAvailable() && (o.websiteTests.canTestAll(o.websites) || (o.websiteTests.batchPending() && o.Focus == "website.all"))
}
