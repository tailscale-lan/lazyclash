package widget

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// HalfRow paints two surfaces in one terminal row. Use the surrounding
// surface as the background when only one half is highlighted.
func HalfRow(width int, upper, lower, base string) string {
	glyph, fg, bg := "▄", lower, upper
	if lower == base {
		glyph, fg, bg = "▀", upper, lower
	}
	// A block may occupy two cells in East Asian width mode. Leave any
	// unpaired cell in the background instead of painting into the next row.
	cells := ansi.StringWidth(glyph)
	return theme.Render(strings.Repeat(glyph, width/cells)+strings.Repeat(" ", width%cells), fg, bg, false)
}

type RowArea struct {
	layout.Region
	Surface string
}

// ExtendHighlights shares existing blank lines between adjacent rows in
// reading order. It never adds a line or changes the pointer targets.
func ExtendHighlights(lines []string, rows []RowArea, base string) {
	blank := func(y int) bool {
		return y >= 0 && y < len(lines) && strings.Trim(ansi.Strip(lines[y]), " ") == ""
	}
	previousEnd, previousColor := -1, base
	for _, row := range rows {
		if row.Surface == base {
			continue
		}
		if y := row.Y - 1; y >= 0 && (y == previousEnd || blank(y)) {
			upper := base
			if y == previousEnd {
				upper = previousColor
			}
			lines[y] = HalfRow(row.W, upper, row.Surface, base)
		}
		if y := row.Y + row.H; blank(y) {
			lines[y] = HalfRow(row.W, row.Surface, base, base)
			previousEnd, previousColor = y, row.Surface
		}
	}
}
