package proxies

import (
	"fmt"
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// A grid's member order already incorporates sorting and filtering. Look up the
// original member ID once, then move by visual index, never by source index.
func (l BodyLayout) memberAt(id string) (*BodyPart, int) {
	var gi, ni int
	if _, err := fmt.Sscanf(CardFocus(id), "node.%d.%d", &gi, &ni); err != nil {
		return nil, -1
	}
	for i := range l.Parts {
		part := &l.Parts[i]
		if part.Group == gi && len(part.Members) > 0 {
			if pos := slices.Index(part.Members, ni); pos >= 0 {
				return part, pos
			}
		}
	}
	return nil, -1
}

func (g Grid) memberPosition(part *BodyPart, pos int) (x, y int) {
	return g.Indent + (pos%g.Columns)*(g.CardWidth+ColumnGap), part.Y + (pos/g.Columns)*g.stride()
}

func (g Grid) memberTarget(part *BodyPart, pos int) layout.Region {
	x, y := g.memberPosition(part, pos)
	return layout.Region{
		ID: fmt.Sprintf("node.%d.%d", part.Group, part.Members[pos]), X: x, Y: y,
		W: g.CardWidth, H: CardHeight(g.CardPadding), TitleRow: uint8(g.CardPadding + 1),
	}
}

// FocusTarget resolves only the focused control, including an inline delay
// action. Its geometry matches the first keyboard region for that control.
func (m *Frame) FocusTarget() (layout.Region, bool) {
	return m.target(m.Focus)
}

func (m *Frame) target(id string) (layout.Region, bool) {
	body := m.LayoutBody(m.BodyWidth)
	if strings.HasPrefix(CardFocus(id), "node.") {
		if part, pos := body.memberAt(id); part != nil {
			var targets [2]layout.Region
			for _, hit := range m.appendNodeTargets(targets[:0], part, pos, body.Grid) {
				if hit.ID == id {
					return hit, true
				}
			}
		}
	} else {
		for _, part := range body.Parts {
			for _, hit := range part.Block.Targets {
				if hit.ID == id {
					hit.Y += part.Y
					return hit, true
				}
			}
		}
	}
	return layout.Region{}, false
}

// A heading may have several mouse rectangles around its inline actions.
// Retain just its primary one alongside the optional grid it introduces.
type listGroup struct {
	heading layout.Region
	grid    *BodyPart
}

func (l BodyLayout) listGroups() []listGroup {
	var groups []listGroup
	for i := range l.Parts {
		part := &l.Parts[i]
		if len(part.Members) > 0 {
			groups[len(groups)-1].grid = part
			continue
		}
		for _, hit := range part.Block.Targets {
			if !strings.HasPrefix(hit.ID, "group.") || len(groups) > 0 && hit.ID == groups[len(groups)-1].heading.ID {
				continue
			}
			hit.Y += part.Y
			groups = append(groups, listGroup{heading: hit})
		}
	}
	return groups
}

func (l BodyLayout) verticalTarget(id, key string) layout.Region {
	groups := l.listGroups()
	if len(groups) == 0 {
		return layout.Region{}
	}
	switch key {
	case "home":
		return groups[0].heading
	case "end":
		last := groups[len(groups)-1]
		if last.grid != nil {
			return l.Grid.memberTarget(last.grid, len(last.grid.Members)-1)
		}
		return last.heading
	}
	up := key == "up" || key == "k"
	grid, pos := l.memberAt(id)
	cols := l.Grid.Columns
	for i, group := range groups {
		switch {
		case group.heading.ID == id:
			if up {
				if i == 0 {
					return group.heading
				}
				prev := groups[i-1]
				if prev.grid == nil {
					return prev.heading
				}
				return l.Grid.memberTarget(prev.grid, (len(prev.grid.Members)-1)/cols*cols)
			}
			if group.grid != nil {
				return l.Grid.memberTarget(group.grid, 0)
			}
		case grid != nil && group.grid == grid:
			if up {
				if pos < cols {
					return group.heading
				}
				return l.Grid.memberTarget(grid, pos-cols)
			}
			if pos/cols < (len(grid.Members)-1)/cols {
				// Clamp the column on a short final row.
				return l.Grid.memberTarget(grid, min(pos+cols, len(grid.Members)-1))
			}
			if i+1 == len(groups) {
				return l.Grid.memberTarget(grid, pos)
			}
		default:
			continue
		}
		return groups[min(i+1, len(groups)-1)].heading
	}
	return groups[0].heading
}

// NearestTarget restores the closest remaining list entry when a saved
// group disappeared. Without a bookmark it selects the first heading.
func (m *Frame) NearestTarget(previous string) layout.Region {
	index := 0
	_, _ = fmt.Sscanf(previous, "group.%d", &index)
	index = max(0, index)
	body := m.LayoutBody(m.BodyWidth)
	var last layout.Region
	for i := range body.Parts {
		part := &body.Parts[i]
		if n := len(part.Members); n > 0 {
			last = body.Grid.memberTarget(part, min(index, n-1))
			if index < n {
				return last
			}
			index -= n
			continue
		}
		for _, hit := range part.Block.Targets {
			if strings.HasPrefix(hit.ID, "group.") {
				hit.Y += part.Y
				last = hit
				if index == 0 {
					return last
				}
				index--
			}
		}
	}
	return last
}
