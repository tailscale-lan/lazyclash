package tui

import (
	"image"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Check only the cells the box would cover. A wide glyph counts even when
// only its first or last cell falls inside the box.
func tooltipSpaceFree(rows []string, box layout.Region) bool {
	for y := box.Y; y < box.Y+box.H && y < len(rows); y++ {
		line := rows[y]
		var state byte
		for x := 0; x < box.X+box.W && line != ""; {
			seq, width, n, next := ansi.DecodeSequence(line, state, nil)
			if width > 0 && x+width > box.X && seq != " " {
				return false
			}
			x, line, state = x+width, line[n:], next
		}
	}
	return true
}

func (m *Model) tooltipBelow(above, below layout.Region, height int, icon image.Rectangle) bool {
	if above.H < height || below.H < height {
		return below.H > above.H
	}
	rows := strings.Split(m.screen, "\n")
	freeAbove, freeBelow := tooltipSpaceFree(rows, above), tooltipSpaceFree(rows, below)
	if freeAbove != freeBelow {
		return freeBelow
	}
	// Prefer above on a tie, except when continuing along the same toolbar.
	// Adjacent buttons may have up to two cells of padding between hitboxes.
	prev := m.tooltip.belowIcon
	return !icon.Empty() && !prev.Empty() && prev.Min.Y == icon.Min.Y &&
		icon.Min.X <= prev.Max.X+2 && prev.Min.X <= icon.Max.X+2
}

// Keep hyphenated YAML keys together when wrapping a list of settings.
func configKeyLines(keys string, width int) []string {
	var lines []string
	for _, key := range strings.Fields(keys) {
		last := len(lines) - 1
		if last >= 0 && ansi.StringWidth(lines[last]+"  "+key) <= width {
			lines[last] += "  " + key
		} else {
			lines = append(lines, key)
		}
	}
	return lines
}

// renderTooltip leaves the anchor exposed so the pointer can stay on it.
// Notifications keep their foreground.
func (m *Model) renderTooltip(content string, anchor, area layout.Region, notifications []notice.Overlay) (string, layout.Region) {
	edge, background := 0, theme.TooltipBackground
	if m.lowColor() {
		edge, background = 1, theme.Raised
	}
	inset := 1 + edge // Always leave one padding cell between the text and either side.
	contentWidth := min(lipgloss.Width(content), 48, area.W-2*inset)
	top, bottom := area.Y, area.Y+area.H
	alignText := !anchor.Tooltip.TextAnchor.Empty()
	if alignText {
		textRect := anchor.TooltipTextRect()
		top = max(top, textRect.Min.Y-anchor.Tooltip.AboveRows)
		anchor = layout.Region{X: textRect.Min.X, Y: textRect.Min.Y, W: textRect.Dx(), H: textRect.Dy()}
	} else {
		// Place the hint against the painted row, independent of clickable padding.
		anchor = anchor.Anchor()
		// A leading focus gutter accepts clicks but is not part of the face.
		// Center the hint on the face the pointer actually highlights.
		if inset := int(anchor.HoverInset); inset > 0 && inset < anchor.W {
			anchor.X, anchor.W, anchor.HoverInset = anchor.X+inset, anchor.W-inset, 0
		}
	}
	avoidAbove := anchor.Tooltip.AvoidAbove
	anchor, visible := layout.Clip(anchor, area.X, top, area.W, bottom-top)
	if !visible || contentWidth < 1 {
		return m.screen, layout.Region{}
	}

	var icon image.Rectangle
	if anchor.Tooltip.OnFocus && anchor.H == 1 {
		icon = image.Rect(anchor.X, anchor.Y, anchor.X+anchor.W, anchor.Y+1)
	}
	// Extend the placement bounds, but not the actual pointer/focus hitbox.
	skip := min(avoidAbove, anchor.Y-top)
	anchor.Y -= skip
	anchor.H += skip

	width := contentWidth + 2*inset
	x := anchor.X + anchor.W/2 - width/2
	if alignText {
		x = anchor.X - inset
	}
	x = max(area.X, min(x, area.X+area.W-width))
	anchorBottom := anchor.Y + anchor.H
	for _, card := range notifications {
		r := card.Bounds
		if slices.ContainsFunc(card.Targets, func(hit layout.Region) bool { return hit.ID == anchor.ID }) {
			// Controls sit on the first text row. Like any icon, the hint goes
			// directly above it, over the card's blank top padding if it has
			// one. Below, it must clear the card so it never covers the text.
			anchorBottom = max(anchorBottom, r.Y+r.H)
			continue
		}
		if layout.Overlap(anchor, r) {
			return m.screen, layout.Region{}
		}
		if r.X >= x+width || r.X+r.W <= x {
			continue
		}
		if r.Y < anchor.Y {
			top = max(top, min(anchor.Y, r.Y+r.H))
		}
		if r.Y+r.H > anchorBottom {
			bottom = min(bottom, max(anchorBottom, r.Y))
		}
	}

	if anchor.Tooltip.HasConfigKey {
		if i := strings.LastIndexByte(content, '\n'); i >= 0 {
			keys := configKeyLines(content[i+1:], contentWidth)
			if !m.lowColor() {
				for j, line := range keys {
					keys[j] = theme.Render(line, theme.Muted, background, false)
				}
			}
			content = content[:i+1] + strings.Join(keys, "\n")
		}
	}
	lines := strings.Split(lipgloss.Wrap(content, contentWidth, "/"), "\n")
	height := len(lines) + 2*edge
	above := layout.Region{X: x, W: width, H: min(height, anchor.Y-top)}
	above.Y = anchor.Y - above.H
	below := layout.Region{X: x, Y: anchorBottom, W: width, H: min(height, bottom-anchorBottom)}
	// A text anchor reserves the row above the name for complete hints only.
	if alignText && above.H < height {
		above.H = 0
	}
	bounds := above
	if m.tooltipBelow(above, below, height, icon) {
		bounds = below
	}
	m.tooltip.belowIcon = image.Rectangle{}
	bodyRows := bounds.H - 2*edge
	if bodyRows < 1 {
		return m.screen, layout.Region{}
	}
	if bounds.Y == anchorBottom {
		m.tooltip.belowIcon = icon
	}
	surface := widget.NewSurface(bounds, m.width, m.height, background, edge != 0)
	for i, line := range lines[:bodyRows] {
		if i == bodyRows-1 && len(lines) > bodyRows {
			line += "…"
		}
		surface.Put(inset, i+edge, layout.Crop(line, contentWidth))
	}
	return surface.Render(m.screen), bounds
}

// The same anchor bounds govern painting and keyboard access to covered cards.
func (m *Model) paintTooltip(o *dashboardOptions, g frame.Geometry, cache *dashboardFrame) {
	if hit := tooltipAnchor(m.tooltip.anchors, m.tooltip.open); hit.ID != "" {
		area := layout.Region{X: g.X, Y: g.Y, W: g.Width, H: g.Height}
		if m.network.HasFieldTooltips() && hit.TooltipOnly() {
			area = m.network.BodyBounds
		} else if o.OverlayOwnsKeys || hit.Y < g.Y || g.Sidebar && hit.X < frame.SidebarWidth || strings.HasPrefix(hit.ID, "notification.") {
			area = layout.Region{W: m.width, H: dashboardContentBottom(*o)}
		} else if m.page == "settings" && hit.TooltipOnly() {
			// Long field descriptions should not cross into the adjacent card.
			for _, section := range cache.settings.Sections {
				if x := hit.X - g.X; x >= section.X && x < section.X+section.W {
					area.X, area.W = g.X+section.X, section.W
					break
				}
			}
		} else if pinned := len(o.Body.Pinned.Lines); !hit.Tooltip.TextAnchor.Empty() && hit.Y >= g.Y+pinned {
			// Node names may extend to the terminal edge, below the pinned heading.
			// The heading's own arrow keeps the full body as its placement area.
			area = layout.Region{Y: g.Y + pinned, W: m.width, H: g.Height - pinned}
		}
		m.screen, m.tooltip.bounds = m.renderTooltip(hit.Tooltip.Text, hit, area, m.notification.Overlays)
		// The next input must see the same card titles as the user, even
		// though a click or Enter dismisses the tooltip before dispatch.
		for i, target := range m.targets {
			if target.TitleRow != 0 && layout.Overlap(target.Anchor(), m.tooltip.bounds) {
				m.targets[i].PointerOnly = true
			}
		}
	}
}
