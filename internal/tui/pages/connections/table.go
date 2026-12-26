package connections

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/table"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const TableMinWidth = 85

type ListView struct {
	Source
	Locale i18n.Localizer
	widget.ControlState
	Selected                 string
	Detail                   *controller.Connection
	DetailCurrent            bool
	Order                    Sort
	Reversed, CanSort, Light bool
}

func (v ListView) RowSelected(c controller.Connection) bool {
	if d := v.Detail; d != nil {
		return v.DetailCurrent && d.ID == c.ID && d.Start.Equal(c.Start)
	}
	return RowKey(c, v.Closed) == v.Selected
}

func connectionNumberCell(value string, width int) string {
	value = layout.Crop(value, width)
	return strings.Repeat(" ", max(0, width-ansi.StringWidth(value))) + value
}

// Bubbles table handles cell sizing, ANSI-aware truncation and selection. The
// dashboard retains the only scrolling viewport and maps rows to opaque IDs.
func (v ListView) Table(list []controller.Connection, width int) layout.Block {
	cols, chainColumn, numericColumn := columns(width, v.Locale)
	var rows []table.Row
	for _, c := range list {
		marker := " "
		if v.RowSelected(c) {
			marker = "▌"
		}
		if v.KeyboardFocus() == "connection."+RowKey(c, v.Closed) {
			marker = widget.IconFocus
		}
		row := table.Row{marker, Destination(c), strings.ToUpper(layout.Clean(c.Metadata.Network))}
		if width >= 125 {
			row = append(row, Text(c.Metadata.Process))
		}
		row = append(row, chainCell(c, cols[chainColumn].Width))
		if width >= 125 {
			row = append(row, Rule(c))
		}
		rate := v.Source.Rate(c)
		row = append(row, termtext.Rate(rate.Download), termtext.Rate(rate.Upload))
		if width >= 155 {
			row = append(row, termtext.Bytes(c.Download), termtext.Bytes(c.Upload))
		}
		row = append(row, Duration(c, v.Source.Time(c)))
		for index := numericColumn; index < len(row); index++ {
			row[index] = connectionNumberCell(row[index], cols[index].Width)
		}
		rows = append(rows, row)
	}
	headers, hits := v.headers(cols, numericColumn)
	t := table.New(table.WithColumns(headers), table.WithRows(rows), table.WithWidth(width), table.WithHeight(max(2, len(rows)+1)), table.WithStyles(table.Styles{
		Header: lipgloss.NewStyle().PaddingRight(1), Cell: lipgloss.NewStyle().PaddingRight(1), Selected: lipgloss.NewStyle(),
	}))
	lines := strings.Split(t.View(), "\n")[:len(rows)+1]
	lines[0] = theme.Render(lines[0], theme.Muted, theme.Panel, false)
	for i, c := range list {
		surface := theme.Background
		if v.RowSelected(c) {
			surface = theme.SelectionBackground
		}
		if v.Hover == "connection."+RowKey(c, v.Closed) {
			surface = theme.HoverBackground
		}
		lines[i+1] = v.rowLine(lines[i+1], surface, width, v.KeyboardFocus() == "connection."+RowKey(c, v.Closed))
	}
	return layout.Block{Lines: lines, Targets: hits}
}

func (v ListView) compactRow(c controller.Connection, width int) []string {
	id, surface, marker := "connection."+RowKey(c, v.Closed), theme.Background, "  "
	if v.RowSelected(c) {
		surface, marker = theme.Panel, "▌ "
	}
	if v.Hover == id {
		surface = theme.HoverBackground
	}
	if v.KeyboardFocus() == id {
		marker = widget.IconFocus + " "
	}
	rate := v.Source.Rate(c)
	protocol := strings.ToUpper(layout.Clean(c.Metadata.Network))
	room := max(1, width-2)
	target := Destination(c)
	first := marker + target
	if size := room - ansi.StringWidth(protocol) - 1; protocol != "" && size >= 12 {
		first = marker + layout.Pad(layout.Crop(target, size), size) + " " + protocol
	}
	fields := []string{chainCell(c, max(1, room/2))}
	if rate.Valid {
		fields = append(fields, "↓"+termtext.Rate(rate.Download))
		if width >= 56 {
			fields = append(fields, "↑"+termtext.Rate(rate.Upload))
		}
	}
	if c.Metadata.Process != "" {
		fields = append(fields, Text(c.Metadata.Process))
	}
	if width >= 56 {
		fields = append(fields, Rule(c), Duration(c, v.Source.Time(c)))
	}
	second := "  " + strings.Join(fields, "  ")
	return []string{v.rowLine(first, surface, width, v.KeyboardFocus() == id), theme.Render(layout.Pad(second, width), theme.Muted, surface, false)}
}

