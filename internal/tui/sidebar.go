package tui

import (
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/traffic"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type sidebarState struct {
	viewport    viewport.Model
	initialized bool
	reveal      bool
	bounds      layout.Region
	focus, page string
	popup       bool
}

type sidebarLayout struct {
	width, menuY, end, height, itemHeight, footerHeight int
}

const sidebarStatusAndRates = 3 // Upload, download, service status.

func (g sidebarLayout) hasRates() bool { return g.footerHeight >= sidebarStatusAndRates }

func sidebarGeometry(o dashboardOptions, popup bool) sidebarLayout {
	g := dashboardGeometry(o)
	s := sidebarLayout{width: min(frame.SidebarWidth, o.Width), menuY: g.HeaderHeight, end: dashboardContentBottom(o)}
	if popup {
		s.menuY = g.ContentY + 1
	}
	available := max(0, s.end-s.menuY)
	if !popup {
		// Always reserve the status. The compact menu takes priority over
		// rates, but expanding the menu must never push the rates out.
		footerRows := min(sidebarStatusAndRates, max(1, available-len(prefs.StartPages())))
		available = max(0, available-footerRows)
	}
	// Keep all seven destinations visible before spending rows on padding.
	s.itemHeight = max(1, min(3, available/len(prefs.StartPages())))
	total := len(prefs.StartPages()) * s.itemHeight
	if total > available {
		available = max(0, available-1)
	}
	s.height = min(total, available/s.itemHeight*s.itemHeight)
	if g.Sidebar && !popup {
		s.footerHeight = s.end - s.menuY - s.height
		if s.height < total {
			s.footerHeight-- // The scroll indicator owns the row below the menu.
		}
	}
	return s
}

func (s *sidebarState) prepare(o dashboardOptions, g sidebarLayout, popup bool, lines []string) {
	bounds := layout.Region{Y: g.menuY, W: g.width, H: g.height}
	reveal := s.reveal || !s.initialized || s.bounds != bounds || s.popup != popup || s.page != o.Page || (strings.HasPrefix(o.Focus, "nav.") && s.focus != o.Focus)
	if !s.initialized {
		s.viewport = viewport.New()
		s.viewport.SoftWrap = false
		s.initialized = true
	}
	s.viewport.SetWidth(g.width)
	s.viewport.SetHeight(g.height)
	s.viewport.MouseWheelDelta = g.itemHeight
	s.viewport.SetContentLines(lines)
	// Keep whole items visible, including when resizing out of tiny mode.
	s.viewport.SetYOffset(s.viewport.YOffset() / g.itemHeight * g.itemHeight)
	if reveal {
		selected := o.Page
		if strings.HasPrefix(o.Focus, "nav.") {
			selected = strings.TrimPrefix(o.Focus, "nav.")
		}
		for index, page := range prefs.StartPages() {
			if page != selected {
				continue
			}
			top, bottom := index*g.itemHeight, (index+1)*g.itemHeight
			if top < s.viewport.YOffset() {
				s.viewport.SetYOffset(top)
			} else if bottom > s.viewport.YOffset()+g.height {
				s.viewport.SetYOffset(bottom - g.height)
			}
			break
		}
	}
	s.bounds, s.focus, s.page, s.popup = bounds, o.Focus, o.Page, popup
	s.reveal = false
}

