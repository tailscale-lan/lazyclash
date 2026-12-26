package widget

import (
	"slices"
	"strings"

	bubbleskey "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type MenuItem struct {
	ID, Label, DisabledReason string
	Suffix                    string // Optional right-aligned metadata, excluded from search and the trigger.
	Icon                      string // Optional leading action icon, expressed as a basic icon key.
	Danger, Checked           bool
	Command                   bool // Opens another control instead of representing a selectable value.
}

type MenuResult struct {
	Action string
	Closed bool
}

// Menu owns popup presentation and input. Its caller resolves returned IDs
// against the current application state before committing a value or action.
type Menu struct {
	Icons                Icons
	open                 bool
	items                []MenuItem
	selected, offset     int
	hovered              int // Selects keep pointer feedback separate from the Enter target.
	x, y                 int
	bounds               layout.Region
	framed               bool // Side borders also exclude the scrollbar from option hits.
	anchor               layout.Region
	iconAnchor           bool
	selector             *Select
	search               *selectSearch
	detail               selectDetail
	optionY, optionCount int
}

func (m Menu) IsOpen() bool          { return m.open }
func (m Menu) HasSelect() bool       { return m.selector != nil }
func (m Menu) IsAnchored() bool      { return m.HasSelect() || m.iconAnchor }
func (m Menu) Anchor() layout.Region { return m.anchor }
func (m Menu) Bounds() layout.Region { return m.bounds }
func (m Menu) Items() []MenuItem     { return slices.Clone(m.items) }
func (m Menu) SelectedItem() MenuItem {
	if m.selected < 0 || m.selected >= len(m.items) {
		return MenuItem{}
	}
	return m.items[m.selected]
}

func (m Menu) SelectedIndex() int { return m.selected }

// OptionRegion returns the visible row for a menu item.
func (m Menu) OptionRegion(index int) layout.Region {
	row := index - m.offset
	if !m.open || row < 0 || row >= m.optionCount {
		return layout.Region{}
	}
	padding := 0
	if m.framed {
		padding = 1
	}
	return layout.Region{X: m.bounds.X + padding, Y: m.optionY + row, W: m.bounds.W - 2*padding, H: 1}
}

var menuKeys = struct{ up, down, first, last, activate, close bubbleskey.Binding }{
	up:       bubbleskey.NewBinding(bubbleskey.WithKeys("up", "k")),
	down:     bubbleskey.NewBinding(bubbleskey.WithKeys("down", "j")),
	first:    bubbleskey.NewBinding(bubbleskey.WithKeys("home")),
	last:     bubbleskey.NewBinding(bubbleskey.WithKeys("end")),
	activate: bubbleskey.NewBinding(bubbleskey.WithKeys("enter")),
	close:    bubbleskey.NewBinding(bubbleskey.WithKeys("esc", "tab", "shift+tab")),
}

func (m *Menu) Show(items []MenuItem, x, y int) {
	*m = Menu{open: len(items) > 0, items: append([]MenuItem(nil), items...), selected: -1, hovered: -1, x: x, y: y}
	m.move(1)
}

// ShowAtIcon opens an action menu next to a control rather than at a mouse point.
func (m *Menu) ShowAtIcon(items []MenuItem, anchor layout.Region) {
	m.Show(items, anchor.X, anchor.Y)
	m.iconAnchor = true
	m.SetAnchor(anchor)
}

// SetAnchor keeps a popup attached to its trigger after layout or resize.
func (m *Menu) SetAnchor(anchor layout.Region) {
	m.anchor = anchor
	m.x, m.y = anchor.X, anchor.Y+max(1, anchor.H)
}

func (m *Menu) Dismiss() {
	m.open = false
	m.search = nil
	m.hovered = -1
	m.bounds = layout.Region{}
}

func (m *Menu) SetItems(items []MenuItem) {
	if i := m.hovered; i >= 0 && (i >= len(items) || i >= len(m.items) || items[i].ID != m.items[i].ID || items[i].DisabledReason != "") {
		m.hovered = -1
	}
	id := ""
	if m.selected >= 0 && m.selected < len(m.items) {
		id = m.items[m.selected].ID
	}
	m.items = append([]MenuItem(nil), items...)
	m.selected = -1
	if len(items) == 0 {
		m.Dismiss()
		return
	}
	for i, item := range m.items {
		if item.ID == id {
			m.selected = i
			break
		}
	}
	if m.selected < 0 || m.items[m.selected].DisabledReason != "" {
		if m.selector != nil && id != "" {
			// Enter after a refresh must never confirm a different option.
			m.selected = -1
			m.Dismiss()
			return
		}
		// A disabled placeholder with no ID must not become the Enter target.
		m.selected = -1
		m.move(1)
	}
}

