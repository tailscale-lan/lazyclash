package widget

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Select is a single-choice field. Its trigger and popup use the same
// options, value and cell widths. Menu owns the transient navigation.
type Select struct {
	Icons       Icons
	Items       []MenuItem
	Value       string
	Placeholder string
	Layout      SelectLayout
	// A non-empty placeholder enables filtering in the popup only.
	SearchPlaceholder, NoMatches string
	measured                     int // Width of the unfiltered choices, private to an open searchable popup.
}

// SelectLayout controls the trigger and its anchor. All layouts share the same option list.
type SelectLayout uint8

const (
	SelectCompact SelectLayout = iota // Size to the longest label.
	SelectField                       // Fill the form column and keep the popup inside it.
	SelectInline                      // Fit the current value into a sentence or route.
	SelectColumn                      // Use a shared trigger width for a column of settings.
)

const SelectGutter = 2

// SelectOptionGutter includes the frame, cursor, two gaps and the check slot.
func (icons Icons) SelectOptionGutter() int {
	return 5 + icons.SlotWidth(IconCheck)
}

func (d Select) Label() string {
	for _, item := range d.Items {
		if item.ID == d.Value {
			return layout.Clean(item.Label)
		}
	}
	if d.Placeholder != "" {
		return layout.Clean(d.Placeholder)
	}
	return layout.Clean(d.Value)
}

func (d Select) longestLabelWidth() int {
	if d.measured > 0 {
		return d.measured
	}
	w := ansi.StringWidth(layout.Clean(d.Placeholder))
	if d.SearchPlaceholder != "" {
		w = max(w, 22, ansi.StringWidth(d.SearchPlaceholder)+2, ansi.StringWidth(d.NoMatches))
	}
	found := false
	for _, item := range d.Items {
		cells := ansi.StringWidth(item.Text())
		if item.Suffix != "" {
			cells += 2 + ansi.StringWidth(layout.Clean(item.Suffix))
		}
		w = max(w, cells)
		found = found || item.ID == d.Value
	}
	if !found && d.Placeholder == "" {
		w = max(w, ansi.StringWidth(layout.Clean(d.Value)))
	}
	return w
}

// CompactWidth measures the complete trigger, including its focus gutter.
func (d Select) CompactWidth() int {
	return min(48+SelectGutter, d.longestLabelWidth()+d.Icons.SelectOptionGutter())
}

func (d Select) Render(id string, o ButtonOptions, expanded bool, width int) (string, layout.Region) {
	arrow := SelectIcon(expanded)
	if expanded || o.Disabled || o.Busy {
		o.Focused, o.Hovered = false, false
	}
	if o.Surface == "" {
		o.Surface = theme.Background
	}
	var value string
	var hoverInset uint8
	switch d.Layout {
	case SelectInline:
		value = d.inline(o, d.Icons.SelectSlot(arrow), width)
	case SelectField:
		if width <= 0 {
			width = min(48, d.longestLabelWidth()+d.Icons.SelectOptionGutter())
		}
		value = d.renderField(o, d.Icons.SelectGlyph(arrow), width)
	default:
		total := width
		if total <= 0 {
			total = d.CompactWidth()
		} else if d.Layout != SelectColumn {
			total = min(width, d.CompactWidth())
		}
		if total >= SelectGutter+3 {
			o.Compact = false
			value = theme.Render(o.FocusGutter(), theme.Focus, o.Surface, o.Dim)
			if d.Layout == SelectColumn {
				hoverInset = SelectGutter
			}
			o.Focused = false
			total -= SelectGutter
		}
		value += d.renderField(o, d.Icons.SelectGlyph(arrow), total)
	}
	if o.Disabled || o.Busy {
		return value, layout.Region{}
	}
	return value, layout.Region{ID: id, W: ansi.StringWidth(value), H: 1, HoverInset: hoverInset}
}

