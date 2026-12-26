package widget

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestHalfRowFitsCellBudget(t *testing.T) {
	const base, active = "#112233", "#445566"
	for _, width := range []int{1, 2, 39, 40} {
		for _, line := range []string{
			HalfRow(width, base, active, base),
			HalfRow(width, active, base, base),
		} {
			if got := ansi.StringWidth(line); got != width {
				t.Errorf("edge %q occupies %d cells, want %d", ansi.Strip(line), got, width)
			}
		}
	}
}
