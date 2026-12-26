package widget

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	tabGap       = 2
	tabUnderline = "━"
)

type tabsVariant uint8

const (
	MinimalTabs tabsVariant = iota
	LineTabs
)

type Tab struct {
	ID, Label, Count string
	CountWidth       int // Optional count-cell reserve when all tabs fit on one row.
	Disabled         bool
}

// Tabs lays out labels and enabled hit regions for a page-owned selection and focus.
type Tabs struct {
	Items                      []Tab
	Selected, Focused, Hovered string
	PointerFocus               PointerFocus
	Variant                    tabsVariant
	Surface                    string // Optional override for tabs on a dialog surface.
	Inset                      int    // Line variant: horizontal margin.
	Gap                        int    // Space between tab slots, including the next focus marker.
	Dim, Plain, Compact        bool
}

func (t Tabs) rowHeight() int {
	if t.Variant == MinimalTabs && (t.Compact || t.Plain) {
		return 1
	}
	return 2
}

type placedTab struct {
	item                 Tab
	x, labelWidth, width int
	label, count         string
}

type tabsRow struct {
	tabs []placedTab
	end  int // Includes any reserved count space after the last item.
}

type tabsLayout struct {
	width, inset, marker int
	rows                 []tabsRow
}

// Measure in terminal cells once. The label, count, indicator and pointer
// target all use these placements, including when a group wraps.
func (t Tabs) measure(width int) tabsLayout {
	l := tabsLayout{width: width}
	if width <= 0 || len(t.Items) == 0 {
		return l
	}
	gap := tabGap
	if t.Variant == LineTabs {
		l.inset = min(max(0, t.Inset), (width-1)/2)
	}
	start, end := max(0, l.inset-1), width-l.inset
	l.marker = min(1, end-start-1)
	if t.Variant == LineTabs || t.Gap > 0 {
		gap = max(0, t.Gap-l.marker)
	}

	reserved := gap * (len(t.Items) - 1)
	for _, item := range t.Items {
		reserved += l.marker + ansi.StringWidth(item.Label)
		if item.Count != "" {
			reserved += 1 + max(item.CountWidth, ansi.StringWidth(item.Count))
		}
	}
	reserveCounts := reserved <= end-start
	available := end - start - l.marker
	for _, item := range t.Items {
		label, count := item.Label, ""
		if label == "" {
			continue
		}
		if item.Count != "" {
			// Show a complete count or omit it at extreme widths. A shortened
			// number could be mistaken for the real connection count.
			count = " " + item.Count
			if available-ansi.StringWidth(count) < min(3, ansi.StringWidth(label)) {
				count = ""
			}
		}
		label = layout.Crop(label, available-ansi.StringWidth(count))
		labelWidth := ansi.StringWidth(label)
		faceWidth := l.marker + labelWidth + ansi.StringWidth(count)
		slot := faceWidth
		if reserveCounts && count != "" {
			slot += max(0, item.CountWidth-ansi.StringWidth(item.Count))
		}
		x := start
		last := len(l.rows) - 1
		if last < 0 || l.rows[last].end+gap+slot > end {
			l.rows = append(l.rows, tabsRow{})
		} else {
			x = l.rows[last].end + gap
		}
		row := &l.rows[len(l.rows)-1]
		row.tabs = append(row.tabs, placedTab{item: item, x: x, labelWidth: labelWidth, width: faceWidth, label: label, count: count})
		row.end = x + slot
	}
	return l
}

func (t Tabs) Layout(width int) layout.Block { return t.renderLayout(t.measure(width)) }

func (t Tabs) renderLayout(l tabsLayout) layout.Block {
	height := t.rowHeight()
	var b layout.Block
	line := t.Variant == LineTabs
	surface := t.Surface
	if surface == "" {
		surface = theme.Background
		if line {
			surface = theme.Panel
		}
	}
	for _, row := range l.rows {
		y := len(b.Lines)
		var labels strings.Builder
		x, markX, markWidth := 0, l.inset, 0
		for _, p := range row.tabs {
			labels.WriteString(strings.Repeat(" ", p.x-x))
			labels.WriteString(t.renderLabel(p, l.marker, surface))
			x = p.x + p.width
			if p.item.ID == t.Selected {
				markX, markWidth = p.x+l.marker, p.labelWidth
			}
			if !p.item.Disabled {
				b.Targets = append(b.Targets, layout.Region{ID: p.item.ID, X: p.x, Y: y, W: p.width, H: height})
			}
		}
		if line {
			labels.WriteString(strings.Repeat(" ", l.width-x))
			b.Lines = append(b.Lines, theme.Render(labels.String(), theme.Foreground, surface, t.Dim))
		} else {
			labels.WriteString(strings.Repeat(" ", row.end-x))
			b.Lines = append(b.Lines, labels.String())
		}
		if height == 2 {
			b.Lines = append(b.Lines, t.indicator(l, surface, markX, markWidth))
		}
	}
	return b
}

func (t Tabs) indicator(l tabsLayout, surface string, x, width int) string {
	stroke := theme.Render(strings.Repeat(tabUnderline, width), theme.Accent, surface, t.Dim)
	if t.Variant == MinimalTabs {
		return strings.Repeat(" ", x) + stroke
	}
	margin := strings.Repeat(" ", l.inset)
	rail := func(cells int) string {
		return theme.Render(strings.Repeat("─", cells), theme.TabDivider, surface, t.Dim)
	}
	return theme.Render(margin+rail(x-l.inset)+stroke+rail(l.width-l.inset-x-width)+margin, theme.Foreground, surface, t.Dim)
}

func (t Tabs) renderLabel(p placedTab, markerWidth int, surface string) string {
	selected := p.item.ID == t.Selected
	ink, marker := theme.Muted, " "
	if selected {
		ink = theme.Accent
		style := ansi.NewStyle().Bold()
		if t.Variant == MinimalTabs && t.Compact && !t.Plain {
			style = style.Underline(true)
		}
		p.label = style.Styled(p.label)
		if t.Plain {
			marker = "*"
		}
	}
	if !p.item.Disabled && p.item.ID == t.Hovered && !selected {
		ink = theme.Focus
	}
	if !p.item.Disabled && p.item.ID == t.PointerFocus.Keyboard(t.Focused) {
		marker = IconFocus
		if t.Plain && selected {
			marker = "+"
		}
	}
	if markerWidth == 0 {
		marker = ""
	}
	return theme.Render(marker, theme.Focus, surface, t.Dim) + theme.Render(p.label, ink, surface, t.Dim) + theme.Render(p.count, theme.Muted, surface, t.Dim)
}
