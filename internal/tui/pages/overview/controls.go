package overview

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type overviewControlButton struct {
	id, label string
	enabled   bool
}

func overviewTextBlock(lines []string, width int) layout.Block {
	var b layout.Block
	for _, line := range lines {
		b.Lines = append(b.Lines, strings.Split(layout.Wrap(line, max(1, width)), "\n")...)
	}
	return b
}

func overviewButton(o View, button overviewControlButton, kind widget.ButtonKind) string {
	options := o.buttonOptions(button.id, kind, theme.Panel)
	options.Disabled = !button.enabled
	options.Compact = kind == widget.ButtonIcon
	return widget.Button(button.label, options)
}

const headingLinkSpace = 3 // Chevron with one clickable cell on either side.

func overviewLinkHeading(o View, width int, title, detail, id string) layout.Block {
	label := overviewHeading(o, title) + detail
	if id == "" {
		return overviewTextBlock([]string{label}, width)
	}
	hit := layout.Region{ID: id, W: min(headingLinkSpace, width), H: 1}
	hit.X = width - hit.W
	focused, hovered := o.PointerFocus.Keyboard(o.Focus) == id, o.Hover == id
	arrow := o.Icons.CardLink((o.Monochrome || o.PlainButtons) && (focused || hovered))
	color := theme.Accent
	if focused {
		color = theme.Focus
		arrow = lipgloss.NewStyle().Underline(true).Render(arrow)
	} else if hovered {
		color = theme.ButtonAccentHoverForeground
	}
	if hit.W == headingLinkSpace {
		arrow = " " + arrow
	}
	line := layout.Pad(label, hit.X) + theme.Render(layout.Pad(arrow, hit.W), color, theme.Panel, o.Dim)
	return layout.Block{Lines: []string{line}, Targets: []layout.Region{hit}}
}

func overviewLabelSlot(o View, width int, label, face, id string) layout.Block {
	width = max(1, width)
	value := layout.Crop(face, width)
	buttonWidth := ansi.StringWidth(value)
	b := overviewTextBlock([]string{label}, width)
	x, y := width-buttonWidth, len(b.Lines)
	if gap := width - ansi.StringWidth(label) - buttonWidth; gap >= 2 {
		y = 0
		b.Lines[0] = label + theme.Render(strings.Repeat(" ", gap), theme.Foreground, theme.Panel, o.Dim) + value
	} else {
		b.Lines = append(b.Lines, strings.Repeat(" ", x)+value)
	}
	if id != "" && buttonWidth > 0 {
		b.Targets = append(b.Targets, layout.Region{ID: id, X: x, Y: y, W: buttonWidth, H: 1})
	}
	return b
}

func overviewInnerWidth(width int) int {
	if width < 4 {
		return max(1, width)
	}
	return max(1, width-4)
}

func (o View) overviewPairedBodyHeight(heading layout.Block) int {
	return max(0, o.overviewCardHeight-len(heading.Lines)-3)
}

func overviewHeading(o View, title string) string {
	return theme.Render(lipgloss.NewStyle().Bold(true).Render(title), theme.Foreground, theme.Panel, o.Dim)
}

// Match overviewLabelSlot's two-cell gap. A heading may use the full line
// only when the trailing controls already need their own row.
func overviewActionTitle(o View, width int, icon widget.CardIcon, title, right string) string {
	if room := width - ansi.StringWidth(right) - 2; ansi.StringWidth(title) <= room {
		width = room
	}
	return overviewHeading(o, o.Icons.CardTitle(icon, title, width))
}

func overviewEmptyPanel(o View, width int, heading, notice layout.Block, minBodyHeight int) cardBlock {
	body := layout.Center(notice, overviewInnerWidth(width), max(len(notice.Lines), minBodyHeight))
	card := overviewPanel(o, width, heading, body, nil)
	card.emptyBodyY = len(card.Lines) - len(body.Lines) - 1
	return card
}

func overviewPanel(o View, width int, heading, content layout.Block, footer *layout.Block, rows ...widget.RowArea) cardBlock {
	b := cardBlock{Block: heading}
	left, top := 2, 1
	if width < 4 {
		left, top = 0, 0
	}
	if !o.compactSummary {
		b.Blank()
	}
	bodyY := top + len(b.Lines)
	b.Append(content)
	if footer != nil {
		b.footerY = top + len(b.Lines)
		b.Append(*footer)
	}
	b.Lines = overviewSurface(b.Lines, width, len(b.Lines)+2, o)
	b.highlightBodyRows(o, width, bodyY, content, rows)
	visible := b.Targets[:0]
	for _, target := range b.Targets {
		target.X += left
		target.Y += top
		if target, ok := layout.Clip(target, 0, 0, width, len(b.Lines)); ok {
			visible = append(visible, target)
		}
	}
	b.Targets = visible
	return b
}

func (card *cardBlock) highlightBodyRows(o View, width, top int, body layout.Block, rows []widget.RowArea) {
	if len(rows) == 0 || width < 5 || o.PlainButtons || o.Monochrome || o.Dim {
		return
	}
	for i := range rows {
		row := &rows[i]
		row.Y += top
		row.W = width
		for y := row.Y; y < row.Y+row.H; y++ {
			card.Lines[y] = theme.Render("  "+body.Lines[y-top]+"  ", theme.Foreground, row.Surface, false)
		}
	}
	widget.ExtendHighlights(card.Lines, rows, theme.Panel)
}

// Place a face and its per-line hit regions together. Very narrow cards wrap the label
// independently of the two-cell focus marker, so tabbing never reflows a row.
func appendControl(b *layout.Block, face, id string, width int) {
	lines := []string{face}
	if cells := ansi.StringWidth(face); cells > width {
		gutter := min(2, max(0, width-2))
		marker := ansi.Cut(face, 2-gutter, 2)
		lines = overviewTextBlock([]string{ansi.Cut(face, 2, cells)}, width-gutter).Lines
		for i, line := range lines {
			lines[i] = marker + line
			marker = strings.Repeat(" ", gutter)
		}
	}
	for _, line := range lines {
		if cells := ansi.StringWidth(line); id != "" && cells > 0 {
			b.Targets = append(b.Targets, layout.Region{ID: id, Y: len(b.Lines), W: cells, H: 1})
		}
		b.Lines = append(b.Lines, line)
	}
}

func (o View) Switch(id string) (widget.Switch, bool) {
	switch id {
	case "core.toggle":
		control, _ := o.coreStatus()
		return control.Toggle, true
	case "system.toggle":
		return o.network().DesktopStatus().Toggle, true
	case "terminal.toggle":
		return o.network().TerminalStatus().Toggle, true
	case "tun.toggle":
		return o.network().TUNStatus().Toggle, true
	default:
		return widget.Switch{}, false
	}
}

func (o View) switchOptions(id, surface string) widget.SwitchOptions {
	var position *float64
	if o.SwitchPosition != nil {
		position = o.SwitchPosition(id)
	}
	return widget.SwitchOptions{
		Surface: surface, Focused: o.Focus == id, Hovered: o.Hover == id && o.OpenSelect == "", Dim: o.Dim,
		Capsule: o.Shape == widget.ShapeCapsule, Plain: o.PlainSwitches || o.PlainButtons, Position: position,
	}
}
