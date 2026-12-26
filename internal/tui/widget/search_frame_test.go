package widget

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestSearchFrameKeepsCountOutsideAcrossWidths(t *testing.T) {
	input := NewSearchInput("搜索", 120, theme.Background)
	input.SetValue("中文")
	for w := 1; w <= 80; w++ {
		render := func(state ControlState) layout.Block {
			options := MatchOptions{Regex: true}
			buttons := options.Buttons(state, "test")
			bar := SearchBar{CountWidth: 5}
			fieldWidth, _ := bar.SearchGeometry(w)
			field := state.SearchField(input, "test", "test.clear", fieldWidth, buttons, false)
			return bar.Render(field, w, "1 / 3")
		}
		normal := render(ControlState{})
		styled := render(ControlState{Focus: "test"})
		if !slices.Equal(normal.Targets, styled.Targets) || len(normal.Lines) != len(styled.Lines) {
			t.Fatalf("other controls changed search geometry at width %d", w)
		}
		for i, row := range styled.Lines {
			line := ansi.Strip(row)
			if ansi.StringWidth(line) > w || line != ansi.Strip(normal.Lines[i]) {
				t.Fatalf("unstable search layout at width %d: %q", w, line)
			}
		}
		if w >= 5 {
			top, middle, bottom := ansi.Strip(styled.Lines[0]), ansi.Strip(styled.Lines[1]), ansi.Strip(styled.Lines[2])
			right := ansi.StringWidth(top) - 1
			if !strings.HasPrefix(top, "╭") || !strings.HasSuffix(top, "╮") ||
				!strings.HasPrefix(bottom, "╰") || !strings.HasSuffix(bottom, "╯") ||
				!strings.HasPrefix(middle, "│ ") || ansi.Cut(middle, right, right+1) != "│" {
				t.Fatalf("incomplete search frame at width %d: %q", w, middle)
			}
			if w >= 40 && !strings.HasSuffix(middle, "Aa ab .* │  1 / 3") {
				t.Fatalf("matching options or count crossed the border: %q", middle)
			}
		}
	}
}