func drawSidebar(rows []string, o dashboardOptions, popup bool) []layout.Region {
	g := sidebarGeometry(o, popup)
	if g.width < 4 || g.end < 4 || g.height == 0 {
		return nil
	}
	header := dashboardGeometry(o)
	var targets []layout.Region
	var logoTarget *layout.Region
	start := 0
	if popup {
		start = header.ContentY
	}
	for y := start; y < g.end; y++ {
		layout.PutRows(rows, 0, y, theme.Render(strings.Repeat(" ", g.width), theme.Foreground, theme.SidebarBackground, o.Dim), o.Width)
		if popup {
			layout.PutRows(rows, g.width-1, y, theme.Render("│", theme.Divider, theme.SidebarBackground, o.Dim), o.Width)
		}
	}
	logoY := header.HeaderY
	if popup {
		logoY = start
	}
	if g.width >= len("lazyClash")+2 {
		wordmark := logoText(theme.SidebarBackground, o.Dim)
		logoX := (g.width - ansi.StringWidth(wordmark) + 1) / 2
		layout.PutRows(rows, logoX, logoY, wordmark, o.Width)
		hit := layout.Region{ID: "logo", X: 0, Y: logoY, W: g.width, H: 1, Tooltip: layout.Tooltip{Owner: "logo", Text: o.Locale.T("about.title")}}
		logoTarget = &hit
	}
	pages := prefs.StartPages()
	// A common left edge keeps icons in one column. In a narrow popup
	// drop the whole column before clipping any page name.
	iconGap := o.Icons.LeadingGap()
	iconColumn := 0
	if o.Icons == widget.NerdIcons {
		for _, page := range pages {
			iconColumn = max(iconColumn, 1+len(iconGap)+ansi.StringWidth(pageTitle(page, o.Locale)))
		}
		if iconColumn > g.width-6 {
			iconColumn = 0
		}
	}
	lines := make([]string, len(pages)*g.itemHeight)
	x, width := 0, g.width
	if popup {
		x, width = 1, g.width-2
	}
	// At a two-line pitch each label shares the preceding spacer with
	// the previous item. Keep the viewport and all hit regions unchanged.
	halfRows := g.itemHeight == 2 && !o.PlainButtons && !o.Monochrome && !o.Dim
	previous := theme.SidebarBackground
	for index, page := range pages {
		id := "nav." + page
		label := pageTitle(page, o.Locale)
		labelStyle := lipgloss.NewStyle()
		current := ""
		background, foreground := theme.SidebarBackground, theme.Muted
		if page == o.Page {
			background, foreground = theme.Background, theme.SelectionForeground
			if popup {
				background = theme.SelectionBackground
			}
			labelStyle = labelStyle.Bold(true)
			if o.PlainButtons {
				current = " •"
			}
		}
		if o.Hover == id && page != o.Page {
			foreground = theme.Foreground
			if popup {
				background = theme.HoverBackground
			}
		}
		marker := "  "
		if o.Focus == id {
			marker = widget.IconFocus + " "
		}
		if iconColumn > 0 {
			label = o.Icons.Page(page, page == o.Page) + iconGap + label
		}
		label = layout.Crop(labelStyle.Render(label), max(1, g.width-6))
		padding := (g.width - 2 - max(iconColumn, ansi.StringWidth(label))) / 2
		value := strings.Repeat(" ", max(0, padding-2)) + theme.Render(ansi.Cut(marker, max(0, 2-padding), 2), theme.Focus, background, o.Dim) + label + current
		value = layout.Pad(value, g.width-2)
		for row := 0; row < g.itemHeight; row++ {
			y := index*g.itemHeight + row
			lines[y] = theme.Render(strings.Repeat(" ", g.width), foreground, background, o.Dim)
			if popup {
				lines[y] = theme.Render(" "+strings.Repeat(" ", g.width-2)+"│", theme.Divider, theme.SidebarBackground, o.Dim)
			}
			line := strings.Repeat(" ", g.width-2)
			if row == g.itemHeight/2 {
				line = value
			}
			layout.PutRows(lines, 1, y, theme.Render(line, foreground, background, o.Dim), g.width)
		}
		if halfRows && previous != background {
			edge := widget.HalfRow(width, previous, background, theme.SidebarBackground)
			layout.PutRows(lines, x, index*g.itemHeight, edge, g.width)
		}
		previous = background
		targets = append(targets, layout.Region{ID: id, X: x, Y: index * g.itemHeight, W: width, H: g.itemHeight})
	}
	s := o.Sidebar
	if s == nil {
		s = &sidebarState{}
	}
	s.prepare(o, g, popup, lines)
	for row, line := range strings.Split(s.viewport.View(), "\n") {
		if row >= g.height {
			break
		}
		layout.PutRows(rows, 0, g.menuY+row, line, o.Width)
	}
	visible := targets[:0]
	for _, target := range targets {
		target.Y += g.menuY - s.viewport.YOffset()
		if target, ok := layout.Clip(target, 0, g.menuY, g.width, g.height); ok {
			visible = append(visible, target)
		}
	}
	var scrollHits []layout.Region
	// The last column remains a dedicated rail hit area even when the menu
	// labels fill the viewport. The arrows above and below it stay visible.
	totalLines := len(lines)
	if totalLines > g.height && g.height > 0 {
		arrowX, railX := g.width-2, g.width-1
		if !s.viewport.AtTop() {
			scrollHits = append(scrollHits, scrollArrowHit(sidebarScrollUpID, arrowX, max(0, g.menuY-1)))
		}
		if !s.viewport.AtBottom() && g.menuY+g.height < o.Height {
			scrollHits = append(scrollHits, scrollArrowHit(sidebarScrollDownID, arrowX, g.menuY+g.height))
		}
		scrollHits = append(scrollHits, scrollRailHit(sidebarScrollRailID, railX, g.menuY, g.height))
		for row, cell := range widget.Scrollbar(g.height, s.viewport.YOffset(), g.height, totalLines, theme.SidebarBackground) {
			if o.Hover == sidebarScrollRailID && ansi.Strip(cell) == "┃" {
				cell = theme.Render("┃", theme.Focus, theme.SidebarBackground, o.Dim)
			}
			layout.PutRows(rows, railX, g.menuY+row, cell, o.Width)
		}
	}
	if logoTarget != nil {
		visible = append([]layout.Region{*logoTarget}, visible...)
	}
	// Scroll controls take precedence over the logo and navigation labels when
	// their one-cell gutter happens to share the same row.
	visible = append(scrollHits, visible...)
	if !s.viewport.AtTop() {
		color := theme.Muted
		if o.Hover == sidebarScrollUpID {
			color = theme.Focus
		}
		layout.PutRows(rows, g.width-2, max(0, g.menuY-1), theme.Render(o.Icons.Glyph(widget.IconScrollUp), color, theme.SidebarBackground, o.Dim), o.Width)
	}
	if !s.viewport.AtBottom() && g.menuY+g.height < o.Height {
		color := theme.Muted
		if o.Hover == sidebarScrollDownID {
			color = theme.Focus
		}
		layout.PutRows(rows, g.width-2, g.menuY+g.height, theme.Render(o.Icons.Glyph(widget.IconScrollDown), color, theme.SidebarBackground, o.Dim), o.Width)
	}
	if !popup {
		if tip := g.drawFooter(rows, o); tip.ID != "" {
			visible = append(visible, tip)
		}
	}
	if y := g.menuY + g.height; halfRows && previous != theme.SidebarBackground && y < g.end {
		// The final label may abut the rate readout or the popup border.
		if strings.TrimSpace(ansi.Strip(ansi.Cut(rows[y], x, x+width))) == "" {
			layout.PutRows(rows, x, y, widget.HalfRow(width, previous, theme.SidebarBackground, theme.SidebarBackground), o.Width)
		}
	}
	return visible
}

