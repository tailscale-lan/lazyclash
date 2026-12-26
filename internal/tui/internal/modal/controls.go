package modal

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// A two-button confirmation shows the entire warning and both actions or
// neither action. The caller owns the fallback notice and the operation.
func Confirmation(width, height int, title string, details []string, cancel, confirm widget.ButtonSpec) layout.Block {
	inner := width - 2*widget.DialogPadding
	if inner < max(cancel.Width(), confirm.Width()) {
		return layout.Block{}
	}
	b := layout.Block{Lines: strings.Split(layout.Wrap(title, inner), "\n")}
	b.Blank()
	for _, detail := range details {
		b.Lines = append(b.Lines, strings.Split(layout.Wrap(detail, inner), "\n")...)
	}
	b.Blank()
	b.Append(widget.FooterButtons(inner, cancel, confirm))
	if len(b.Lines)+2 > height {
		return layout.Block{}
	}
	return b
}

// With two actions, forward and reverse traversal have the same next stop.
// Unknown focus and hidden actions always lead back to the safe exit.
func NextConfirmationFocus(current, cancel, confirm string, visible bool) string {
	if current == cancel && visible {
		return confirm
	}
	return cancel
}

// Keep short constraints visible during editing. If the label and rule do
// not fit together, the caller places the rule below its own input.
func FieldRule(label, rule string, width int) (string, string) {
	rule = theme.Render(rule, theme.Muted, theme.ModalBackground, false)
	left := width - ansi.StringWidth(rule)
	if ansi.StringWidth(label)+2 <= left {
		return layout.Pad(label, left) + rule, ""
	}
	return label, rule
}

func Feedback(message, color string, width, height int) []string {
	if message == "" || height <= 0 {
		return nil
	}
	lines := strings.Split(layout.Wrap(message, width), "\n")
	if len(lines) > height {
		lines = lines[:height]
		lines[height-1] = layout.Crop(lines[height-1]+"…", width)
	}
	for i, line := range lines {
		lines[i] = theme.Render(line, color, theme.ModalBackground, false)
	}
	return lines
}

func Title(title string, width int) layout.Block {
	heading := lipgloss.NewStyle().Bold(true).Render(layout.Crop(title, width))
	return layout.Block{Lines: []string{theme.Render(heading, theme.PageTitleForeground, theme.ModalBackground, false)}}
}

func Header(s widget.Surface, title, phase string, inset int) {
	inner := s.Bounds.W - 2*inset
	s.Put(inset, 1, theme.Render(lipgloss.NewStyle().Bold(true).Render(layout.Crop(title, inner)), theme.PageTitleForeground, theme.ModalBackground, false))
	if phase != "" && ansi.StringWidth(title)+2+ansi.StringWidth(phase) <= inner {
		s.Put(s.Bounds.W-inset-ansi.StringWidth(phase), 1, theme.Render(phase, theme.Muted, theme.ModalBackground, false))
	}
	s.Divider(2)
}
