package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

func notificationLayout(o dashboardOptions, headerActions ...layout.Region) []notice.Overlay {
	if o.Dim || o.SidebarOpen || len(o.Notifications) == 0 || o.Width < 20 || o.Height < 7 {
		return nil
	}
	items, hasError, modeFeedback := notice.Ordered(o.noticeView())
	o.Notifications = items
	if len(items) == 0 {
		return nil
	}
	g := dashboardGeometry(o)
	compact := o.Width < 100 || o.Height < 24
	right := 2
	if g.Sidebar {
		right = 3
	}
	rightEdge := o.Width - right
	// Right-side header actions may be covered, but the title, compact
	// navigation and core status must remain readable.
	page := "▎ " + pageTitle(o.Page, o.Locale)
	heading := dashboardHeaderTitle(o, g, page)
	titleX := heading.titleX
	title := dashboardTitle(o, heading.title, page, g.HeaderX+g.HeaderWidth-titleX)
	cornerWidth := min(notice.MaxWidth, rightEdge-titleX-ansi.StringWidth(title)-2)
	width := cornerWidth
	y := 0
	if compact {
		width = min(notice.MaxWidth, rightEdge)
		y = g.HeaderY + 1
	}
	x := rightEdge - width
	bottom := min(dashboardContentBottom(o), max(g.Y, y+o.Height/3))
	inputTargets := notificationInputs(o, g)
	// A card originally confined to row zero can be wider than the space
	// beside the title. Keep the title and retry actions clear when moving it.
	protected := append(inputTargets, layout.Region{Y: g.HeaderY, W: rightEdge - cornerWidth, H: 1})
	if hasError {
		protected = append(protected, headerActions...)
	}
	if cards := notice.Anchored(o.noticeView(), rightEdge, inputTargets, protected); len(cards) > 0 {
		return cards
	}
	if o.Page == "profiles" {
		if !hasError {
			headerActions = nil
		}
		if area, cards := profileNotificationLayout(o, g, inputTargets, headerActions, cornerWidth); len(cards) > 0 {
			return notice.Inset(o.noticeView(), area, false, cards, protected)
		}
	}
	singleResult := len(items) == 1 && items[0].Kind != "working"
	if modeFeedback {
		// Route changes can be retried from the fixed controls, including
		// when they wrap on a small terminal. Keep that whole strip exposed.
		y = g.Y
		for _, input := range inputTargets {
			if input.Y == y {
				y += input.H
			}
		}
		if y >= dashboardContentBottom(o) {
			// Only the short header's separating row is free. A single
			// compact card keeps the notification accessible.
			y, bottom = g.HeaderHeight, g.HeaderHeight+1
		}
	}
	for _, input := range inputTargets {
		if input.X < x+width && input.X+input.W > x && input.Y >= y {
			bottom = min(bottom, input.Y)
		}
	}
	// A single padded result is three rows tall. It can occupy the full
	// header beside the title even when an input starts immediately below.
	paddedResultFits := singleResult && !compact && bottom-y >= 3
	if g.HeaderY > 0 && bottom == g.ContentY && !modeFeedback && !paddedResultFits && (cornerWidth >= 16 || singleResult) {
		// A single compact result fits entirely above the title. A progress
		// action or overflow row must stay to the right of the title below.
		width = cornerWidth
		if singleResult {
			width = min(notice.MaxWidth, rightEdge)
			if width > cornerWidth {
				// This full-width card can only use the padding above the title.
				bottom = g.HeaderY
			}
		}
		x, y, compact = rightEdge-width, 0, true
	}
	// A failed operation can be retried from a page header action. Keep the
	// actual button cells available even when the error outlives this page.
	if hasError {
		for _, action := range headerActions {
			if action.X < x+width && action.X+action.W > x && action.Y >= y && action.Y < bottom {
				y = max(y, action.Y+action.H)
			}
		}
	}
	area := layout.Region{X: rightEdge - width, Y: y, W: width, H: bottom - y}
	if area.H < 1 {
		area.Y = 0
		if o.Height < 24 {
			area.Y = g.ContentY - 1
		}
		area.H = 1
		area.W = min(notice.MaxWidth, rightEdge)
		area.X = rightEdge - area.W
		compact = true
	}
	cards := notice.Place(o.noticeView(), area, compact, inputTargets)
	return notice.Inset(o.noticeView(), area, compact, cards, protected)
}

