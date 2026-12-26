package widget

import (
	"slices"

	"github.com/charmbracelet/x/ansi"
)

// ButtonSpec keeps an action and its measurement together until the row's
// available space is known. Width includes the focus gutter and face padding.
type ButtonSpec struct {
	ID, Label string
	Options   ButtonOptions
}

func (b ButtonSpec) frameWidth() int {
	return ansi.StringWidth(b.Options.FocusGutter()) + 2
}

func (b ButtonSpec) labelWidth() int {
	return max(ansi.StringWidth(b.Label), b.Options.Width)
}

func (b ButtonSpec) Width() int {
	return b.frameWidth() + b.labelWidth()
}

func (b ButtonSpec) canAlign() bool {
	o := b.Options
	return !o.Plain && !o.Kind.flat() && !o.Selectable && !o.AlignLeft
}

// FitButtons centers short actions like Save and Cancel in equal-width faces
// when the row has room. Button always supplies one padding cell per side.
func FitButtons(available int, buttons ...ButtonSpec) []ButtonSpec {
	const maxShort = 6
	short, shortCount, shortTotal := 4, 0, 0
	used := 0
	for _, b := range buttons {
		w := b.labelWidth()
		used += b.frameWidth() + w
		if w <= maxShort && b.canAlign() {
			short = max(short, w)
			shortCount++
			shortTotal += w
		}
	}
	align := short*shortCount - shortTotal
	if align == 0 || used+align > available {
		return buttons
	}
	fitted := slices.Clone(buttons)
	for i, b := range fitted {
		if b.canAlign() && b.labelWidth() < short {
			fitted[i].Options.Width = short
		}
	}
	return fitted
}

// ButtonWithin gives a single action the same spacing as a button row.
// As with Button, its caller decides how to handle a label that cannot fit.
func ButtonWithin(available int, label string, o ButtonOptions) string {
	b := FitButtons(available, ButtonSpec{Label: label, Options: o})[0]
	return Button(b.Label, b.Options)
}
