package modal

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Rows holds the display settings shared by the controls in one dialog.
type Rows struct {
	Icons           widget.Icons
	Hover           string
	Plain, Inactive bool
	SwitchStyle     widget.SwitchOptions
	Position        func(string) *float64
}

func (r Rows) Surface(id, focus string) string {
	switch {
	case r.Plain || r.Inactive:
		return theme.ModalBackground
	case focus == id:
		return theme.ModalRowHighlight
	case r.Hover == id:
		return theme.ModalRowHover
	default:
		return theme.ModalBackground
	}
}

// Paint after scrolling so the half rows stay inside the viewport. The
// extra inset is decorative and never widens a switch or a tooltip target.
func (r Rows) PutBody(s widget.Surface, bounds layout.Region, lines []string, targets []layout.Region, focus string, offset int) {
	inset := min(1, max(0, bounds.X-1))
	pad := strings.Repeat(" ", inset)
	for i, line := range lines {
		lines[i] = pad + layout.Pad(line, bounds.W) + pad
	}
	var rows []widget.RowArea
	for _, hit := range targets {
		if !hit.ControlRow {
			continue
		}
		if surface := r.Surface(hit.ID, focus); surface != theme.ModalBackground {
			hit.Y -= offset
			hit.W = bounds.W + 2*inset
			for y := max(0, hit.Y); y < min(len(lines), hit.Y+hit.H); y++ {
				lines[y] = theme.Render(lines[y], theme.Foreground, surface, false)
			}
			rows = append(rows, widget.RowArea{Region: hit, Surface: surface})
		}
	}
	widget.ExtendHighlights(lines, rows, theme.ModalBackground)
	// Tall access editors have a free line below the header divider.
	if bounds.Y == 4 && offset == 0 && len(rows) > 0 && rows[0].Y == 0 {
		s.Put(bounds.X-inset, bounds.Y-1, widget.HalfRow(rows[0].W, theme.ModalBackground, rows[0].Surface, theme.ModalBackground))
	}
	for i, line := range lines {
		s.Put(bounds.X-inset, bounds.Y+i, line)
	}
}

// Keep the marker and action glyphs on the first line. All wrapped lines
// belong to the same choice, including the space to the right of the text.
func (r Rows) Choice(d *Document, id, label, focus, prefix, suffix string) {
	blocked := d.Disabled != nil && d.Disabled(id)
	focus = d.Pointer.Keyboard(focus)
	bg := r.Surface(id, focus)
	ink, icon, marker := theme.Foreground, theme.Muted, "  "
	if blocked {
		ink, icon, bg = theme.Disabled, theme.Disabled, theme.ModalBackground
		label += d.Locale.T("wizard.busy_suffix")
	} else {
		if focus == id {
			marker = theme.Render(widget.IconFocus+" ", theme.Focus, bg, false)
		}
		if focus == id || r.Hover == id {
			icon = theme.Accent
		}
	}
	left := marker + theme.Render(prefix, icon, bg, false)
	right := theme.Render(suffix, icon, bg, false)
	inset := ansi.StringWidth(left)
	width := d.Width - inset - ansi.StringWidth(right)
	y := len(d.Lines)
	for i, line := range strings.Split(layout.Wrap(label, width), "\n") {
		if i == 0 {
			line = left + layout.Pad(line, width) + right
		} else {
			line = strings.Repeat(" ", inset) + line
		}
		d.Lines = append(d.Lines, theme.Render(layout.Pad(line, d.Width), ink, bg, false))
	}
	if !blocked {
		d.controlRow(id, y)
	}
}

func (d *Document) controlRow(id string, y int) {
	d.Targets = append(d.Targets, layout.Region{ID: id, Y: y, W: d.Width, H: len(d.Lines) - y, ControlRow: true})
}

func (r Rows) Switch(id, label string, width int, control widget.Switch, focus string, tip layout.Tooltip) layout.Block {
	surface := theme.ModalBackground
	if control.Enabled() {
		surface = r.Surface(id, focus)
	}
	opts := r.SwitchStyle
	opts.Surface, opts.Focused = surface, focus == id
	if r.Position != nil {
		opts.Position = r.Position(id)
	}
	face := control.View(opts)
	faceWidth := ansi.StringWidth(face)
	var block layout.Block
	if tip.Text != "" {
		block = r.Icons.TooltipLabel(tip, label, surface, width, r.Hover, false, true)
	} else {
		block.Lines = strings.Split(layout.Wrap(label, width), "\n")
	}
	if len(block.Lines) > 1 || ansi.StringWidth(block.Lines[0])+1+faceWidth > width {
		block.Blank()
	}
	last := len(block.Lines) - 1
	block.Lines[last] = layout.Pad(block.Lines[last], width-faceWidth) + face
	color := theme.Foreground
	if !control.Enabled() {
		color = theme.Muted
	}
	for y, line := range block.Lines {
		block.Lines[y] = theme.Render(layout.Pad(line, width), color, surface, false)
	}
	if control.Enabled() {
		block.Targets = append(block.Targets, layout.Region{ID: id, W: width, H: len(block.Lines), Switch: true, ControlRow: true})
	}
	return block
}

// The title and summary form one action. Keep the arrow against the right
// edge even if the summary needs its own line.
func (r Rows) Disclosure(d *Document, id, title, summary string, expanded bool, focus string) {
	focus = d.Pointer.Keyboard(focus)
	surface := r.Surface(id, focus)
	arrow, color := r.Icons.Slot(widget.DisclosureIcon(expanded)), theme.Muted
	if expanded {
		color = theme.Accent
	}
	if focus == id {
		color = theme.Focus
	}
	if r.Plain {
		marker := " "
		if focus == id {
			marker = widget.IconFocus
		}
		title = marker + " " + title
	}
	y := len(d.Lines)
	remaining := d.Width - 1 - ansi.StringWidth(arrow)
	lines := strings.Split(layout.Wrap(title, remaining), "\n")
	summary = layout.Clean(summary)
	if summary != "" {
		if len(lines) == 1 && ansi.StringWidth(title)+2+ansi.StringWidth(summary) <= remaining {
			lines[0] = layout.Pair(title, theme.Render(summary, theme.Muted, surface, false), remaining)
		} else {
			for line := range strings.SplitSeq(layout.Wrap(summary, d.Width), "\n") {
				lines = append(lines, theme.Render(line, theme.Muted, surface, false))
			}
		}
	}
	lines[0] = layout.Pad(lines[0], remaining) + " " + theme.Render(arrow, color, surface, false)
	for _, line := range lines {
		d.Lines = append(d.Lines, theme.Render(layout.Pad(line, d.Width), theme.Foreground, surface, false))
	}
	d.controlRow(id, y)
}