func (d Select) inline(o ButtonOptions, arrow string, width int) string {
	arrow = fitSelectArrow(d.Icons, arrow, width)
	label := d.Label()
	arrowWidth := ansi.StringWidth(arrow)
	if width <= 0 {
		width = ansi.StringWidth(label) + SelectGutter + 1 + arrowWidth
	} else if width < arrowWidth {
		arrow, arrowWidth = ansi.Truncate(arrow, width, ""), width
	}
	gutter := min(SelectGutter, width-arrowWidth)
	if o.Compact {
		gutter = 0 // The parent supplies the focus gutter between adjacent controls.
	}
	prefix := strings.Repeat(" ", gutter)
	if o.Focused && gutter > 0 {
		prefix = IconFocus + prefix[1:]
	}
	line := theme.Render(prefix, theme.Focus, o.Surface, o.Dim)
	ink, icon := theme.Foreground, theme.Accent
	if o.Disabled || o.Busy {
		ink, icon = theme.Disabled, theme.Disabled
	}
	if room := width - gutter - 1 - arrowWidth; room > 0 {
		text := lipgloss.NewStyle().Bold(o.Bold || o.Focused || o.Hovered).Render(layout.Crop(label, room))
		line += theme.Render(text+" ", ink, o.Surface, o.Dim)
	}
	return line + theme.Render(arrow, icon, o.Surface, o.Dim)
}

// Keep the label inset stable while the arrow follows the field's right edge.
func (d Select) fieldInset(width int) int {
	return min(2+optionGap(width-2), max(1, width-3-ansi.StringWidth(d.Label())))
}

func (d Select) fieldRightInset() int {
	if d.Icons == NerdIcons {
		return 1
	}
	return 0
}

func (d Select) renderField(o ButtonOptions, arrow string, width int) string {
	arrow = fitSelectArrow(d.Icons, arrow, width)
	inactive := o.Disabled || o.Busy
	surface := theme.SelectSurface(o.Surface, o.Hovered, inactive)
	ink, icon := theme.Foreground, theme.Accent
	if inactive {
		ink, icon = theme.Disabled, theme.Disabled
	} else if d.Layout == SelectColumn && o.Hovered {
		icon = theme.SelectEmphasis
	}
	label := d.Label()
	inset := 1
	if d.Layout == SelectField && width >= 8 {
		// Align with the list when possible. Drop optional padding before
		// truncating a version or a long policy name.
		inset = d.fieldInset(width)
	}
	left, right := " ", " "
	if o.Focused {
		left = theme.Render(IconFocus, theme.Focus, surface, false)
	}
	// Brackets come in pairs. Give a tight field's only leading cell to
	// the keyboard marker without moving the label or the arrow.
	if o.Plain && !inactive && width >= 3 {
		if !o.Focused {
			left, right = "[", "]"
		} else if inset >= 2 {
			left, right = "["+left, "]"
		}
	}
	if !o.Plain && width >= 3 {
		right = strings.Repeat(" ", d.fieldRightInset())
	}
	styledArrow := theme.Render(arrow, icon, surface, o.Dim)
	line := styledArrow
	if width >= 4 {
		line = layout.Pad(left, inset) + layout.Pad(label, width-inset-2-ansi.StringWidth(right)) + " " + styledArrow + right
	} else if width == 3 {
		if right == "" {
			if ansi.StringWidth(arrow) == 2 {
				line = left + styledArrow
			} else {
				line = left + " " + styledArrow
			}
		} else {
			arrow = fitSelectArrow(d.Icons, arrow, 1)
			line = left + theme.Render(arrow, icon, surface, o.Dim) + right
		}
	} else if width == 2 {
		arrow = fitSelectArrow(d.Icons, arrow, 1)
		line = left + theme.Render(arrow, icon, surface, o.Dim)
	}
	return theme.Render(line, ink, surface, o.Dim)
}

// Keep a select marker inside compressed fields. A wider marker can fall back
// to its basic one-cell form when a narrow field cannot hold it.
func fitSelectArrow(icons Icons, arrow string, width int) string {
	if width <= 0 || ansi.StringWidth(arrow) <= width {
		return arrow
	}
	if icons == NerdIcons {
		switch arrow {
		case IconSelectNerdClosed:
			return IconSelectClosed
		case IconSelectNerdOpen:
			return IconSelectOpen
		}
	}
	return layout.Crop(arrow, width)
}

func (d Select) Show(menu *Menu, anchor layout.Region) {
	*menu = Menu{Icons: d.Icons, open: len(d.Items) > 0, selected: -1, hovered: -1}
	if d.SearchPlaceholder != "" {
		menu.search = newSelectSearch(d.SearchPlaceholder)
	}
	d.Sync(menu)
	menu.SetAnchor(anchor)
	menu.focusChecked()
}

func (m *Menu) focusChecked() {
	for i, item := range m.items {
		if item.Checked && item.DisabledReason == "" {
			m.selected = i
			break
		}
	}
}

