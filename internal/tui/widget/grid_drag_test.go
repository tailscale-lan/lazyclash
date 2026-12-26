package widget

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestPaintGridDropArrowIconsUsesNerdDirectionalGlyphs(t *testing.T) {
	for _, tc := range []struct {
		direction, icon string
	}{
		{"→", IconEnter},
		{"←", IconBack},
		{"↑", IconScrollUp},
		{"↓", IconScrollDown},
	} {
		block := layout.Block{Lines: []string{strings.Repeat(" ", 20), strings.Repeat(" ", 20), strings.Repeat(" ", 20), strings.Repeat(" ", 20)}}
		PaintGridDropArrowIcons(&block, 20, layout.Region{X: 5, Y: 1, W: 6, H: 2}, "drop", tc.direction, "", false, NerdIcons)
		if !strings.Contains(ansi.Strip(strings.Join(block.Lines, "\n")), NerdIcons.Glyph(tc.icon)) {
			t.Fatalf("direction %q omitted Nerd glyph %q\n%s", tc.direction, NerdIcons.Glyph(tc.icon), strings.Join(block.Lines, "\n"))
		}
	}
}
