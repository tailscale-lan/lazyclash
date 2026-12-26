package widget

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Empty states share placement, text wrapping and action geometry, while each
// page remains responsible for choosing the state from its own data source.
// Bubbles has no empty-state component; existing inputs and viewports retain
// ownership of editing and scrolling around this small view.
type EmptyStateOptions struct {
	Title, Detail, ActionID, ActionLabel, Surface string
	ActionKind                                    ButtonKind
	Error, Disabled, InlineAction                 bool
}

func EmptyState(width, height int, o EmptyStateOptions, actionOptions ButtonOptions) layout.Block {
	if width <= 0 || height <= 0 {
		return layout.Block{}
	}
	if o.Surface == "" {
		o.Surface = theme.Background
	}
	textWidth := min(60, width)
	color := theme.Foreground
	if o.Error {
		color = theme.Error
	}
	var b layout.Block
	for _, line := range strings.Split(layout.Wrap(layout.Clean(strings.ReplaceAll(o.Title, "\n", " ")), textWidth), "\n") {
		b.Lines = append(b.Lines, theme.Render(line, color, o.Surface, false))
	}
	hasAction := o.ActionID != "" && o.ActionLabel != ""
	actionRows := 0
	var action layout.Region
	var button string
	if hasAction {
		options := actionOptions
		options.Surface = o.Surface
		options.Kind = o.ActionKind
		options.Dim, options.Disabled = false, o.Disabled || options.Disabled
		label := layout.Clean(o.ActionLabel)
		if width >= 5 {
			label = layout.Crop(label, width-4)
		}
		room := width
		if o.InlineAction && len(b.Lines) == 1 {
			room -= ansi.StringWidth(b.Lines[0]) + 1
		}
		button = layout.Crop(ButtonWithin(room, label, options), width)
		action = layout.Region{W: ansi.StringWidth(button), H: 1}
		if !options.Disabled {
			action.ID = o.ActionID
		}
		if o.InlineAction && len(b.Lines) == 1 && ansi.StringWidth(b.Lines[0])+1+action.W <= width {
			action.X = ansi.StringWidth(b.Lines[0]) + 1
			b.Lines[0] += " " + button
		} else {
			actionRows = 1
		}
	}
	// Keep the title and recovery action visible even in a short viewport.
	b.Lines = b.Lines[:min(len(b.Lines), max(0, height-actionRows))]
	if o.Detail != "" {
		detail := strings.Split(layout.Wrap(layout.Clean(strings.ReplaceAll(o.Detail, "\n", " ")), textWidth), "\n")
		space := height - len(b.Lines) - actionRows
		if space > 0 {
			for _, line := range detail[:min(len(detail), min(3, space))] {
				b.Lines = append(b.Lines, theme.Render(line, theme.Muted, o.Surface, false))
			}
		}
	}
	if actionRows > 0 {
		if len(b.Lines)+2 <= height {
			b.Blank()
		}
		action.Y = len(b.Lines)
		b.Lines = append(b.Lines, button)
	}
	if action.ID != "" {
		b.Targets = append(b.Targets, action)
	}
	b = layout.Center(b, width, height)
	for i, line := range b.Lines {
		b.Lines[i] = theme.Render(line, theme.Foreground, o.Surface, false)
	}
	return b
}
