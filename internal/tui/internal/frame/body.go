package frame

import "github.com/nelvko/lazyclash/internal/tui/layout"

// Body is the document window shared by the dashboard pages. Lines start at
// Start, but the hit rectangles stay in full document coordinates. Top sits
// above the viewport. Pinned covers its first rows without moving the rest.
type Body struct {
	layout.Block
	Start, Total int
	Top, Pinned  layout.Block
	RangeLabel   string
}

// Viewport clamps the offset for both partial and complete documents.
func (b *Body) Viewport(scroll, height int) (int, int) {
	total := b.Total
	if total == 0 {
		total = len(b.Lines)
	}
	return max(0, min(scroll, total-height)), total
}

// Project maps a document control to terminal cells, excluding pinned rows.
func (b *Body) Project(g Geometry, scroll int, hit layout.Region) (layout.Region, bool) {
	pinned := len(b.Pinned.Lines)
	hit.X += g.X
	hit.Y += g.Y - scroll
	return layout.Clip(hit, g.X, g.Y+pinned, g.Width, g.Height-pinned)
}

// Paint returns the focused tooltip whose anchor scrolled out of view.
// Input suppression and clipping to the terminal belong to the caller.
func (b *Body) Paint(g Geometry, scroll int, focus string, put func(x, y int, line string), add func(layout.Region)) (offscreen layout.Region) {
	for i := range min(len(b.Top.Lines), g.Y-g.ContentY) {
		put(g.X, g.ContentY+i, layout.Pad(b.Top.Lines[i], g.Width))
	}
	for _, hit := range b.Top.Targets {
		hit.X += g.X
		hit.Y += g.ContentY
		if hit, ok := layout.Clip(hit, g.X, g.ContentY, g.Width, g.Y-g.ContentY); ok {
			add(hit)
		}
	}
	for i, line := range b.Pinned.Lines {
		put(g.X, g.Y+i, line)
	}
	for _, hit := range b.Pinned.Targets {
		hit.X += g.X
		hit.Y += g.Y
		add(hit)
	}
	for i := len(b.Pinned.Lines); i < g.Height; i++ {
		index := scroll + i - b.Start
		if index >= 0 && index < len(b.Lines) {
			put(g.X, g.Y+i, layout.Pad(b.Lines[index], g.Width))
		}
	}
	for _, hit := range b.Targets {
		clipped, visible := b.Project(g, scroll, hit)
		if visible {
			add(clipped)
		}
		if focus != "" && hit.Tooltip.Owner == focus && (!visible || clipped.Tooltip.Owner == "") {
			offscreen = hit
		}
	}
	return offscreen
}
