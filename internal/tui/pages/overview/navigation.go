package overview

import (
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func overviewFocusable(hit layout.Region) bool {
	return !hit.TooltipOnly() && !strings.HasPrefix(hit.ID, WebsiteDragPrefix) && !strings.HasPrefix(hit.ID, websiteDropPrefix)
}

// Wrapped controls contribute a mouse region per painted line. Keyboard
// navigation uses the bounding box to reveal the whole control as one stop.
func overviewFocusRegions(stops, targets []layout.Region) []layout.Region {
	for _, hit := range targets {
		if !overviewFocusable(hit) {
			continue
		}
		if n := len(stops); n > 0 && stops[n-1].ID == hit.ID {
			stop := &stops[n-1]
			stop.W = max(stop.W, hit.X+hit.W-stop.X)
			stop.H = hit.Y + hit.H - stop.Y
			continue
		}
		stops = append(stops, hit)
	}
	return stops
}

// CardKey moves between cards or enters the first focusable control.
// A recognized key may legitimately have no target on an empty card.
func (p PageLayout) CardKey(focus, key string) (layout.Region, bool) {
	i := slices.IndexFunc(p.Cards, func(card layout.Region) bool { return card.ID == focus })
	next := max(0, i)
	switch key {
	case "enter", "space", " ":
		if i >= 0 {
			card := p.Cards[i]
			for _, target := range overviewFocusRegions(nil, p.Targets) {
				if card.Contains(target.X, target.Y) {
					return target, true
				}
			}
		}
		return layout.Region{}, true
	case "up", "k":
		next = max(0, next-1)
	case "down", "j":
		next = min(len(p.Cards)-1, next+1)
	case "home":
		next = 0
	case "end":
		next = len(p.Cards) - 1
	default:
		return layout.Region{}, false
	}
	if len(p.Cards) == 0 {
		return layout.Region{}, true
	}
	return p.Cards[next], true
}

// PageFocus retains visible focus and otherwise prefers a visible header
// over the tail of the preceding card.
func (p PageLayout) PageFocus(focus string, top, height int) string {
	if hit, ok := layout.Find(p.FocusTargets(), focus); ok && hit.Y >= top && hit.Y < top+height {
		return focus
	}
	partial := ""
	for _, card := range p.Cards {
		if card.Y >= top && card.Y < top+height {
			return card.ID
		}
		if partial == "" && card.Y < top+height && card.Y+card.H > top {
			partial = card.ID
		}
	}
	if partial != "" {
		return partial
	}
	return focus
}
