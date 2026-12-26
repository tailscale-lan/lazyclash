package proxies

const (
	nodeMinWidth         = 29
	proxyNodeContentRows = 2
	ColumnGap            = 1
	proxyMaxColumns      = 4
	CompactMaxHeight     = 24
	denseMaxHeight       = 16
	spaciousMinHeight    = 36
)

type Grid struct {
	Indent, Columns, CardWidth int
	CardPadding, RowGap        int
	fullHeader                 bool
}

// The outside half-row highlights need one spacer before the first heading
// and after the last. At a two-line pitch, neighboring headings share a spacer.
func (m *Frame) directorySpacing(groups int) (gap, inset int) {
	if m.Narrow() {
		available := m.BodyHeight - m.FixedRows()
		if m.MemberGroup() == "" && available >= 3*groups+1 {
			return 1, 1
		}
		if available >= 3*groups-1 {
			return 1, 0
		}
		return 0, 0
	}
	if m.Height > denseMaxHeight && m.Height < spaciousMinHeight {
		return 1, 1
	}
	return 0, 0 // Tall wide headers include their own padding.
}

func (m *Frame) CardPadding() int {
	if m.Height >= spaciousMinHeight && !m.Plain {
		return 1
	}
	return 0
}

// bodyWidth already excludes the sidebar and the dashboard's outer margins.
// Keep the same slots for short groups and incomplete final rows.
func layoutGrid(bodyWidth, indent int) Grid {
	available := max(1, bodyWidth-indent)
	columns := min(proxyMaxColumns, max(1, (available+ColumnGap)/(nodeMinWidth+ColumnGap)))
	return Grid{
		Indent:    indent,
		Columns:   columns,
		CardWidth: (available - (columns-1)*ColumnGap) / columns,
	}
}

// The terminal height alone determines row spacing. Opening another group
// or filtering members must not resize cards that are already on screen.
func (m *Frame) Grid(width int) Grid {
	indent := 2
	if m.Narrow() {
		indent = 0
	}
	grid := layoutGrid(width, indent)
	grid.fullHeader = !m.Narrow() && m.Height >= spaciousMinHeight
	grid.CardPadding = m.CardPadding()
	switch {
	case m.Height >= spaciousMinHeight && m.Plain:
		grid.RowGap = 2 // Replace both half-block edges with non-interactive whitespace.
	case m.Height > denseMaxHeight && grid.CardPadding == 0:
		grid.RowGap = 1
	}
	return grid
}

func CardHeight(padding int) int {
	return proxyNodeContentRows + 2*padding
}

func (g Grid) headerGap() int {
	if g.fullHeader {
		return 1 // The bottom padding separates the title from its first card.
	}
	return min(1, g.RowGap)
}

func (g Grid) stride() int {
	return CardHeight(g.CardPadding) + g.RowGap
}