func (g sidebarLayout) drawFooter(rows []string, o dashboardOptions) layout.Region {
	center := func(y int, line string) layout.Region {
		line = layout.Crop(line, g.width)
		w := ansi.StringWidth(line)
		x := (g.width - w + 1) / 2
		layout.PutRows(rows, x, y, line, o.Width)
		return layout.Region{X: x, Y: y, W: w, H: 1}
	}
	// Anchor the status by capacity alone, even when rates disappear.
	statusY := g.end - 1
	if g.footerHeight == 2 || g.footerHeight > sidebarStatusAndRates {
		statusY--
	}
	control, _ := corestatus.Control(o.Snapshot, o.Locale, o.CoreAction, o.Busy, o.StateUnavailable)
	control.Icons = o.Icons
	full, color := control.StatusFace()
	symbol, label, _ := strings.Cut(full, " ")
	status := theme.Render(symbol, color, theme.SidebarBackground, o.Dim) + theme.Render(" "+label, theme.Foreground, theme.SidebarBackground, o.Dim)
	hit := center(statusY, status)
	avoidAbove := 0
	if control.Toggle.On && g.hasRates() {
		up, down := sidebarRates(o)
		// Reserve six cells for a rounded value such as 1024.0 and five for KiB/s.
		const numberWidth, unitWidth = 6, 5
		idleRate := termtext.Rate(0)
		row := func(arrow, value, color string) string {
			number, unit, _ := strings.Cut(value, " ")
			pad := strings.Repeat(" ", 2+numberWidth-ansi.StringWidth(number))
			columns := pad + number + "  " + layout.Pad(unit, unitWidth)
			valueColor := theme.Foreground
			if value == idleRate {
				valueColor = theme.Muted
			}
			return theme.Render(arrow, color, theme.SidebarBackground, o.Dim) + theme.Render(columns, valueColor, theme.SidebarBackground, o.Dim)
		}
		uploadY := statusY - 2
		if g.footerHeight >= sidebarStatusAndRates+2 {
			uploadY-- // Separate the readings from the status when space permits.
		}
		center(uploadY, row("↑", up, theme.TrafficUploadColor))
		center(uploadY+1, row("↓", down, theme.TrafficDownloadColor))
		// A bordered tooltip or a compact footer cannot use the one-row gap.
		if o.PlainButtons || uploadY+2 == statusY {
			avoidAbove = statusY - uploadY
		}
	}
	clock := corestatus.Uptime(control, o.Snapshot.Service, o.Now)
	if clock == "" {
		return layout.Region{}
	}
	hit.Tooltip = layout.Tooltip{
		Owner: "sidebar.uptime", Text: o.Locale.T("dashboard.core.uptime", clock),
		Live: true, KeepKeyHints: true, AvoidAbove: avoidAbove,
	}
	hit.ID = hit.Tooltip.ID()
	return hit
}

func sidebarRates(o dashboardOptions) (up, down string) {
	last, current := traffic.Latest(&o.Snapshot, &o.Runtime, o.TrafficHistory, o.Now)
	if !o.RuntimeReceived || o.StateUnavailable || !current {
		return "—", "—"
	}
	return termtext.Rate(last.Up), termtext.Rate(last.Down)
}

func (m *Model) sidebarWheel(msg tea.MouseWheelMsg) bool {
	if m.wizard.Open || m.downloads.Open || m.form != "" {
		return false
	}
	o := m.layoutOptions()
	if !dashboardGeometry(o).Sidebar && !m.sidebarOpen {
		return false
	}
	point := msg.Mouse()
	inside := point.X >= 0 && point.X < min(frame.SidebarWidth, m.width)
	if inside && m.sidebar.initialized && point.Y >= m.sidebar.bounds.Y && point.Y < m.sidebar.bounds.Y+m.sidebar.bounds.H {
		m.sidebar.viewport, _ = m.sidebar.viewport.Update(msg)
		m.hover = ""
	}
	// Neither the sidebar's fixed chrome nor a popup's backdrop scrolls the body.
	return inside || m.sidebarOpen
}
