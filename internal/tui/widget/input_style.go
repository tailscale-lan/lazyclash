package widget

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// StyleInput replaces Bubbles' independent default palette, including its
// placeholder, suggestion and cursor styles. Input geometry stays unchanged.
func StyleInput(input *textinput.Model, background string, invalid bool) {
	style := func(fg string) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(fg)).Background(lipgloss.Color(background))
	}
	s := textinput.Styles{}
	s.Blurred = textinput.StyleState{Text: style(theme.Foreground), Placeholder: style(theme.Muted), Suggestion: style(theme.Muted), Prompt: style(theme.Muted)}
	s.Focused = s.Blurred
	s.Focused.Prompt = style(theme.Focus)
	if invalid {
		s.Focused.Prompt, s.Blurred.Prompt = style(theme.Error), style(theme.Error)
	}
	s.Cursor = textinput.CursorStyle{Color: lipgloss.Color(theme.Focus), Blink: true}
	input.SetStyles(s)
}

func InputFrame(lines []string, width int, edge, surface string) []string {
	if width < 4 {
		var out []string
		for _, line := range lines {
			out = append(out, layout.Crop(line, width))
		}
		return out
	}
	rows := []string{theme.Render("╭"+strings.Repeat("─", width-2)+"╮", edge, surface, false)}
	for _, line := range lines {
		rows = append(rows, theme.Render("│ "+layout.Pad(line, width-4)+" │", edge, surface, false))
	}
	return append(rows, theme.Render("╰"+strings.Repeat("─", width-2)+"╯", edge, surface, false))
}

// NewTextInput creates a single-line address or version editor whose cursor
// is positioned by the terminal program.
func NewTextInput(placeholder string) textinput.Model {
	v := textinput.New()
	v.SetVirtualCursor(false)
	v.CharLimit = 8192
	StyleInput(&v, theme.InputBackground, false)
	v.Placeholder = placeholder
	return v
}
