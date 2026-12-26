package overview

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type trafficField struct {
	label, value string
	reserve      int
}

// Choose columns using the widest formatted unit so new samples do not reflow.
func (f trafficField) width() int {
	return ansi.StringWidth(f.label) + 2 + f.reserve
}

// The space left below the first six cards controls the plot and spacers.
// The readings can scroll into view with the rest of the overview.
func trafficCardSize(o View, width int) (budget, plotHeight int) {
	budget = o.ViewportHeight
	plotHeight = 6
	if overviewInnerWidth(width) < 72 || o.Height < 24 {
		plotHeight = 4
	} else if width >= overviewPairedWidth {
		remaining := budget - overviewSummaryRows - 1
		if remaining >= 11 {
			budget = remaining
			plotHeight = min(7, max(5, budget-8))
		}
	}
	return budget, plotHeight
}

type trafficFields struct {
	up, down, totalUp, totalDown, connections, memory trafficField
}

func (r trafficReadings) fields(o View) trafficFields {
	tr := o.Locale.T
	rate := func(label, color, value string) trafficField {
		return trafficField{theme.Render(label, color, theme.Panel, o.Dim), overviewHeading(o, value), len("1024.0 KiB/s")}
	}
	detail := func(label, value string, reserve int) trafficField {
		return trafficField{theme.Render(label, theme.Muted, theme.Panel, o.Dim), value, reserve}
	}
	return trafficFields{
		up:          rate(tr("dashboard.overview.upload"), theme.TrafficUploadColor, r.up),
		down:        rate(tr("dashboard.overview.download"), theme.TrafficDownloadColor, r.down),
		totalUp:     detail(tr("dashboard.overview.totalUpload"), r.totalUp, len("1024.0 KiB")),
		totalDown:   detail(tr("dashboard.overview.totalDownload"), r.totalDown, len("1024.0 KiB")),
		connections: detail(tr("dashboard.field.connections"), r.connections, 6),
		memory:      detail(tr("dashboard.field.coreMemory"), r.memory, len("1024.0 KiB")),
	}
}

func (f trafficFields) lines(o View, width, fixedRows int) []string {
	inner := overviewInnerWidth(width)
	fields := [...]trafficField{f.up, f.down, f.connections, f.totalUp, f.totalDown, f.memory}
	minColumn := 0
	for _, field := range fields {
		minColumn = max(minColumn, ansi.StringWidth(field.label), field.reserve)
	}
	// Leave a cell on either side. Only compact when the card itself won't
	// fit the viewport, regardless of the scroll offset or preceding cards.
	cols := min(3, inner/(minColumn+2))
	if cols < 2 || o.ViewportHeight > 0 && fixedRows+2*len(fields)/cols > o.ViewportHeight {
		return f.inline(o, width)
	}
	if cols == 2 {
		fields = [...]trafficField{f.up, f.down, f.totalUp, f.totalDown, f.connections, f.memory}
	}
	var body layout.Block
	for i := 0; i < len(fields); i += cols {
		var row [3]layout.Block
		for col := range cols {
			field := fields[i+col]
			w := (col+1)*inner/cols - col*inner/cols
			row[col] = layout.Center(layout.Block{Lines: []string{field.label, field.value}}, w, 2)
		}
		body.Append(widget.Join(0, row[:cols]...))
	}
	return body.Lines
}

func (f trafficFields) inline(o View, width int) []string {
	inner := overviewInnerWidth(width)
	up, down := f.up, f.down
	totalUp, totalDown, connections, memory := f.totalUp, f.totalDown, f.connections, f.memory
	detailWidth := max(totalUp.width(), totalDown.width(), connections.width(), memory.width())
	rateWidth := max(up.width(), down.width())

	if width >= overviewPairedWidth {
		// Keep each direction above its own session total. Extra width goes
		// between groups, not between a label and its reading.
		col := min(max(24, rateWidth, detailWidth), (inner-6)/3)
		middle := max(col, down.width(), totalDown.width())
		space := inner - 2*col - middle
		row := func(a, b, c trafficField) string {
			return layout.Pair(a.label, a.value, col) + strings.Repeat(" ", space/2) +
				layout.Pair(b.label, b.value, middle) + strings.Repeat(" ", space-space/2) +
				layout.Pair(c.label, c.value, col)
		}
		return []string{row(up, down, connections), row(totalUp, totalDown, memory)}
	}

	// Fit the direction arrows and both rates even at 40×16, where repeating
	// the direction names costs a row.
	const gap = 4
	col := (inner - gap) / 2
	if col < rateWidth && col >= 1+1+up.reserve {
		up.label = theme.Render("↑", theme.TrafficUploadColor, theme.Panel, o.Dim)
		down.label = theme.Render("↓", theme.TrafficDownloadColor, theme.Panel, o.Dim)
		rateWidth = col
	}
	pair := func(a, b trafficField, minWidth int) []string {
		if col >= minWidth {
			return []string{layout.Pair(a.label, a.value, col) + strings.Repeat(" ", gap) + layout.Pair(b.label, b.value, inner-col-gap)}
		}
		return append(overviewLabelSlot(o, inner, a.label, a.value, "").Lines,
			overviewLabelSlot(o, inner, b.label, b.value, "").Lines...)
	}
	lines := pair(up, down, rateWidth)
	lines = append(lines, pair(totalUp, totalDown, detailWidth)...)
	return append(lines, pair(connections, memory, detailWidth)...)
}
