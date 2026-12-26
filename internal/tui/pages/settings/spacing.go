package settings

import "slices"

const (
	compact = iota
	beforeHeading
	afterHeading
	betweenControls
	besideControl
	betweenItems
	spacingLevels
)

type cardGap struct {
	y, priority int
}

func gapBetween(prev, next settingsControl) int {
	control := func(c settingsControl) bool { return c == settingsSelect || c == settingsSwitch }
	switch {
	case prev == settingsGroup:
		return afterHeading
	case control(prev) && control(next),
		prev == settingsSwitch && next == settingsTrailing:
		// A service button can sit directly below the autostart switch.
		return betweenControls
	case control(prev) || control(next):
		return besideControl
	default:
		return betweenItems
	}
}

// Measure once, after wrapping. Equal-priority gaps open in reading order.
func (c *Card) measureSpacing() {
	slices.SortStableFunc(c.gaps, func(a, b cardGap) int { return a.priority - b.priority })
	c.heights[compact] = len(c.Lines)
	for _, gap := range c.gaps {
		c.heights[gap.priority]++
	}
	for i := 1; i < spacingLevels; i++ {
		c.heights[i] += c.heights[i-1]
	}
}

type cardRow struct {
	left, right Card
	height      int
}

// Both columns can spend the same line. Charge only the taller card, and
// reserve the compact grid and separators before granting any extra space.
func sizeRows(rows []cardRow, height int) bool {
	free := height - (len(rows) - 1)
	for i, row := range rows {
		rows[i].height = max(row.left.heights[compact], row.right.heights[compact])
		free -= rows[i].height
	}
	if free <= 0 {
		return false
	}
	for level := 1; level < spacingLevels && free > 0; level++ {
		for i, row := range rows {
			want := max(row.left.heights[level], row.right.heights[level])
			add := min(free, want-row.height)
			rows[i].height += add
			free -= add
		}
	}
	return true
}

// Use spare room inside a shorter card too. Insert only at row boundaries
// so wrapped controls and their entire hit regions stay together.
func (c Card) fit(height int, spaced bool) Card {
	if len(c.Lines) == 0 {
		return c
	}
	content := c.Lines[:len(c.Lines)-c.padding]
	count := min(len(c.gaps), height-len(content))
	// When the grid must scroll, keep both columns compact. Don't spend
	// inactive-tab padding above the tab strip until every pane can do so.
	if !spaced || height == c.heights[compact] {
		count = 0
	}
	if count == 0 && height == len(c.Lines) {
		return c
	}
	offsets := make([]int, len(content))
	for _, gap := range c.gaps[:count] {
		offsets[gap.y] = 1
	}
	lines := make([]string, 0, height)
	blank := content[0]
	for y, line := range content {
		if offsets[y] != 0 {
			lines = append(lines, blank)
		}
		offsets[y] = len(lines) - y
		lines = append(lines, line)
	}
	for len(lines) < height {
		lines = append(lines, blank)
	}
	c.Lines = lines
	for i, hit := range c.Targets {
		c.Targets[i].Y += offsets[hit.Y]
	}
	for i, row := range c.rows {
		c.rows[i].Y += offsets[row.Y]
	}
	return c
}
