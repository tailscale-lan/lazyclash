package settings

import (
	"slices"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func (o Options) KeyboardTargets(targets []layout.Region) []layout.Region {
	return slices.DeleteFunc(slices.Clone(targets), func(hit layout.Region) bool {
		return hit.TooltipOnly() || hit.PointerOnly || IsTabID(hit.ID) && hit.ID != o.Tab.ID()
	})
}

func (o Options) focusColumns(width int) [2][]layout.Region {
	var columns [2][]layout.Region
	for _, target := range o.KeyboardTargets(o.Layout(width).Targets) {
		column := 0
		if width >= ColumnsMinWidth && target.X >= width/2 {
			column = 1
		}
		columns[column] = append(columns[column], target)
	}
	return columns
}

func (o Options) Move(width int, key string) (layout.Region, bool, bool) {
	if o.Focus == "menu" || o.Focus == "nav.settings" {
		return layout.Region{}, false, false
	}
	var dx, dy int
	switch key {
	case "left", "h":
		dx = -1
	case "right", "l":
		dx = 1
	case "up", "k":
		dy = -1
	case "down", "j":
		dy = 1
	default:
		return layout.Region{}, false, false
	}
	if dx != 0 && width < ColumnsMinWidth {
		return layout.Region{}, false, false
	}
	columns := o.focusColumns(width)
	origins := columns
	if dx != 0 && o.Busy {
		// A save can temporarily disable the focused control. Locate its row
		// in the idle layout, while keeping destinations limited to enabled controls.
		o.Busy = false
		origins = o.focusColumns(width)
	}
	for c, column := range origins {
		for i, target := range column {
			if target.ID != o.Focus {
				continue
			}
			switch {
			case dy != 0:
				for j := i + dy; j >= 0 && j < len(column); j += dy {
					if column[j].Y != target.Y {
						target = column[j]
						break
					}
				}
			case c+dx < 0:
				return layout.Region{}, true, true
			case c+dx < len(columns):
				target = nearestSettingsRow(target, columns[c+dx])
			}
			return target, false, true
		}
	}
	return layout.Region{}, false, false
}

func nearestSettingsRow(source layout.Region, candidates []layout.Region) layout.Region {
	nearest, bestDistance := source, 0
	for i, target := range candidates {
		// Overlapping rows have distance zero. Visual order breaks ties upwards.
		distance := max(0, target.Y-(source.Y+source.H-1), source.Y-(target.Y+target.H-1))
		if i == 0 || distance < bestDistance {
			nearest, bestDistance = target, distance
		}
	}
	return nearest
}

// SectionLink describes the active keyboard path through one rendered card.
type SectionLink struct {
	Bounds, First, Focused layout.Region
}

func (o Options) SectionLinks(width int) []SectionLink {
	page := o.Layout(width)
	targets := o.KeyboardTargets(page.Targets)
	links := make([]SectionLink, 0, len(page.Sections))
	for _, section := range page.Sections {
		link := SectionLink{Bounds: section}
		for _, hit := range targets {
			if !layout.Overlap(section, hit) {
				continue
			}
			if link.First.ID == "" {
				link.First = hit
			}
			if hit.ID == o.Focus {
				link.Focused = hit
			}
		}
		if link.First.ID != "" {
			links = append(links, link)
		}
	}
	return links
}
