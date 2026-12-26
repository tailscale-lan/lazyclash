package widget

import (
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	DialogPadding = 2
	DialogInset   = DialogPadding + 1 // Leave room beside a scrolling document.
)

// Surface paints a dialog over the existing dashboard.
// Content and hit regions use the same local cell coordinates in every palette.
type Surface struct {
	Bounds       layout.Region
	viewW, viewH int
	background   string
	rows         []string
}

func NewSurface(bounds layout.Region, viewWidth, viewHeight int, background string, outline bool) Surface {
	width, height := bounds.W, bounds.H
	s := Surface{
		Bounds: bounds, viewW: viewWidth, viewH: viewHeight, background: background,
	}
	// Reuse the outer padding cells so toggling the outline never moves content.
	if outline && width >= 2 && height >= 2 {
		inside := strings.Repeat(" ", width-2)
		edge := strings.Repeat("─", width-2)
		s.rows = slices.Repeat([]string{theme.Render("│"+inside+"│", theme.Border, background, false)}, height)
		s.rows[0] = theme.Render("┌"+edge+"┐", theme.Border, background, false)
		s.rows[height-1] = theme.Render("└"+edge+"┘", theme.Border, background, false)
	} else {
		blank := theme.Render(strings.Repeat(" ", width), theme.Foreground, background, false)
		s.rows = slices.Repeat([]string{blank}, height)
	}
	return s
}

func (s Surface) Put(x, y int, line string) {
	layout.PutRows(s.rows, x, y, theme.Render(line, theme.Foreground, s.background, false), s.Bounds.W)
}

func (s Surface) PutBlock(x, y int, block layout.Block) []layout.Region {
	for i, line := range block.Lines {
		s.Put(x, y+i, line)
	}
	var hits []layout.Region
	for _, hit := range block.Targets {
		hit.X += x
		hit.Y += y
		if visible, ok := layout.Clip(hit, 0, 0, s.Bounds.W, s.Bounds.H); ok {
			hits = append(hits, s.Screen(visible))
		}
	}
	return hits
}

func (s Surface) Divider(y int) {
	line := strings.Repeat("─", max(0, s.Bounds.W-2*DialogPadding))
	s.Put(DialogPadding, y, theme.Render(line, theme.Divider, s.background, false))
}

func (s Surface) Screen(hit layout.Region) layout.Region {
	hit.X += s.Bounds.X
	hit.Y += s.Bounds.Y
	return hit
}

func (s Surface) Render(base string) string {
	if s.viewW <= 0 || s.viewH <= 0 {
		return ""
	}
	box := strings.Join(s.rows, "\n")
	if s.Bounds.W == s.viewW && s.Bounds.H == s.viewH {
		return box
	}
	return layout.Overlay(base, box, s.Bounds.X, s.Bounds.Y, s.viewW, s.viewH)
}
