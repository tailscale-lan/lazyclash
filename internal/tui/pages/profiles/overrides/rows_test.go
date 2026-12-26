package overrides

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestIncrementalRuleScrollbarTracksFilteredWindow(t *testing.T) {
	// Two two-line rules plus their separating gap form a five-cell rail.
	for _, tc := range []struct {
		name       string
		top, total int
		want       string
	}{
		{"top", 0, 5, "┃┃│││"},
		{"middle", 2, 5, "││┃┃│"},
		{"bottom", 3, 5, "│││┃┃"},
		{"long list", 9998, 10000, "││││┃"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := []string{"例 ×", "type", "", "例 ↶", "type"}
			wantRows := []string{"例 ×", "type", "    ", "例 ↶", "type"}
			drawScrollbar(rows, 4, tc.top, 2, tc.total)
			for i, glyph := range []rune(tc.want) {
				if line := ansi.Strip(rows[i]); line != wantRows[i]+string(glyph) || ansi.StringWidth(line) != 5 {
					t.Fatalf("row %d = %q, want %q and width 5", i, line, wantRows[i]+string(glyph))
				}
			}
		})
	}
}

func TestIncrementalRuleScrollbarOnlyPaintsOverflow(t *testing.T) {
	for _, total := range []int{0, 1, 2} {
		before := []string{"x", ""}
		rows := slices.Clone(before)
		drawScrollbar(rows, 1, 0, 2, total)
		if !slices.Equal(rows, before) {
			t.Fatalf("total %d: list fits, got %q", total, rows)
		}
	}
	rows := []string{"x", "y"}
	drawScrollbar(rows, 1, 1, 1, 2)
	if got := ansi.Strip(strings.Join(rows, "\n")); got != "x│\ny┃" {
		t.Fatalf("narrow list: got %q", got)
	}
}
