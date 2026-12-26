package widget

import (
	"cmp"
	"errors"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	MaxInputWidth = 60
)

// InputOptions describes the presentation around a Bubbles editor. The
// caller retains editing, validation and submission; the field owns its cell
// geometry, frame, optional clear action and trailing search controls.
type InputOptions struct {
	ID, ClearID, Surface       string
	Icons                      Icons
	ClearGlyph                 string // Basic symbol, defaults to IconClear.
	Width                      int
	Focused, Hovered, Invalid  bool
	Disabled                   bool
	TrailingActiveWhenDisabled bool // A read-only editor can still offer cancellation.
	Compact                    bool
	Rounded                    bool // Use a single-line capsule when Compact is enabled.
	FieldFace, Plain           bool // Single filled row for the overview installation form.
	ClearFocused, ClearHovered bool
	Trailing                   layout.Block
}

func fieldUnderline(line, edge string) string {
	open := ansi.NewStyle().Underline(true).UnderlineColor(lipgloss.Color(edge)).String()
	return open + theme.RestoreAfterReset(line, open) + ansi.ResetStyle
}

// Bubbles reserves another cell outside Width for its cursor. Keep this cell
// even with a real terminal cursor, so resizing and wide text share one viewport.
func ResizeInput(input *textinput.Model, width int) {
	width = max(1, width)
	position := input.Position()
	if input.Width() != width {
		input.SetWidth(width)
		input.CursorEnd()
	}
	input.SetCursor(position)
}

func PrepareInput(input textinput.Model, textWidth int, surface string, invalid bool) textinput.Model {
	input.Prompt = ""
	ResizeInput(&input, textWidth)
	StyleInput(&input, surface, invalid)
	input.SetVirtualCursor(false)
	styles := input.Styles()
	styles.Cursor.Shape = tea.CursorBar
	input.SetStyles(styles)
	return input
}

func inputFieldClearWidth(width int, clear bool) int {
	if clear && width >= 12 {
		return 2
	}
	return 0
}

func inputFieldInlineTrailing(width, trailingWidth int, clear bool) bool {
	// Retain at least eight text cells before placing controls on the text row.
	return trailingWidth > 0 && width >= 4+1+8+inputFieldClearWidth(width, clear)+inputFieldSeparatorWidth(width, clear)+trailingWidth
}

func inputFieldSeparatorWidth(width int, clear bool) int {
	if inputFieldClearWidth(width, clear) > 0 {
		return 2
	}
	return 0
}

func InputTextWidth(width, trailingWidth int, clear bool) int {
	available := width - 5 - inputFieldClearWidth(width, clear)
	if inputFieldInlineTrailing(width, trailingWidth, clear) {
		available -= trailingWidth + inputFieldSeparatorWidth(width, clear)
	}
	return max(1, available)
}

// InputRows returns the height of a field with a clear action and optional trailing controls.
func InputRows(width, trailingWidth int) int {
	if trailingWidth > 0 && !inputFieldInlineTrailing(width, trailingWidth, true) {
		return 4
	}
	return 3
}

// InputBorder gives single-line and multiline fields the same visual priority.
func InputBorder(focused, hovered, invalid bool) string {
	switch {
	case invalid:
		return theme.Error
	case focused:
		return theme.Accent
	case hovered:
		return theme.Foreground
	default:
		return theme.Border
	}
}

