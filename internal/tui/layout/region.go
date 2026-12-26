package layout

import (
	"image"
	"strings"
)

const TooltipPrefix = "tooltip:"

// The owner is the control's focus ID. A text anchor narrows both hover and placement.
type Tooltip struct {
	Owner, Text  string
	HoverID      string          // Optional subregion with its own hint but the same click action.
	MessageKey   string          // Shared controls can defer translation until their frame is displayed.
	OnFocus      bool            // Show automatically after keyboard focus settles on this action.
	HasConfigKey bool            // The last line lists the associated YAML keys.
	KeepKeyHints bool            // Keep the focused control's shortcuts in the footer while shown.
	Live         bool            // Refresh text without cancelling a stationary hover.
	TextAnchor   image.Rectangle // Relative to the hit region.
	AboveRows    int             // Rows free of other text above the text anchor.
	AvoidAbove   int             // Keep this many rows immediately above the hit visible.
}

func (b Tooltip) ID() string { return TooltipPrefix + b.Owner }

func (r Region) Contains(x, y int) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

func (r Region) WithTooltip(key string) Region {
	r.Tooltip = Tooltip{Owner: r.ID, MessageKey: key, OnFocus: true}
	return r
}

func (r Region) TooltipOnly() bool { return strings.HasPrefix(r.ID, TooltipPrefix) }

func (r Region) TooltipTextRect() image.Rectangle {
	return r.Tooltip.TextAnchor.Add(image.Pt(r.X, r.Y))
}

// Anchor is the part of a control that identifies it when only a few rows fit.
func (r Region) Anchor() Region {
	if r.TitleRow != 0 {
		r.Y += int(r.TitleRow) - 1
		r.H, r.TitleRow = 1, 1
	}
	return r
}

// RevealScroll returns the body offset needed to keep the target visible.
func RevealScroll(scroll, height, inset int, hit Region) int {
	if hit.H > height-inset {
		hit = hit.Anchor()
	}
	if hit.Y-inset < scroll {
		scroll = max(0, hit.Y-inset)
	}
	if hit.Y+hit.H > scroll+height {
		scroll = max(0, hit.Y+hit.H-height)
	}
	return scroll
}

// Find returns the first region with the given logical control ID.
func Find(regions []Region, id string) (Region, bool) {
	for i := range regions {
		if regions[i].ID == id {
			return regions[i], true
		}
	}
	return Region{}, false
}