func (m *Menu) move(delta int) {
	count := len(m.items)
	if count == 0 {
		return
	}
	// A select never wraps, even if resizing makes the whole list visible.
	clamp := m.HasSelect() || (m.iconAnchor && m.optionCount > 0 && m.optionCount < count)
	index := m.selected
	if index < 0 && delta < 0 {
		index = count // End starts just after the final item.
	}
	for range count {
		index += delta
		if index < 0 || index >= count {
			if clamp {
				return // All options in this direction are disabled or exhausted.
			}
			index = (index + count) % count
		}
		if m.items[index].DisabledReason == "" {
			m.selected = index
			return
		}
	}
	m.selected = -1
}

func (m *Menu) choose() MenuResult {
	if m.selected < 0 || m.selected >= len(m.items) || m.items[m.selected].DisabledReason != "" {
		return MenuResult{}
	}
	id := m.items[m.selected].ID
	m.Dismiss()
	return MenuResult{Action: id, Closed: true}
}

func (m *Menu) Key(msg tea.KeyPressMsg) MenuResult {
	if !m.open {
		return MenuResult{}
	}
	m.hovered = -1
	switch {
	case bubbleskey.Matches(msg, menuKeys.close):
		m.Dismiss()
		return MenuResult{Closed: true}
	case bubbleskey.Matches(msg, menuKeys.up):
		m.move(-1)
	case bubbleskey.Matches(msg, menuKeys.down):
		m.move(1)
	case bubbleskey.Matches(msg, menuKeys.first):
		m.selected = -1
		m.move(1)
	case bubbleskey.Matches(msg, menuKeys.last):
		m.selected = -1
		m.move(-1)
	case !msg.IsRepeat && bubbleskey.Matches(msg, menuKeys.activate):
		return m.choose()
	case msg.String() == "pgdown":
		m.detail.scroll(len(m.detail.lines))
	case msg.String() == "pgup":
		m.detail.scroll(-len(m.detail.lines))
	}
	return MenuResult{}
}

func (m *Menu) Mouse(msg tea.MouseMsg) MenuResult {
	if !m.open {
		return MenuResult{}
	}
	m.hovered = -1
	mouse := msg.Mouse()
	b := m.bounds
	inside := b.Contains(mouse.X, mouse.Y)
	if _, click := msg.(tea.MouseClickMsg); click {
		if mouse.Button == tea.MouseRight || (!inside && mouse.Button == tea.MouseLeft) {
			m.Dismiss()
			return MenuResult{Closed: true}
		}
	}
	if !inside {
		return MenuResult{}
	}
	if _, wheel := msg.(tea.MouseWheelMsg); wheel {
		if m.detail.contains(mouse.Y) && m.detail.maxOffset > 0 {
			before := m.detail.offset
			switch mouse.Button {
			case tea.MouseWheelUp:
				m.detail.scroll(-1)
			case tea.MouseWheelDown:
				m.detail.scroll(1)
			}
			if !m.detail.inline || m.detail.offset != before {
				return MenuResult{}
			}
		}
		switch mouse.Button {
		case tea.MouseWheelUp:
			m.move(-1)
		case tea.MouseWheelDown:
			m.move(1)
		}
		return MenuResult{}
	}
	if _, click := msg.(tea.MouseClickMsg); click && mouse.Button == tea.MouseLeft && m.scrollbarClick(mouse.X, mouse.Y) {
		return MenuResult{}
	}
	padding := 0
	if m.framed {
		padding = 1
	}
	if m.detail.contains(mouse.Y) {
		if _, click := msg.(tea.MouseClickMsg); click && mouse.Button == tea.MouseLeft && mouse.X >= b.X+padding && mouse.X < b.X+b.W-padding {
			return m.choose()
		}
		return MenuResult{}
	}
	row := mouse.Y - m.optionY
	index := m.offset + row
	option := m.OptionRegion(index)
	if option.H == 0 || mouse.X < option.X || mouse.X >= option.X+option.W || index >= len(m.items) {
		return MenuResult{}
	}
	if m.items[index].DisabledReason != "" {
		return MenuResult{}
	}
	switch msg.(type) {
	case tea.MouseMotionMsg:
		if m.HasSelect() {
			m.hovered = index
		} else {
			m.selected = index
		}
	case tea.MouseClickMsg:
		if mouse.Button == tea.MouseLeft {
			m.selected = index
			return m.choose()
		}
	}
	return MenuResult{}
}

