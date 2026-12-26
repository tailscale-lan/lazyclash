package widget

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// An oversized inset can reach the component during a resize. Include CJK,
// a combining mark and a count to exercise cropping at cell boundaries.
func TestTabsNarrowLayoutsKeepIndicatorsAndHitsInsideWidth(t *testing.T) {
	tabs := Tabs{
		Items:    []Tab{{ID: "a", Label: "端口API", Count: "12", CountWidth: 4}, {ID: "b", Label: "Café"}, {ID: "c", Label: "直连", Disabled: true}},
		Selected: "a", Focused: "b", Variant: LineTabs, Gap: 2,
	}
	for _, inset := range []int{-1, 0, 2, 8} {
		tabs.Inset = inset
		for width := 0; width <= 30; width++ {
			b := tabs.Layout(width)
			if width == 0 {
				if len(b.Lines) != 0 || len(b.Targets) != 0 {
					t.Fatal("zero-width bar retained rows or hits")
				}
				continue
			}
			for _, hit := range b.Targets {
				if clipped, ok := layout.Clip(hit, 0, 0, width, len(b.Lines)); !ok || clipped != hit {
					t.Fatalf("hit is outside the rendered tabs: %+v", hit)
				}
			}
			if len(b.Targets) != 2 || b.Targets[0].ID != "a" || b.Targets[1].ID != "b" {
				t.Fatalf("width=%d inset=%d: incorrect enabled targets: %+v", width, inset, b.Targets)
			}
			for _, line := range b.Lines {
				if got := ansi.StringWidth(line); got != width {
					t.Fatalf("width=%d inset=%d: rendered %d cells in %q", width, inset, got, ansi.Strip(line))
				}
			}
			a := b.Targets[0]
			rail := ansi.Strip(b.Lines[a.Y+1])
			if !strings.Contains(ansi.Cut(rail, a.X, a.X+a.W), tabUnderline) ||
				strings.Contains(ansi.Cut(rail, 0, a.X)+ansi.Cut(rail, a.X+a.W, width), tabUnderline) {
				t.Fatalf("width=%d inset=%d: rail %q misaligned with %+v", width, inset, rail, a)
			}
		}
	}
}
