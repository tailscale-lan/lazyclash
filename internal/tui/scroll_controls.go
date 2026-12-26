package tui

import (
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	contentScrollUpID   = "content.scroll.up"
	contentScrollDownID = "content.scroll.down"
	contentScrollRailID = "content.scroll.rail"
	sidebarScrollUpID   = "sidebar.scroll.up"
	sidebarScrollDownID = "sidebar.scroll.down"
	sidebarScrollRailID = "sidebar.scroll.rail"
)

func isScrollControlID(id string) bool {
	return id == contentScrollUpID || id == contentScrollDownID || id == contentScrollRailID ||
		id == sidebarScrollUpID || id == sidebarScrollDownID || id == sidebarScrollRailID
}

func scrollArrowHit(id string, x, y int) layout.Region {
	return layout.Region{ID: id, X: x, Y: y, W: 1, H: 1, PointerOnly: true}
}

func scrollRailHit(id string, x, y, height int) layout.Region {
	return layout.Region{ID: id, X: x, Y: y, W: 1, H: height, PointerOnly: true}
}

func drawContentScroll(o *dashboardOptions, g frame.Geometry, total int, targets []layout.Region, put func(int, int, string)) []layout.Region {
	scroll := o.Scroll
	// Keep the track and its hit targets in the outer gutter at the right
	// edge. The direction marker shares that column on the final row.
	railX := min(o.Width-1, g.X+g.Width)

	marker := o.Icons.Glyph(widget.IconScrollDown)
	if scroll > 0 && scroll+g.Height >= total {
		marker = o.Icons.Glyph(widget.IconScrollUp)
	} else if scroll > 0 {
		marker = o.Icons.Glyph(widget.IconScrollBoth)
	}
	markerColor := theme.Accent
	if o.Hover == contentScrollUpID || o.Hover == contentScrollDownID {
		markerColor = theme.Focus
	}
	// Keep the track visible whenever the document overflows. Hovering a
	// control raises its contrast and shows the matching direction glyph.
	for row, cell := range widget.Scrollbar(g.Height, scroll, g.Height, total, theme.Background) {
		put(railX, g.Y+row, cell)
	}
	put(railX, g.Y+g.Height-1, theme.Render(marker, markerColor, theme.Background, o.Dim))
	if o.Hover == contentScrollUpID {
		put(railX, g.Y, theme.Render(o.Icons.Glyph(widget.IconScrollUp), theme.Focus, theme.Background, o.Dim))
	}
	if o.Hover == contentScrollDownID {
		put(railX, g.Y+g.Height-1, theme.Render(o.Icons.Glyph(widget.IconScrollDown), theme.Focus, theme.Background, o.Dim))
	}
	if scroll > 0 {
		targets = append(targets, scrollArrowHit(contentScrollUpID, railX, g.Y))
	}
	if scroll+g.Height < total {
		targets = append(targets, scrollArrowHit(contentScrollDownID, railX, g.Y+g.Height-1))
	}
	if scroll+g.Height >= total && scroll > 0 {
		targets = append(targets, scrollArrowHit(contentScrollUpID, railX, g.Y+g.Height-1))
	}
	targets = append(targets, scrollRailHit(contentScrollRailID, railX, g.Y, g.Height))
	return targets
}

func (m *Model) contentScrollClick(id string, y int) bool {
	if id != contentScrollUpID && id != contentScrollDownID && id != contentScrollRailID {
		return false
	}
	g := m.viewport()
	maximum := max(0, m.total-g.Height)
	if maximum == 0 || g.Height == 0 {
		return true
	}
	switch id {
	case contentScrollUpID:
		m.scroll = max(0, m.scroll-max(1, g.Height-1))
	case contentScrollDownID:
		m.scroll = min(maximum, m.scroll+max(1, g.Height-1))
	case contentScrollRailID:
		position := min(max(0, y-g.Y), max(0, g.Height-1))
		m.scroll = widget.ScrollbarPosition(g.Height, g.Height, m.total, position)
	}
	m.hover = ""
	return true
}

func (m *Model) sidebarScrollClick(id string, y int) bool {
	if id != sidebarScrollUpID && id != sidebarScrollDownID && id != sidebarScrollRailID {
		return false
	}
	o := m.layoutOptions()
	popup := m.sidebarOpen && !dashboardGeometry(o).Sidebar
	g := sidebarGeometry(o, popup)
	if !m.sidebar.initialized || g.height == 0 {
		return true
	}
	maximum := max(0, m.sidebar.viewport.TotalLineCount()-g.height)
	if maximum == 0 {
		return true
	}
	step := max(1, g.itemHeight)
	switch id {
	case sidebarScrollUpID:
		m.sidebar.viewport.SetYOffset(max(0, m.sidebar.viewport.YOffset()-step))
	case sidebarScrollDownID:
		m.sidebar.viewport.SetYOffset(min(maximum, m.sidebar.viewport.YOffset()+step))
	case sidebarScrollRailID:
		position := min(max(0, y-g.menuY), max(0, g.height-1))
		offset := widget.ScrollbarPosition(g.height, g.height, m.sidebar.viewport.TotalLineCount(), position)
		// Navigation items are intentionally kept whole while dragging or
		// jumping on the rail.
		m.sidebar.viewport.SetYOffset(min(maximum, offset/step*step))
		if position == g.height-1 {
			m.sidebar.viewport.SetYOffset(maximum)
		}
	}
	m.hover = ""
	return true
}
