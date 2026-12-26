package widget

import (
	"cmp"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func GridDragDirection(from, to, columns int) string {
	dx, dy := cmp.Compare(to%columns, from%columns), cmp.Compare(to/columns, from/columns)
	arrows := [3][3]string{
		{"↖", "↑", "↗"},
		{"←", "", "→"},
		{"↙", "↓", "↘"},
	}
	return arrows[dy+1][dx+1]
}

// DragGripWidth is the title inset occupied by the grip and its trailing
// spacer. Keep it at two cells in both icon modes so a title never shifts when
// the icon family changes.
func (icons Icons) DragGripWidth() int {
	return max(2, icons.SlotWidth(IconGrip))
}

func (icons Icons) DragGrip(active, hovered bool, background string, dim bool) string {
	glyph := icons.Slot(IconGrip)
	switch {
	case active:
		return theme.Render(glyph, theme.Accent, background, dim)
	case hovered:
		return theme.Render(glyph, theme.Muted, background, dim)
	default:
		return ""
	}
}

// Paint the arrow in the existing gap on the side the pointer enters from.
// The target starts at its title and extends through the last content row.
func PaintGridDropArrow(block *layout.Block, width int, target layout.Region, dropID, direction, surface string, dim bool) {
	paintGridDropArrow(block, width, target, dropID, direction, surface, dim, BasicIcons)
}

// PaintGridDropArrowIcons is the icon-aware variant used by draggable pages.
// The basic arrows remain the fallback because diagonal arrows have no stable
// one-cell Material Design equivalent in the supported Nerd Font set.
func PaintGridDropArrowIcons(block *layout.Block, width int, target layout.Region, dropID, direction, surface string, dim bool, icons Icons) {
	paintGridDropArrow(block, width, target, dropID, direction, surface, dim, icons)
}

func paintGridDropArrow(block *layout.Block, width int, target layout.Region, dropID, direction, surface string, dim bool, icons Icons) {
	if target.W == 0 {
		return
	}
	mark := direction
	if icons == NerdIcons {
		switch direction {
		case "←":
			mark = icons.Glyph(IconBack)
		case "→":
			mark = icons.Glyph(IconEnter)
		case "↑":
			mark = icons.Glyph(IconScrollUp)
		case "↓":
			mark = icons.Glyph(IconScrollDown)
		}
	}
	drop := layout.Region{ID: dropID, Y: target.Y, W: 1, H: 1}
	diagonal := false
	switch mark {
	case "→", "\U000f19b0":
		drop.X, drop.W, mark = target.X-2, 2, "→ "
		if icons == NerdIcons {
			mark = icons.Glyph(IconEnter) + " "
		}
	case "←", "\U000f004d":
		drop.X, drop.W, mark = target.X+target.W, 2, " ←"
		if icons == NerdIcons {
			mark = " " + icons.Glyph(IconBack)
		}
	case "↓", "\U000f0045":
		drop.X, drop.Y = target.X+(target.W-1)/2, target.Y-1
	case "↑", "\U000f005d":
		drop.X, drop.Y = target.X+(target.W-1)/2, target.Y+target.H
	case "↙", "↘", "↖", "↗":
		diagonal = true
		drop.Y = target.Y - 1
		if mark == "↖" || mark == "↗" {
			drop.Y = target.Y + target.H
		}
		if mark == "↙" || mark == "↖" {
			drop.X = target.X + target.W
		} else {
			drop.X = target.X - 1
		}
	default:
		return
	}
	if drop.X < 0 || drop.X+drop.W > width || drop.Y < 0 || drop.Y >= len(block.Lines) {
		return
	}
	line := layout.Pad(block.Lines[drop.Y], width)
	block.Lines[drop.Y] = ansi.Cut(line, 0, drop.X) + theme.Render(mark, theme.Focus, surface, dim) + ansi.Cut(line, drop.X+drop.W, width)
	if direction == "↑" {
		// Keep the last target row and the arrow reachable.
		drop.Y--
		drop.H++
	}
	if diagonal {
		// A pointer can approach a corner horizontally or vertically first.
		// Keep the two columns straddling the target edge active up to the arrow.
		drop.X = min(drop.X, target.X+target.W-1)
		drop.W = 2
		top := min(target.Y, drop.Y)
		drop.H, drop.Y = max(target.Y, drop.Y)-top+1, top
	}
	block.Targets = append(block.Targets, drop)
}