// scrollbarClick keeps dropdown scrolling on the same coordinate model as the
// page and sidebar rails. The border is outside OptionRegion, so it must be
// handled before ordinary option hit testing.
func (m *Menu) scrollbarClick(x, y int) bool {
	if !m.framed || m.selector == nil || m.optionCount < 1 || len(m.items) <= m.optionCount {
		return false
	}
	railX := m.bounds.X + m.bounds.W - 1
	if x != railX {
		return false
	}
	switch {
	case y >= m.optionY && y < m.optionY+m.optionCount:
		m.setScrollbarOffset(ScrollbarPosition(m.optionCount, m.optionCount, len(m.items), y-m.optionY))
	default:
		return false
	}
	m.hovered = -1
	return true
}

func (m *Menu) setScrollbarOffset(offset int) {
	m.offset = min(max(0, offset), max(0, len(m.items)-m.optionCount))
	end := min(len(m.items), m.offset+m.optionCount)
	for i := m.offset; i < end; i++ {
		if m.items[i].DisabledReason == "" {
			m.selected = i
			return
		}
	}
	for i := m.offset - 1; i >= 0; i-- {
		if m.items[i].DisabledReason == "" {
			m.selected = i
			return
		}
	}
	for i := end; i < len(m.items); i++ {
		if m.items[i].DisabledReason == "" {
			m.selected = i
			return
		}
	}
	m.selected = -1
}

func (item MenuItem) Text() string {
	label := layout.Clean(item.Label)
	if item.DisabledReason != "" {
		if label == "" {
			return layout.Clean(item.DisabledReason)
		}
		label += " · " + layout.Clean(item.DisabledReason)
	}
	return label
}

func (m *Menu) View(base string, width, height, contentBottom int, strongIconFrame bool) string {
	if !m.open {
		return base
	}
	if width <= 0 || height <= 0 {
		m.bounds = layout.Region{}
		return ""
	}
	available := max(0, min(height, contentBottom))
	if available == 0 {
		m.bounds = layout.Region{}
		return base
	}
	x, menuWidth, longest := m.x, 0, 0
	switch {
	case m.selector != nil:
		selector := *m.selector
		selector.Icons = m.Icons
		x, menuWidth, longest = selector.popupGeometry(m.anchor, width)
	case m.iconAnchor:
		// Align the surface beside the icon and keep the same action column
		// while it flips across the trigger or the viewport edge.
		for _, item := range m.items {
			longest = max(longest, ansi.StringWidth(m.itemText(item)))
		}
		x = m.anchor.X + min(2, max(0, m.anchor.W-1))
		menuWidth = min(width, longest+7)
	default:
		for _, item := range m.items {
			menuWidth = max(menuWidth, ansi.StringWidth(m.itemText(item))+4)
		}
		menuWidth = min(width, max(18, min(48, menuWidth)))
	}
	space, above := available, false
	anchorTop, anchorBottom := 0, 0
	desired := len(m.items)
	if m.search != nil {
		// Keep width and opening direction stable as the result count shrinks.
		desired = min(maxSearchRows, len(m.selector.Items)) + 1
	}
	if m.IsAnchored() {
		anchorTop = min(available, max(0, m.anchor.Y))
		anchorBottom = min(available, max(0, m.anchor.Y+max(1, m.anchor.H)))
		below := available - anchorBottom
		if menuWidth >= 4 {
			desired += 2
		}
		// Pick the opening direction for the longest option. Moving the
		// cursor between short and long values must not flip the popup.
		if inner := max(1, menuWidth-2); m.selector != nil && longest > m.Icons.labelColumns(inner) {
			desired += 1 + (longest+inner-1)/inner
		}
		if below >= desired {
			space = below
		} else if anchorTop >= desired || anchorTop > below {
			space, above = anchorTop, true
		} else {
			space = below
		}
		// A trigger can cover the whole canvas in an extremely short terminal.
		// Keep the selected item usable in the remaining content area.
		if space == 0 {
			space = available
		}
	}
	m.framed = menuWidth >= 4 && space >= 3
	if m.selector != nil {
		m.framed = menuWidth >= 6 && space >= 2
	}
	side, capRows := 0, 0
	if m.framed {
		side = 1
		// In a short select keep the rail and return both horizontal
		// borders to the list. Fit against the longest name so moving the
		// cursor never changes the position of the option rows.
		if m.selector == nil || space >= desired || (m.search != nil && space >= 5) {
			capRows = 1
		}
	}
	inner := menuWidth - 2*side
	contentRows := space - 2*capRows
	searchRows := 0
	if m.search != nil && contentRows > 1 {
		searchRows = 1
		contentRows = min(contentRows-1, maxSearchRows)
	}
	visible := m.layoutDetail(inner, contentRows, longest)
	detailLines := m.detail.block(inner, above)
	menuHeight := searchRows + visible + 2*capRows + len(detailLines)
	m.offset = min(m.offset, max(0, len(m.items)-visible))
	if m.selected >= 0 {
		m.offset = min(m.offset, m.selected)
		m.offset = max(m.offset, m.selected-visible+1)
	}
	y := m.y
	if m.IsAnchored() {
		y = anchorBottom
		if above {
			y = anchorTop - menuHeight
		}
	}
	previous := m.bounds
	m.bounds = layout.Region{X: max(0, min(x, width-menuWidth)), Y: max(0, min(y, available-menuHeight)), W: menuWidth, H: menuHeight}
	if m.bounds != previous {
		m.hovered = -1
	}
	m.optionY = m.bounds.Y + capRows + searchRows
	m.optionCount = visible
	m.detail.y = m.optionY
	if above {
		m.optionY += len(detailLines)
	} else if !m.detail.inline {
		m.detail.y += visible
		if m.detail.divider {
			m.detail.y++
		}
	}
	body := make([]string, 0, menuHeight)
	if m.search != nil {
		m.search.region = layout.Region{}
		if searchRows > 0 {
			body = append(body, m.search.row(inner, m.bounds.X+side, m.bounds.Y+capRows))
		}
	}
	if above {
		body = append(body, detailLines...)
	}
	for i := m.offset; i < m.offset+visible; i++ {
		item := m.items[i]
		var line string
		if m.selector != nil {
			if m.detail.inline && i == m.selected {
				item.Label, item.Suffix = m.detail.lines[0], ""
				if m.Icons.labelColumns(inner) < 2 {
					body = append(body, theme.Render(layout.Pad(item.Label, inner), theme.Foreground, theme.SelectionBackground, false))
					continue
				}
			}
			line = m.Icons.SelectOptionRow(item, inner, i == m.selected, i == m.hovered, 0)
		} else {
			line = m.actionMenuRow(item, inner, i == m.selected)
		}
		body = append(body, line)
	}
	if !above {
		body = append(body, detailLines...)
	}
	lines := make([]string, 0, menuHeight)
	edge := theme.Border
	if m.iconAnchor && !strongIconFrame {
		edge = theme.Divider
	}
	var rail []string
	if m.framed && m.selector != nil {
		// Use the existing non-interactive frame cell. Unframed fallbacks
		// already need the full width for the cursor, name and checkmark.
		rail = SelectScrollbar(visible, m.offset, visible, len(m.items))
	}
	optionStart := m.optionY - m.bounds.Y - capRows
	if capRows > 0 {
		lines = append(lines, MenuEdge(menuWidth, true, len(rail) == 0 && m.offset > 0, edge))
	}
	frame := theme.Render("│", edge, theme.Raised, false)
	for i, line := range body {
		if m.framed {
			right := frame
			if row := i - optionStart; row >= 0 && row < len(rail) {
				right = rail[row]
			}
			line = frame + line + right
		}
		lines = append(lines, line)
	}
	if capRows > 0 {
		lines = append(lines, MenuEdge(menuWidth, false, len(rail) == 0 && m.offset+visible < len(m.items), edge))
	}
	drawY := m.bounds.Y
	if capRows > 0 && m.selector != nil && m.search == nil {
		lines, drawY = m.joinTrigger(base, lines, above, available, edge)
	}
	return layout.Overlay(base, strings.Join(lines, "\n"), m.bounds.X, drawY, width, height)
}

