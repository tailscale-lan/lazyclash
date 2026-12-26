package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// The sidebar owns the global core state. Compact layouts keep it in the title
// without taking space from page actions, shedding the repeated logo first.
func dashboardTitle(o dashboardOptions, title, page string, width int) string {
	if width <= 0 {
		return ""
	}
	if dashboardGeometry(o).Sidebar || o.Header.coreStatusInBody {
		return layout.Crop(title, width)
	}
	full, compact, color := headerCoreState(o)
	badge := full
	if o.Width < 40 || ansi.StringWidth(page)+1+ansi.StringWidth(full) > width {
		badge = compact
	}
	if ansi.StringWidth(badge) > width {
		return theme.Render("?", color, theme.Background, o.Dim)
	}
	room := width - ansi.StringWidth(badge) - 1
	if title == "" || room <= 0 {
		return theme.Render(badge, color, theme.Background, o.Dim)
	}
	if ansi.StringWidth(title) > room {
		title = page
	}
	return layout.Crop(title, room) + theme.Render(" "+badge, color, theme.Background, o.Dim)
}

func headerCoreState(o dashboardOptions) (full, compact, color string) {
	control, compact := corestatus.Control(o.Snapshot, o.Locale, o.CoreAction, o.Busy, o.StateUnavailable)
	control.Icons = o.Icons
	full, color = control.StatusFace()
	if !o.PlainButtons {
		compact, _, _ = strings.Cut(full, " ")
	}
	return full, compact, color
}