// Refresh the checked value without moving a user browsing another option.
func (d Select) Sync(menu *Menu) {
	items := d.Items
	if menu.search != nil {
		d.measured = d.longestLabelWidth()
		items = menu.search.matches(d)
	}
	menu.SetItems(items)
	menu.selector = &d
	for i := range menu.items {
		menu.items[i].Checked = !menu.items[i].Command && menu.items[i].ID == d.Value
	}
}

func (m Menu) SelectOpen(id string) bool {
	return m.open && m.selector != nil && m.anchor.ID == id
}

func (d Select) popupGeometry(anchor layout.Region, screenWidth int) (x, width, longest int) {
	longest = d.longestLabelWidth()
	width = min(screenWidth, longest+d.Icons.SelectOptionGutter())
	if d.SearchPlaceholder != "" {
		width = min(width, 48+SelectGutter)
	}
	x = anchor.X
	switch d.Layout {
	case SelectField:
		if anchor.W > 0 {
			width = min(screenWidth, anchor.W)
		}
	case SelectInline:
		x = (2*anchor.X + anchor.W - width) / 2
	default:
		if d.Layout == SelectColumn {
			width = min(screenWidth, max(width, anchor.W))
		}
		if anchor.SelectRight {
			x = anchor.X + anchor.W - width
		}
	}
	return max(0, min(x, screenWidth-width)), width, longest
}

// Join only the painted outline. The list owns exactly the same rows and
// hit regions as before, and clicking the trigger still closes the popup.
func (m Menu) joinTrigger(base string, lines []string, above bool, available int, edge string) ([]string, int) {
	b, a := m.bounds, m.anchor
	if a.H != 1 || a.W < 5 || b.W < 6 || a.X < b.X || a.X+a.W > b.X+b.W ||
		(above && b.Y+b.H != a.Y) || (!above && b.Y != a.Y+1) {
		return lines, b.Y
	}
	// In-line route pickers can expand into the space vacated by the path.
	// Other fields must keep both edges aligned to avoid covering a caption.
	if m.selector.Layout != SelectInline && (b.X != a.X || b.W != a.W) {
		return lines, b.Y
	}
	inset := m.selector.fieldInset(b.W)
	arrow := m.Icons.SelectGlyph(IconSelectOpen)
	arrowWidth := ansi.StringWidth(arrow)
	labelWidth := max(0, b.W-2-arrowWidth)
	prefixWidth := min(max(0, inset-1), labelWidth)
	label := strings.Repeat(" ", prefixWidth) + layout.Pad(m.selector.Label(), labelWidth-prefixWidth)
	// Dense forms may have another field immediately behind the outer edge.
	// Put the corners on the trigger itself instead of obscuring that field.
	outer := a.Y - 1
	if above {
		outer = a.Y + 1
	}
	full := outer >= 0 && outer < available
	if rows := strings.Split(base, "\n"); full && outer < len(rows) {
		full = strings.TrimSpace(ansi.Strip(ansi.Cut(rows[outer], b.X, b.X+b.W))) == ""
	}
	left, right := "│", "│"
	if !full {
		left, right = "╭", "╮"
		if above {
			left, right = "╰", "╯"
		}
	}
	// The closed trigger uses SelectSurface, which resolves to Raised while a
	// menu is open. Reuse that surface here so the joined row does not expose a
	// darker panel behind the value and arrow.
	field := theme.Render(left, edge, theme.Raised, false) +
		theme.Render(label, theme.Foreground, theme.Raised, false) +
		theme.Render(arrow, theme.Accent, theme.Raised, false) +
		theme.Render(right, edge, theme.Raised, false)
	rule := theme.Render("├"+strings.Repeat("─", b.W-2)+"┤", edge, theme.Raised, false)
	if above {
		lines[len(lines)-1] = rule
		lines = append(lines, field)
		if full {
			lines = append(lines, MenuEdge(b.W, false, false, edge))
		}
		return lines, b.Y
	}
	lines[0] = rule
	if !full {
		return append([]string{field}, lines...), a.Y
	}
	return append([]string{MenuEdge(b.W, true, false, edge), field}, lines...), outer
}

// Long values have a separate reading area. The option list keeps one physical
// row per item, so hovering a long value never inserts rows under the pointer.
type selectDetail struct {
	id                string
	offset, maxOffset int
	y                 int
	lines             []string
	inline, divider   bool
}

func (p *selectDetail) scroll(delta int) {
	p.offset = max(0, min(p.maxOffset, p.offset+delta))
}

