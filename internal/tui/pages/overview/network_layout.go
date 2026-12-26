package overview

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (r networkRow) labelWidth() int {
	return ansi.StringWidth(r.name)
}

func (r networkRow) actionWidth() int {
	return ansi.StringWidth(r.slider)
}

func (r networkRow) fits(width int) bool {
	// The switch includes its own focus gutter.
	stateWidth := ansi.StringWidth(r.state)
	if r.hideState {
		stateWidth = 0
	}
	leading := r.labelWidth() + 1
	if r.detailWidth > 0 {
		leading += r.detailWidth + 1
	}
	return leading+stateWidth+r.actionWidth() <= width
}

func overviewNetworkBody(o View, rows []networkRow, width, pairedHeight int) (layout.Block, []widget.RowArea) {
	// Reserve space for a normal slider and a pending status to keep the
	// middle column stable when a switch is activated.
	nameWidth, stateWidth, actionWidth, detailWidth := 0, 12, 0, 0
	for _, r := range rows {
		nameWidth = max(nameWidth, r.labelWidth())
		stateWidth = max(stateWidth, ansi.StringWidth(r.state))
		actionWidth = max(actionWidth, r.actionWidth())
		detailWidth = max(detailWidth, r.detailWidth)
	}
	leadingWidth := nameWidth + 1
	if detailWidth > 0 {
		leadingWidth += detailWidth + 1
	}
	// Use the same one-cell minimum gap as fits and render. A second
	// mandatory space would displace the column during a narrow write.
	stateX := max(leadingWidth, (width+leadingWidth-stateWidth-actionWidth)/2)
	for _, r := range rows {
		if r.fits(width) {
			stateX = min(stateX, width-r.actionWidth()-ansi.StringWidth(r.state))
		}
	}
	var lines []layout.Block
	height := 0
	for _, r := range rows {
		b := r.render(o, width, max(stateX, leadingWidth), nameWidth, detailWidth)
		lines = append(lines, b)
		height += len(b.Lines)
	}
	gaps := len(rows) - 1
	if o.compactSummary {
		gaps = 0
	} else if pairedHeight > 0 {
		gaps = min(gaps, pairedHeight-height)
	}
	var body layout.Block
	var areas []widget.RowArea
	top := max(0, (pairedHeight-height-gaps)/2)
	for i, b := range lines {
		if i > 0 && i <= gaps {
			body.Blank()
		}
		if r := rows[i]; r.surface != theme.Panel {
			areas = append(areas, widget.RowArea{
				Region:  layout.Region{Y: top + len(body.Lines), H: len(b.Lines)},
				Surface: r.surface,
			})
		}
		body.Append(b)
	}
	for i, line := range body.Lines {
		body.Lines[i] = layout.Pad(line, width)
	}
	return layout.Center(body, width, max(pairedHeight, len(body.Lines))), areas
}

func (r networkRow) detailFace(o View) string {
	if r.detailWidth == 0 {
		return ""
	}
	color := theme.Muted
	switch {
	case o.PointerFocus.Keyboard(o.Focus) == r.detail:
		color = theme.Focus
	case o.Hover == r.detail:
		color = theme.Accent
	}
	return theme.Render(o.Icons.Slot(widget.IconAdjust), color, r.surface, o.Dim)
}

func (r networkRow) render(o View, width, stateX, nameWidth, detailWidth int) layout.Block {
	label := theme.Render(layout.Crop(r.name, nameWidth), theme.Foreground, r.surface, o.Dim)
	b := overviewTextBlock([]string{label}, width)
	detail := r.detailFace(o)
	detailColumn := 0
	leadingEnd := nameWidth + 1
	if detailWidth > 0 {
		detailColumn = nameWidth + 1
		leadingEnd = detailColumn + detailWidth + 1
		b.Lines[0] = layout.Pad(b.Lines[0], detailColumn)
		if detail != "" {
			b.Lines[0] += detail
			if o.networkDetailAvailable(r.detail) {
				b.Targets = append(b.Targets, layout.Region{ID: r.detail, X: detailColumn, Y: 0, W: r.detailWidth, H: 1})
			}
		} else {
			b.Lines[0] += layout.Pad("", detailWidth)
		}
		b.Lines[0] = layout.Pad(b.Lines[0], leadingEnd)
	}
	// Preserve long translations by moving the switch to the next line.
	n := ansi.StringWidth(r.state)
	if r.hideState {
		// Basic icon mode keeps the row to its label, settings icon and switch.
	} else if n+ansi.StringWidth(r.name)+1 <= width {
		x := max(leadingEnd, min(stateX, width-n))
		b.Lines[0] = layout.Pad(b.Lines[0], x) + r.state
	} else {
		b.Append(overviewTextBlock([]string{r.state}, width))
	}
	face := layout.Crop(r.slider, width)
	w, gutter := ansi.StringWidth(face), 2
	x := width - w
	if x < ansi.StringWidth(b.Lines[len(b.Lines)-1]) {
		b.Blank()
	}
	y := len(b.Lines) - 1
	b.Lines[y] = layout.Pad(b.Lines[y], x) + face
	if w > 0 && (r.id != "" || o.collectDisabledSwitches) {
		// The two cells before the track are reserved for the keyboard focus marker.
		hit := layout.Region{ID: r.id, X: x, Y: y, W: w, H: 1, Switch: true, HoverInset: uint8(gutter)}
		if o.Tooltips && r.hint != "" {
			hit.Tooltip = layout.Tooltip{Owner: r.id, MessageKey: r.hint, KeepKeyHints: true}
		}
		b.Targets = append(b.Targets, hit)
	}
	return b
}