func (m Menu) itemText(item MenuItem) string {
	if item.Icon == "" {
		return item.Text()
	}
	return m.Icons.Prefix(item.Icon) + item.Text()
}

func (m Menu) actionMenuRow(item MenuItem, width int, active bool) string {
	prefix, foreground, background := "  ", theme.Foreground, theme.Raised
	if item.Danger {
		foreground = theme.Error
	}
	if item.DisabledReason != "" {
		foreground = theme.Disabled
	} else if active {
		prefix, background = IconFocus+" ", theme.SelectionBackground
	}
	content := layout.Pad(prefix+m.itemText(item), width)
	markerWidth := min(2, ansi.StringWidth(content))
	return theme.Render(ansi.Cut(content, 0, markerWidth), theme.Focus, background, false) + theme.Render(ansi.Cut(content, markerWidth, ansi.StringWidth(content)), foreground, background, false)
}

func MenuEdge(width int, top, more bool, edge string) string {
	left, right, marker := "╰", "╯", IconScrollDown
	if top {
		left, right, marker = "╭", "╮", IconScrollUp
	}
	stroke := strings.Repeat("─", width-2)
	if more {
		return theme.Render(left+strings.Repeat("─", width-3), edge, theme.Raised, false) + theme.Render(marker, theme.Muted, theme.Raised, false) + theme.Render(right, edge, theme.Raised, false)
	}
	return theme.Render(left+stroke+right, edge, theme.Raised, false)
}
