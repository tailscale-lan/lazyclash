package widget

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type Segment struct {
	ID, Label, Count string
	Disabled         bool
}

// SegmentedSize controls space around segment labels. Optional padding
// never increases the number of rows or shortens a label.
type SegmentedSize uint8

const (
	SegmentedAuto        SegmentedSize = iota // Pad when the whole group fits on one row.
	SegmentedCompact                          // Keep only the cells for the two ends.
	SegmentedComfortable                      // Also pad wrapped rows if their breaks stay the same.
)

// Segmented displays one page-owned selection. Moving keyboard focus
// never changes that selection. Each hit region covers the whole segment.
type Segmented struct {
	Size                       SegmentedSize
	Reserve                    int // Keep these cells for neighbours before adding optional padding.
	Shape                      Shape
	Surface                    string
	Items                      []Segment
	MinCountWidth              int // reserve live digits without moving adjacent controls
	Selected, Focused, Hovered string
	PointerFocus               PointerFocus
	Disabled, Plain, Dim       bool
}

func (s Segmented) index(id string) int {
	return slices.IndexFunc(s.Items, func(item Segment) bool { return item.ID == id })
}

func (s Segmented) Contains(id string) bool { return s.index(id) >= 0 }

func (s Segmented) Enabled(id string) bool {
	i := s.index(id)
	return !s.Disabled && i >= 0 && !s.Items[i].Disabled
}

func (s Segmented) NextFocus(step int) string {
	i := s.index(s.Focused)
	if i < 0 || s.Disabled {
		return ""
	}
	for range s.Items {
		i = (i + step + len(s.Items)) % len(s.Items)
		if !s.Items[i].Disabled {
			return s.Items[i].ID
		}
	}
	return ""
}

// Equal segments wrap in reading order. Keep at least two count cells even
// on wrapped rows so a second digit cannot move nearby controls.
func (s Segmented) dimensions(width int) (segmentWidth, perRow int) {
	if width <= 0 || len(s.Items) == 0 {
		return 0, 0
	}
	contentWidth := 0
	for _, item := range s.Items {
		w := ansi.StringWidth(item.Label)
		if item.Count != "" {
			w += 1 + max(2, s.MinCountWidth, ansi.StringWidth(item.Count))
		}
		contentWidth = max(contentWidth, w)
	}
	segmentWidth = min(width, contentWidth+2) // focus gutter and trailing padding
	// Glyph and color detection can change the end cells without moving siblings.
	if s.Size != SegmentedCompact {
		n := len(s.Items)
		if s.Size == SegmentedComfortable {
			n = min(n, width/segmentWidth)
		}
		if (segmentWidth+2)*n <= width-max(0, s.Reserve) {
			segmentWidth += 2
		}
	}
	return segmentWidth, width / segmentWidth
}

func (s Segmented) Rows(width int) int {
	_, perRow := s.dimensions(width)
	if perRow == 0 {
		return 0
	}
	return (len(s.Items) + perRow - 1) / perRow
}

func (s Segmented) Layout(width int) layout.Block {
	b, _ := s.LayoutWithCount(width)
	return b
}

// LayoutWithCount reports whether the selected segment shows its whole count.
// A toolbar can then omit the same total next to a search field.
func (s Segmented) LayoutWithCount(width int) (layout.Block, bool) {
	var b layout.Block
	var selectedCount bool
	w, perRow := s.dimensions(width)
	if perRow == 0 {
		return b, false
	}
	for start := 0; start < len(s.Items); start += perRow {
		var row strings.Builder
		items := s.Items[start:min(start+perRow, len(s.Items))]
		for col, item := range items {
			face, counted := s.face(item, w, col == 0, col == len(items)-1)
			row.WriteString(face)
			if item.ID == s.Selected {
				selectedCount = counted
			}
			if !s.Disabled && !item.Disabled {
				b.Targets = append(b.Targets, layout.Region{ID: item.ID, X: col * w, Y: len(b.Lines), W: w, H: 1})
			}
		}
		b.Lines = append(b.Lines, row.String())
	}
	return b, selectedCount
}

func (s Segmented) face(item Segment, width int, first, last bool) (string, bool) {
	selected := item.ID == s.Selected
	blocked := s.Disabled || item.Disabled
	hovered := item.ID == s.Hovered && !blocked
	focused := item.ID == s.PointerFocus.Keyboard(s.Focused) && !blocked
	rounded := s.Shape == ShapeCapsule && !s.Dim && !s.Plain && width >= 3
	ink, surface := theme.Muted, theme.FilledFieldSurface(hovered, blocked)
	marker := " "
	if selected {
		ink, surface = theme.Foreground, theme.ButtonSelectedBackground
		if hovered {
			surface = theme.ButtonSelectedHoverBackground
		}
		if s.Plain {
			marker = "*"
		}
	} else if blocked {
		ink = theme.Disabled
	} else if rounded && hovered {
		ink, surface = theme.Foreground, theme.ButtonHoverBackground
	}
	if focused && !rounded {
		marker = IconFocus
		if selected && s.Plain {
			marker = "+"
		}
	}

	// At tiny widths give the label space first. A truncated count could be
	// mistaken for a real observation, so only display complete counts.
	inner := max(1, width-2)
	count := ""
	if item.Count != "" && inner >= min(3, ansi.StringWidth(item.Label))+1+ansi.StringWidth(item.Count) {
		count = " " + item.Count
	}
	// Reserve digits when sizing the segment, but center only the visible text.
	room := inner - ansi.StringWidth(count)
	label := layout.Crop(item.Label, room)
	left := (room - ansi.StringWidth(label)) / 2
	padding := strings.Repeat(" ", left)
	if width > 1 {
		padding = marker + padding
	}
	right := width - ansi.StringWidth(padding+label+count)
	emphasis := ansi.NewStyle()
	if selected {
		emphasis = emphasis.Bold()
	}
	// A capsule needs the entire first cell for its cap. Keep focus on
	// the label so it never changes the rail, count or hit region.
	if rounded && focused {
		emphasis = emphasis.Underline(true)
	}
	label = emphasis.Styled(label)
	if rounded {
		parent := s.Surface
		if parent == "" {
			parent = theme.Background
		}
		rail := theme.FilledFieldSurface(false, blocked)
		if selected && !blocked {
			ink, surface = theme.PrimaryButtonForeground, theme.PrimaryButtonBackground
			if hovered {
				surface = theme.ButtonPrimaryHoverBackground
			}
		}
		// Only the ends of a wrapped row touch the parent. Inner ends of
		// the selected segment curve back into the common rail.
		l, r := rail, rail
		if first {
			l = parent
		}
		if last {
			r = parent
		}
		head, tail := theme.Render(" ", ink, surface, false), theme.Render(" ", ink, surface, false)
		if selected || first || hovered {
			head = capsuleLeft(surface, l)
		}
		if selected || last || hovered {
			tail = capsuleRight(surface, r)
		}
		body := strings.Repeat(" ", left) + label + count + strings.Repeat(" ", max(0, right-1))
		return head + theme.Render(body, ink, surface, false) + tail, count != ""
	}
	return theme.Render(padding, theme.Focus, surface, s.Dim) + theme.Render(label, ink, surface, s.Dim) +
		theme.Render(count+strings.Repeat(" ", right), theme.Muted, surface, s.Dim), count != ""
}