func (p *selectDetail) contains(y int) bool {
	return y >= p.y && y < p.y+len(p.lines)
}

func optionGap(inner int) int {
	if inner >= 6 {
		return 1
	}
	return 0
}

func (icons Icons) labelColumns(inner int) int {
	return max(0, inner-1-2*optionGap(inner)-icons.SlotWidth(IconCheck))
}

// Cap the reserved reading area to about half the menu when there are many
// choices. A short option needs no reading area, but keeps its list position.
func (m *Menu) layoutDetail(inner, height, longest int) int {
	listRows := min(len(m.items), height)
	columns := m.Icons.labelColumns(inner)
	if m.selector == nil || longest <= columns || m.selected < 0 {
		m.detail = selectDetail{}
		return listRows
	}
	width := max(1, inner)
	longestLines := (longest + width - 1) / width
	listRows = min(listRows, max(1, height/2, height-longestLines-1))
	item := m.items[m.selected]
	label := item.Text()
	if ansi.StringWidth(label) <= columns {
		m.detail = selectDetail{}
		return listRows
	}
	if m.detail.id != item.ID {
		m.detail = selectDetail{id: item.ID}
	}
	m.detail.inline = listRows == height
	if m.detail.inline && columns >= 2 {
		width = columns
	}
	lines := strings.Split(ansi.Wrap(label, width, ""), "\n")
	// With one usable row, page through the full name in the selected row.
	room := max(1, height-listRows)
	m.detail.divider = room > 1
	if m.detail.divider {
		room--
	}
	visible := min(len(lines), room)
	m.detail.maxOffset = len(lines) - visible
	m.detail.scroll(0)
	m.detail.lines = lines[m.detail.offset : m.detail.offset+visible]
	return listRows
}

// The list stays on the anchor side of the separator when the popup flips above.
func (p selectDetail) block(inner int, above bool) []string {
	if p.inline || len(p.lines) == 0 {
		return nil
	}
	var rows []string
	separator := ""
	if p.divider {
		const hint = " PgUp/PgDn "
		ruleWidth := inner
		if p.maxOffset > 0 && inner >= len(hint) {
			separator = theme.Render(hint, theme.Muted, theme.Raised, false)
			ruleWidth -= len(hint)
		}
		separator += theme.Render(strings.Repeat("─", ruleWidth), theme.Divider, theme.Raised, false)
		if !above {
			rows = append(rows, separator)
		}
	}
	for _, line := range p.lines {
		rows = append(rows, theme.Render(layout.Pad(line, inner), theme.Foreground, theme.Raised, false))
	}
	if above && p.divider {
		rows = append(rows, separator)
	}
	return rows
}

// Wrapped options share one highlight, with cursor and checkmark on their first line.
func (icons Icons) SelectOptionRow(item MenuItem, width int, active, hovered bool, line int) string {
	foreground, background := theme.Foreground, theme.Raised
	cursor, end := " ", " "
	label := item.Text()
	if item.Command {
		foreground = theme.Accent
	}
	if item.DisabledReason != "" {
		foreground = theme.Disabled
	} else if active {
		background = theme.SelectionBackground
		foreground = theme.SelectionForeground
		if line == 0 {
			cursor = theme.Render(IconFocus, theme.Focus, background, false)
		}
	} else if hovered {
		background = theme.ButtonHoverBackground
	}
	if line == 0 {
		if item.Command {
			end = icons.Slot(IconDetail)
		} else if item.Checked {
			check := theme.Accent
			if item.DisabledReason != "" {
				check = theme.Disabled
			} else if active || hovered {
				check = theme.SelectEmphasis
			}
			end = theme.Render(icons.Slot(IconCheck), check, background, false)
		}
	}
	var row string
	switch {
	case width >= 2:
		gap := strings.Repeat(" ", optionGap(width))
		cells := icons.labelColumns(width)
		suffix := layout.Clean(item.Suffix)
		if n := ansi.StringWidth(suffix); n > 0 && ansi.StringWidth(label)+2+n <= cells {
			label = layout.Pad(label, cells-n) + suffix
		}
		row = layout.Pad(cursor+gap+layout.Crop(label, cells), width-ansi.StringWidth(end)) + end
	case active:
		row = cursor
	case item.Checked:
		row = ansi.Truncate(end, width, "")
	default:
		row = layout.Pad(label, width)
	}
	return theme.Render(row, foreground, background, false)
}
