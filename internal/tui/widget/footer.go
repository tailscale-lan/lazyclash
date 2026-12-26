package widget

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func ModalFooterButton(id, label string, options ButtonOptions) ButtonSpec {
	options.Surface = theme.ModalBackground
	if options.Kind == ButtonSecondary {
		options.Kind = ButtonModalSecondary
	}
	return ButtonSpec{ID: id, Label: label, Options: options}
}

func (b ButtonSpec) gapBefore(index int) int {
	if index > 0 && b.Options.Compact {
		return 1 // A compact button only reserves the marker itself.
	}
	return 0
}

// FooterButtons renders buttons in reading order as a trailing row or column.
// Button faces and mouse targets use the same terminal-cell measurements.
func FooterButtons(width int, buttons ...ButtonSpec) layout.Block {
	var block layout.Block
	if width <= 0 || len(buttons) == 0 {
		return block
	}
	available := width
	for i, b := range buttons {
		available -= b.gapBefore(i)
	}
	buttons = FitButtons(available, buttons...)
	groupWidth, longest := 0, 0
	for i, b := range buttons {
		w := b.Width()
		groupWidth += b.gapBefore(i) + w
		longest = max(longest, w)
	}
	stacked := groupWidth > width
	if stacked {
		groupWidth = min(longest, width)
	}
	left := width - groupWidth
	x := left
	for i, b := range buttons {
		if i == 0 || stacked {
			x = left
			block.Lines = append(block.Lines, strings.Repeat(" ", x))
		} else if gap := b.gapBefore(i); gap > 0 {
			block.Lines[0] += strings.Repeat(" ", gap)
			x += gap
		}
		if stacked {
			b.Options.Width = max(0, groupWidth-b.frameWidth())
			b.Label = layout.Crop(b.Label, b.Options.Width)
		}
		value := layout.Crop(Button(b.Label, b.Options), width)
		w := ansi.StringWidth(value)
		y := len(block.Lines) - 1
		block.Lines[y] += value
		if b.ID != "" && !b.Options.Disabled && !b.Options.Busy {
			block.Targets = append(block.Targets, layout.Region{ID: b.ID, X: x, Y: y, W: w, H: 1})
		}
		x += w
	}
	return block
}