func (v ListView) rowLine(line, surface string, width int, focused bool) string {
	line = layout.Pad(line, width)
	if !focused {
		return theme.Render(line, theme.Foreground, surface, false)
	}
	if !v.Light {
		return theme.Render(line, theme.Focus, surface, false)
	}
	// Both layouts reserve the first cell for the focus marker.
	return theme.Render(ansi.Cut(line, 0, 1), theme.Focus, surface, false) + theme.Render(ansi.Cut(line, 1, width), theme.Foreground, surface, false)
}

func RowHeight(width int) int {
	if width < TableMinWidth {
		return 2
	}
	return 1
}

func (v ListView) rowTarget(list Matches, i, width, prefix int) layout.Region {
	height := RowHeight(width)
	return layout.Region{ID: "connection." + RowKey(list.At(i), v.Closed), Y: prefix + i*height, W: width, H: height}
}

// Target resolves one keyboard focus without constructing all row IDs.
func (v ListView) Target(leading layout.Block, list Matches, width int, id string, hint int) (layout.Region, bool) {
	if key, ok := strings.CutPrefix(id, "connection."); ok {
		if i := list.Index(key, hint, v.Closed); i >= 0 {
			return v.rowTarget(list, i, width, len(leading.Lines)), true
		}
	} else {
		for _, target := range leading.Targets {
			if target.ID == id {
				return target, true
			}
		}
	}
	return layout.Region{}, false
}

// Keyboard traversal needs every logical row, including those off screen.
func (v ListView) AppendTargets(block *layout.Block, list Matches, width int) {
	block.Targets = slices.Grow(block.Targets, len(list))
	for i := range list {
		block.Targets = append(block.Targets, v.rowTarget(list, i, width, len(block.Lines)))
	}
}

// Window paints only the visible lines. Hit regions use document coordinates
// so the dashboard can clip the first and last half-visible compact rows.
// A negative height requests the full document.
func (v ListView) Window(leading layout.Block, list Matches, width, height, scroll int) frame.Body {
	prefix, rowHeight := len(leading.Lines), RowHeight(width)
	total := prefix + len(list)*rowHeight
	if height < 0 {
		height, scroll = total, 0
	}
	start := max(0, min(scroll, total-height))
	end := min(total, start+height)
	out := frame.Body{Block: leading, Start: start, Total: total}
	lo, hi := min(prefix, start), min(prefix, end)
	out.Lines = leading.Lines[lo:hi:hi]
	if end <= prefix || start == end {
		return out
	}
	first := max(0, start-prefix) / rowHeight
	last := (end - prefix + rowHeight - 1) / rowHeight
	out.Targets = slices.Grow(out.Targets, last-first)
	for i := first; i < last; i++ {
		out.Targets = append(out.Targets, v.rowTarget(list, i, width, prefix))
	}
	if width >= TableMinWidth {
		rows := make([]controller.Connection, last-first)
		for i := range rows {
			rows[i] = list.At(first + i)
		}
		out.Lines = append(out.Lines, v.Table(rows, width).Lines[1:]...)
		return out
	}
	for i := first; i < last; i++ {
		y := prefix + i*rowHeight
		lines := v.compactRow(list.At(i), width)
		out.Lines = append(out.Lines, lines[max(0, start-y):min(rowHeight, end-y)]...)
	}
	return out
}
