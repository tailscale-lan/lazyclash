package widget

import (
	"cmp"
	"strconv"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func NewSearchInput(placeholder string, limit int, surface string) textinput.Model {
	input := textinput.New()
	input.SetVirtualCursor(false)
	input.CharLimit = limit
	input.Placeholder = placeholder
	StyleInput(&input, surface, false)
	return input
}

func SearchInputWidth(width int) int {
	return InputTextWidth(min(MaxInputWidth, width), 0, true)
}

// Reserve the widest filtered count so typing does not move the frame.
func SearchCountWidth(total int) int {
	return 2*len(strconv.Itoa(total)) + 3
}

func SearchCountFieldWidth(width, total int) int {
	countWidth := SearchCountWidth(total)
	if width-countWidth-2 >= 12 {
		width -= countWidth + 2
	}
	return min(MaxInputWidth, max(1, width))
}

func AppendSearchCount(b *layout.Block, width, fieldWidth int, count, surface string) bool {
	if count == "" || len(b.Lines) == 0 || fieldWidth+2+ansi.StringWidth(count) > width {
		return false
	}
	row := min(1, len(b.Lines)-1)
	b.Lines[row] += theme.Render("  "+count, theme.Muted, surface, false)
	return true
}

func SearchControlWidth(controls layout.Block) int {
	if len(controls.Lines) == 0 {
		return 0
	}
	return ansi.StringWidth(controls.Lines[0])
}

type ControlState struct {
	Icons                Icons
	PointerFocus         PointerFocus
	Focus, Hover         string
	Surface              string
	Plain, Dim, Disabled bool
}

func (s ControlState) KeyboardFocus() string { return s.PointerFocus.Keyboard(s.Focus) }

func (s ControlState) Button(id string) ButtonOptions {
	return ButtonOptions{Surface: cmp.Or(s.Surface, theme.Background), Focused: s.KeyboardFocus() == id, Hovered: s.Hover == id, Plain: s.Plain, Dim: s.Dim}
}

// InputExit returns the Tab direction or zero for Enter and Escape.
// The editor decides which of those keys commits its draft.
func InputExit(key tea.KeyPressMsg) (step int, done bool) {
	switch key.String() {
	case "enter", "esc":
		return 0, true
	case "tab":
		return 1, true
	case "shift+tab":
		return -1, true
	}
	return 0, false
}

func (s ControlState) SearchField(input textinput.Model, id, clearID string, width int, trailing layout.Block, invalid bool) layout.Block {
	return Input(input, InputOptions{
		ID: id, ClearID: clearID, Icons: s.Icons, Surface: cmp.Or(s.Surface, theme.Background), Width: min(MaxInputWidth, max(1, width)),
		Focused: s.Focus == id, Hovered: s.Hover == id, Invalid: invalid, Disabled: s.Disabled,
		ClearFocused: s.KeyboardFocus() == clearID, ClearHovered: s.Hover == clearID, Trailing: trailing,
	})
}

const (
	caseLabel  = "Aa"
	wordLabel  = "ab"
	regexLabel = ".*"

	// Each fixed ASCII label has one leading cell for status or focus.
	MatchControlsWidth = len(" " + caseLabel + " " + wordLabel + " " + regexLabel)
)

func (options MatchOptions) Buttons(state ControlState, prefix string) layout.Block {
	var b layout.Block
	line, x := "", 0
	for _, item := range []struct {
		id, label, help string
		selected        bool
	}{
		{prefix + ".case", caseLabel, "tooltip.matchCase", options.CaseSensitive},
		{prefix + ".word", wordLabel, "tooltip.wholeWord", options.WholeWord},
		{prefix + ".regex", regexLabel, "tooltip.regex", options.Regex},
	} {
		o := state.Button(item.id)
		o.Disabled = state.Disabled
		o.Selected = item.selected
		line += renderSearchToggle(item.label, o)
		if !o.Disabled {
			width := 1 + len(item.label)
			hit := layout.Region{ID: item.id, X: x, W: width, H: 1}
			b.Targets = append(b.Targets, hit.WithTooltip(item.help))
			x += width
		}
	}
	b.Lines = []string{line}
	return b
}

// One status cell per toggle keeps adjacent labels one cell apart. Plain
// terminals combine selection and focus in that cell; color uses text emphasis.
// The whole-word icon is always underlined, including when the option is off.
func renderSearchToggle(label string, o ButtonOptions) string {
	foreground := theme.Muted
	if o.Selected || o.Hovered {
		foreground = theme.Accent
	}
	if o.Hovered && o.Selected {
		foreground = theme.ButtonAccentHoverForeground
	}
	if o.Disabled {
		foreground = theme.Disabled
	}
	marker := " "
	if o.Plain && o.Selected {
		marker = "*"
	}
	if o.Focused && !o.Disabled {
		marker = IconFocus
		if o.Plain && o.Selected {
			marker = "+"
		}
	}
	face := lipgloss.NewStyle().Bold(o.Selected).Underline(label == wordLabel).Render(label)
	surface := cmp.Or(o.Surface, theme.Background)
	return theme.Render(marker, theme.Focus, surface, o.Dim) + theme.Render(face, foreground, surface, o.Dim)
}

// CompactSearch opens the regular search editor from a one-line toolbar.
func (s ControlState) CompactSearch(id, label string) layout.Block {
	o := s.Button(id)
	o.Kind, o.Compact, o.Selectable, o.Disabled = ButtonText, true, true, s.Disabled
	if label == "/" {
		o.Kind = ButtonIcon
	}
	value := Button(label, o)
	b := layout.Block{Lines: []string{value}}
	if !s.Disabled {
		b.Targets = []layout.Region{{ID: id, W: ansi.StringWidth(value), H: 1}}
	}
	return b
}
