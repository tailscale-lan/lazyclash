package core

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	fileIndent = "  "
	columnGap  = "  "
)

// transferGrid holds the fixed column widths shared by all files in a frame.
type transferGrid struct {
	width                                       int
	nameWidth, stateWidth, sizeWidth, rateWidth int
	narrow, remote                              bool
	etaWidth                                    int
	bar                                         widget.Progress
}

func (v TransferView) grid(width int, rows []TransferRow, remote bool, bar widget.Progress) transferGrid {
	// Size the grid for all phases, including the result. Live values change
	// cell contents, never the track width or the choice of stacked layout.
	g := transferGrid{
		width:     width,
		nameWidth: 12, sizeWidth: len("1023.9 KiB / 1023.9 MiB"), rateWidth: len("1023.9 KiB/s"),
		stateWidth: v.stateWidth(), remote: remote,
	}
	for _, r := range rows {
		g.nameWidth = max(g.nameWidth, ansi.StringWidth(r.Name))
		g.stateWidth = max(g.stateWidth, ansi.StringWidth(r.State))
	}
	contentWidth := width - len(fileIndent)
	barWidth := contentWidth - g.nameWidth - g.stateWidth - g.sizeWidth - 3*len(columnGap)
	if remote {
		barWidth -= len(columnGap) + g.rateWidth
		etaWidth := ansi.StringWidth(v.Locale.T("dashboard.setup.etaMinutes", 999))
		if barWidth-etaWidth-len(columnGap) >= 16 {
			g.etaWidth = etaWidth
			barWidth -= len(columnGap) + etaWidth
		}
	}
	g.narrow = width <= 62 || barWidth < 5
	if g.narrow {
		barWidth = contentWidth
	}
	g.bar = bar
	g.bar.Width = max(1, barWidth)
	return g
}

func (g transferGrid) append(lines []string, r TransferRow) []string {
	put := func(value, color string) {
		lines = append(lines, strings.Split(layout.Wrap(theme.Render(value, color, theme.Panel, false), g.width), "\n")...)
	}
	fileLine := func(value, color string) {
		put(fileIndent+layout.Crop(value, max(1, g.width-len(fileIndent))), color)
	}
	meter := r.Progress(g.bar)
	status := theme.Render(r.State, r.StateColor, theme.Panel, false)
	width := max(1, g.width-len(fileIndent))
	detail := r.Detail
	if g.narrow {
		if g.nameWidth+1+g.stateWidth > width {
			fileLine(r.Name, theme.Foreground)
			fileLine(layout.Pair("", status, width), theme.Foreground)
		} else {
			fileLine(layout.Pair(r.Name, status, width), theme.Foreground)
		}
		fileLine(meter, theme.Muted)
		if g.remote || r.Size != "" {
			fileLine(r.Size, theme.Muted)
		}
		if r.Rate != "" {
			detail = r.Rate
			if r.ETA != "" {
				detail += " · " + r.ETA
			}
		}
	} else {
		line := fileIndent + layout.Pad(r.Name, g.nameWidth) + columnGap + meter + columnGap +
			strings.Repeat(" ", g.stateWidth-ansi.StringWidth(status)) + status
		if r.Rate != "" {
			line += columnGap + theme.Render(layout.Pad(r.Size, g.sizeWidth), theme.Muted, theme.Panel, false) + columnGap
			if r.ETA != "" && ansi.StringWidth(r.ETA) <= g.etaWidth {
				line += theme.Render(layout.Pad(r.Rate, g.rateWidth)+columnGap+r.ETA, theme.Muted, theme.Panel, false)
			} else {
				line += theme.Render(r.Rate, theme.Muted, theme.Panel, false)
				detail = r.ETA
			}
		} else if r.Size != "" {
			line += columnGap + theme.Render(r.Size, theme.Muted, theme.Panel, false)
		}
		put(line, theme.Foreground)
	}
	if detail == "" {
		if g.remote {
			lines = append(lines, "")
		}
		return lines
	}
	if g.narrow {
		fileLine(detail, r.DetailColor)
	} else {
		put(layout.Pair("", detail, g.width), r.DetailColor)
	}
	return lines
}

func (r TransferRow) completedLine(width int) string {
	width -= len(fileIndent)
	status := theme.Render(r.State, r.StateColor, theme.Panel, false)
	if r.Size != "" {
		status = theme.Render(r.Size, theme.Muted, theme.Panel, false) + "  " + status
	}
	return fileIndent + layout.Crop(layout.Pair(r.Name, status, width), width)
}
