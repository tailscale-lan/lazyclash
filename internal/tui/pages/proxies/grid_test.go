package proxies

import (
	"fmt"
	"testing"
)

func TestProxyGridUsesMinimumCardWidth(t *testing.T) {
	for _, test := range []struct {
		width, indent, columns, cardWidth int
	}{
		{0, 0, 1, 1}, {28, 0, 1, 28}, {29, 0, 1, 29},
		{58, 0, 1, 58}, {59, 0, 2, 29},
		{88, 0, 2, 43}, {89, 0, 3, 29},
		{118, 0, 3, 38}, {119, 0, 4, 29},
		{60, 2, 1, 58}, {61, 2, 2, 29},
		{91, 2, 3, 29}, {121, 2, 4, 29},
		{175, 2, 4, 42}, {375, 2, 4, 92},
	} {
		t.Run(fmt.Sprint(test.width, "/", test.indent), func(t *testing.T) {
			grid := layoutGrid(test.width, test.indent)
			if grid.Columns != test.columns || grid.CardWidth != test.cardWidth || grid.Indent != test.indent {
				t.Fatalf("unexpected grid: %+v", grid)
			}
			available := max(1, test.width-test.indent)
			used := grid.Columns*grid.CardWidth + (grid.Columns-1)*ColumnGap
			if used > available || available-used >= grid.Columns || grid.Columns > 1 && grid.CardWidth < nodeMinWidth {
				t.Fatalf("grid overflowed, wasted a full column of cells or made cards too narrow: %+v available=%d", grid, available)
			}
		})
	}
}