func Input(input textinput.Model, o InputOptions) layout.Block {
	width, surface := max(1, o.Width), o.Surface
	if surface == "" {
		surface = theme.Background
		if o.FieldFace {
			surface = theme.FilledFieldSurface(o.Hovered, o.Disabled)
		}
	}
	trailing := ""
	if len(o.Trailing.Lines) > 0 {
		trailing = o.Trailing.Lines[0]
	}
	trailingWidth := ansi.StringWidth(trailing)
	inline := inputFieldInlineTrailing(width, trailingWidth, o.ClearID != "")
	textWidth := InputTextWidth(width, trailingWidth, o.ClearID != "")
	input = PrepareInput(input, textWidth, surface, o.Invalid)
	value := theme.Render(layout.Pad(strings.ReplaceAll(input.View(), "\x00", ""), textWidth+1), theme.Foreground, surface, false)
	content := value
	var targets []layout.Region
	clearWidth := inputFieldClearWidth(width, o.ClearID != "")

	if clearWidth > 0 {
		clear := strings.Repeat(" ", clearWidth)
		if input.Value() != "" && !o.Disabled {
			glyph := o.Icons.Glyph(cmp.Or(o.ClearGlyph, IconClear))
			label, color := " "+glyph, theme.Muted
			if o.ClearFocused {
				label, color = IconFocus+glyph, theme.Focus
			} else if o.ClearHovered {
				color = theme.Accent
			}
			clear = theme.Render(label, color, surface, false)
			hit := layout.Region{ID: o.ClearID, X: 2 + ansi.StringWidth(content), Y: 1, W: clearWidth, H: 1}
			if o.Icons == NerdIcons {
				// Start at the glyph instead of the focus marker. The frame
				// inset or inline separator already provides a blank after it.
				hit.X++
			}
			hit = hit.WithTooltip("navigation.controls.clear")
			hit.Tooltip.Owner = o.ID
			targets = append(targets, hit)
		}
		content += clear
	}
	if inline {
		if clearWidth > 0 {
			separator := "  "
			if input.Value() != "" && !o.Disabled {
				separator = " │"
			}
			content += theme.Render(separator, theme.Divider, surface, false)
		}
		x := 2 + ansi.StringWidth(content)
		content += trailing
		if !o.Disabled || o.TrailingActiveWhenDisabled {
			for _, target := range o.Trailing.Targets {
				target.X += x
				target.Y++
				targets = append(targets, target)
			}
		}
	}
	edge := InputBorder(o.Focused || input.Focused() || o.ClearFocused, o.Hovered && !o.Disabled, o.Invalid)
	b := layout.Block{Targets: targets}
	if width < 5 {
		b.Lines = []string{"", layout.Crop(value, width), ""}
	} else {
		b.Lines = InputFrame([]string{content}, width, edge, surface)
	}
	rows := 3
	if o.Compact || o.FieldFace {
		rows = 1
		b.Lines = b.Lines[1:2]
		if o.Rounded && !o.FieldFace && width >= 6 {
			// Keep the same one-cell inset as the rectangular frame. The
			// Powerline halves provide a compact rounded edge without adding
			// rows or changing the editor and clear hit geometry.
			inside := layout.Pad(" "+content, width-2)
			b.Lines[0] = capsuleLeft(surface, theme.ModalBackground) + theme.Render(inside, theme.Foreground, surface, false) + capsuleRight(surface, theme.ModalBackground)
		}
		if o.FieldFace {
			left, right := "  ", "  "
			if o.Plain {
				left, right = "[ ", " ]"
			}
			if !o.Disabled && o.Focused {
				marker := theme.Render(IconFocus, theme.Focus, surface, false)
				if o.Plain {
					left = "[" + marker
				} else {
					left = marker + " "
				}
			}
			line := theme.Render(layout.Crop(left+layout.Pad(content, width-4)+right, width), theme.Foreground, surface, false)
			if o.Invalid && !o.Plain {
				line = fieldUnderline(line, edge)
			}
			b.Lines[0] = line
		}
		for i := range b.Targets {
			b.Targets[i].Y--
		}
	}
	if o.ID != "" {
		hit := layout.Region{ID: o.ID, W: width, H: rows}
		if width >= 5 {
			hit.InputWidth = textWidth
		}
		// Inner controls precede the full frame, so clicking them cannot begin
		// editing or clear text through the outer field's hit region.
		b.Targets = append(b.Targets, hit)
	}
	if trailingWidth > 0 && !inline {
		x := max(0, width-trailingWidth)
		b.Lines = append(b.Lines, theme.Render(layout.Pad(strings.Repeat(" ", x)+trailing, width), theme.Foreground, surface, false))
		if !o.Disabled || o.TrailingActiveWhenDisabled {
			for _, target := range o.Trailing.Targets {
				target.X += x
				target.Y += rows
				if clipped, ok := layout.Clip(target, 0, rows, width, 1); ok {
					b.Targets = append(b.Targets, clipped)
				}
			}
		}
	}
	return b
}

// Join complete controls so each editor, clear action and cursor keeps the
// same horizontal offset as its frame.
func Join(gap int, fields ...layout.Block) layout.Block {
	var row layout.Block
	var parts []string
	x := 0
	for i, field := range fields {
		if i > 0 {
			parts = append(parts, strings.Repeat(" ", gap))
			x += gap
		}
		for _, hit := range field.Targets {
			hit.X += x
			row.Targets = append(row.Targets, hit)
		}
		s := strings.Join(field.Lines, "\n")
		parts = append(parts, s)
		x += lipgloss.Width(s)
	}
	row.Lines = strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, parts...), "\n")
	return row
}

// ModalTextarea paints a multiline field. Omit the frame when only one
// or two rows fit. The caller owns focus, selection and input validation.
func ModalTextarea(v *textarea.Model, width, height int, edge string) []string {
	base := lipgloss.NewStyle().Foreground(lipgloss.Color(theme.Foreground)).Background(lipgloss.Color(theme.ModalBackground))
	state := textarea.StyleState{Base: base, Text: base, CursorLine: base, Placeholder: base.Foreground(lipgloss.Color(theme.Muted))}
	v.SetStyles(textarea.Styles{Focused: state, Blurred: state, Cursor: textarea.CursorStyle{Color: lipgloss.Color(theme.Focus)}})
	border := 0
	if height >= 3 {
		border = 2
	}
	v.SetWidth(width - 2*border)
	v.SetHeight(height - border)
	lines := strings.Split(v.View(), "\n")
	if border != 0 {
		lines = InputFrame(lines, width, edge, theme.ModalBackground)
	}
	return lines[:min(len(lines), height)]
}

// NewTextarea creates a multiline editor and reports incomplete loads in Err.
func NewTextarea(value, placeholder string, height int) *textarea.Model {
	v := textarea.New()
	v.ShowLineNumbers, v.Prompt, v.MaxHeight, v.MaxWidth = false, "", 0, 0
	v.CharLimit = 0
	v.EndOfBufferCharacter, v.Placeholder = ' ', placeholder
	v.SetHeight(height)
	v.SetValue(value)
	if v.Value() != value {
		v.Err = errors.New("textarea could not load the full list")
	}
	v.SetVirtualCursor(true)
	return &v
}

// UpdateText detaches the previous frame before editing an input in place.
func UpdateText(input *textinput.Model, msg tea.Msg) (bool, tea.Cmd) {
	before := input.Value()
	// Bubbles can edit the rune slice in place. Detach it from the previous
	// frame before changing text, without rebuilding the editor or its cursor.
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg:
		if input.Focused() && before != "" {
			input.SetValue(before)
		}
	}
	next, cmd := input.Update(msg)
	*input = next
	return before != input.Value(), cmd
}