// Keep the address field and its actions available. Prefer the header or the
// space beside the toolbar when the entire stack fits there with its padding.
// A taller report can use the viewport below the toolbar without moving it.
func profileNotificationLayout(o dashboardOptions, g frame.Geometry, toolbar, headerActions []layout.Region, cornerWidth int) (layout.Region, []notice.Overlay) {
	top := 0
	if cornerWidth < notice.MinWidth {
		top = g.HeaderY + 1
	}
	for _, action := range headerActions {
		top = max(top, action.Y+action.H)
	}
	fullWidth := min(notice.MaxWidth, g.Width)
	headerWidth := fullWidth
	if top <= g.HeaderY {
		headerWidth = cornerWidth
	}
	bottom := dashboardContentBottom(o)
	right := g.X + g.Width
	toolbarTop, toolbarRight, toolbarBottom := bottom, 0, max(top, g.HeaderY+1)
	for _, target := range toolbar {
		toolbarTop = min(toolbarTop, target.Y)
		toolbarRight = max(toolbarRight, target.X+target.W)
		toolbarBottom = max(toolbarBottom, target.Y+target.H)
	}
	height := min(bottom-top, o.Height/3)
	visible := len(o.Notifications)
	var bestRegion layout.Region
	var best []notice.Overlay
	bestRead, bestArea := -1, 0
	for _, area := range []layout.Region{
		{Y: top, W: headerWidth, H: min(height, toolbarTop-top)},
		{Y: top, W: min(headerWidth, right-toolbarRight), H: height},
		{Y: toolbarBottom, W: fullWidth, H: min(bottom-toolbarBottom, o.Height/3)},
	} {
		if area.W < min(notice.MinWidth, fullWidth) || area.H < 1 {
			continue
		}
		area.X = right - area.W
		cards := notice.Place(o.noticeView(), area, false, toolbar)
		readable, padded := 0, 0
		for _, card := range cards {
			if len(card.IDs) > 0 {
				readable++
				if card.Targets[0].Y > card.Bounds.Y {
					padded++
				}
			}
		}
		if padded == visible {
			return area, cards
		}
		cells := area.W * area.H
		if readable > bestRead || readable == bestRead && readable < visible && cells > bestArea {
			bestRegion, best, bestRead, bestArea = area, cards, readable, cells
		}
	}
	return bestRegion, best
}

func notificationInputs(o dashboardOptions, g frame.Geometry) []layout.Region {
	var targets []layout.Region
	scroll, _ := o.Body.Viewport(o.Scroll, g.Height)
	for _, target := range o.Body.Top.Targets {
		switch target.ID {
		case "proxies.search", "conn.search", "rules.search", "providers.search", "logs.search":
			target.X += g.X
			target.Y += g.ContentY
			targets = append(targets, target)
		}
	}
	for _, target := range o.Body.Targets {
		switch target.ID {
		case "profiles.url", "profiles.url.paste", "profiles.url.clear", "profiles.add", "profiles.create", profiles.CancelImportID,
			"proxies.search", "conn.search", "rules.search", "providers.search", "logs.search":
		default:
			if !strings.HasPrefix(target.ID, "profiles.validate.") {
				continue
			}
		}
		if target, ok := o.Body.Project(g, scroll, target); ok {
			targets = append(targets, target)
		}
	}
	return targets
}

func (o dashboardOptions) noticeView() notice.View {
	return notice.View{Locale: o.Locale, Icons: o.Icons, Focus: o.Focus, Hover: o.Hover, Page: o.Page, Spinner: o.Spinner,
		Busy: o.Busy, PlainButtons: o.PlainButtons, NotificationStyle: o.NotificationStyle, Now: o.Now,
		Notifications: o.Notifications, Held: o.heldNotice, Bottom: dashboardContentBottom(o)}
}
