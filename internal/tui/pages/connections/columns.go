package connections

import (
	"charm.land/bubbles/v2/table"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type connectionField struct {
	order           Sort
	target, title   string
	width, minWidth int
}

// The column order and widths drive both the Bubbles header and its hit regions.
var connectionFields = [...]connectionField{
	{ByDestination, "conn.sort.destination", "connections.destination", 24, TableMinWidth},
	{ByProtocol, "conn.sort.protocol", "connections.protocol", 6, TableMinWidth},
	{ByProcess, "conn.sort.process", "connections.process", 12, 125},
	{ByChain, "conn.sort.chain", "connections.chain", 15, TableMinWidth},
	{ByRule, "conn.sort.rule", "connections.rule", 16, 125},
	{ByDownloadRate, "conn.sort.download_rate", "connections.download_speed", 11, TableMinWidth},
	{ByUploadRate, "conn.sort.upload_rate", "connections.upload_speed", 11, TableMinWidth},
	{ByDownloadTotal, "conn.sort.download_total", "connections.download_total", 10, 155},
	{ByUploadTotal, "conn.sort.upload_total", "connections.upload_total", 10, 155},
	{ByDuration, "conn.sort.duration", "connections.duration", 10, TableMinWidth},
}

type connectionColumn struct {
	table.Column
	field connectionField
}

func columns(width int, locale i18n.Localizer) (cols []connectionColumn, chainColumn, numericColumn int) {
	// The first cell is reserved for the row selection marker.
	cols = []connectionColumn{{Column: table.Column{Width: 1}}}
	used, ruleColumn := 2, -1
	for _, field := range connectionFields {
		if field.minWidth > width {
			continue
		}
		switch field.order {
		case ByChain:
			chainColumn = len(cols)
		case ByRule:
			ruleColumn = len(cols)
		case ByDownloadRate:
			numericColumn = len(cols)
		}
		cols = append(cols, connectionColumn{table.Column{Title: locale.T(field.title), Width: field.width}, field})
		used += field.width + 1 // Bubbles adds one cell of right padding.
	}
	extra := max(0, width-used)
	destinationExtra := (2*extra + 2) / 3
	cols[1].Width += destinationExtra
	extra -= destinationExtra
	if ruleColumn >= 0 {
		cols[chainColumn].Width += (extra + 1) / 2
		cols[ruleColumn].Width += extra / 2
	} else {
		cols[chainColumn].Width += extra
	}
	return cols, chainColumn, numericColumn
}

func (v ListView) headers(columns []connectionColumn, numericColumn int) ([]table.Column, []layout.Region) {
	headers := make([]table.Column, len(columns))
	var hits []layout.Region
	x := 0
	for i, col := range columns {
		id := col.field.target
		label := col.Title
		enabled := id != "" && !v.Disabled && v.CanSort && col.field.order.Allowed(v.Closed)
		focused := enabled && v.KeyboardFocus() == id
		selected := id != "" && v.CanSort && v.Order == col.field.order
		if enabled {
			hits = append(hits, layout.Region{ID: id, X: x, W: col.Width + 1, H: 1})
		}
		if focused && v.Plain {
			label = widget.IconFocus + label
		}
		if selected {
			if ansi.StringWidth(label)+2 <= col.Width {
				label += " "
			}
			label = layout.Crop(label, col.Width-1) + v.Icons.Glyph(v.Order.Arrow(v.Reversed))
		}
		if focused || enabled && v.Hover == id {
			label = lipgloss.NewStyle().Foreground(lipgloss.Color(theme.Focus)).Underline(true).Render(label)
		} else if selected {
			label = theme.Render(label, theme.Accent, theme.Panel, false)
		}
		if i >= numericColumn {
			label = connectionNumberCell(label, col.Width)
		}
		headers[i] = table.Column{Title: label, Width: col.Width}
		x += col.Width + 1
	}
	return headers, hits
}
