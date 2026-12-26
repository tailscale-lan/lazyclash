package widget

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Reserve space around a searchable list for the current route and nearby
// controls, even when a subscription supplies hundreds of members.
const maxSearchRows = 8

// The popup owns the editor. Filtering never changes its source or checked value.
type selectSearch struct {
	input  textinput.Model
	region layout.Region
}

func newSelectSearch(placeholder string) *selectSearch {
	input := NewSearchInput(placeholder, 256, theme.Raised)
	input.Focus()
	return &selectSearch{input: input}
}

func (s *selectSearch) matches(d Select) []MenuItem {
	q := strings.ToLower(strings.TrimSpace(s.input.Value()))
	if q == "" {
		return d.Items
	}
	var result []MenuItem
	for _, item := range d.Items {
		if strings.Contains(strings.ToLower(layout.Clean(item.Label)), q) {
			result = append(result, item)
		}
	}
	if len(result) == 0 {
		return []MenuItem{{DisabledReason: d.NoMatches}}
	}
	return result
}

// Printable letters, including j and k, belong to the search field.
func (m *Menu) SearchKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if !m.open || m.search == nil {
		return nil, false
	}
	switch msg.String() {
	case "up", "down", "pgup", "pgdown", "enter", "esc", "tab", "shift+tab":
		return nil, false
	}
	return m.SearchInput(msg), true
}

func (m *Menu) SearchInput(msg tea.Msg) tea.Cmd {
	if !m.open || m.search == nil {
		return nil
	}
	before := m.search.input.Value()
	input, cmd := m.search.input.Update(msg)
	m.search.input = input
	if input.Value() != before {
		// This is an explicit filter edit, not a disappearing option on refresh.
		m.selected, m.hovered, m.offset = -1, -1, 0
		m.detail = selectDetail{}
		m.selector.Sync(m)
		m.focusChecked()
	}
	return cmd
}

func (s *selectSearch) row(width, x, y int) string {
	if width < 4 {
		return layout.Pad("/", width)
	}
	s.region = layout.Region{ID: "menu.search", X: x, Y: y, W: width, H: 1, InputWidth: width - 3}
	s.input = PrepareInput(s.input, s.region.InputWidth, theme.Raised, false)
	return theme.Render("/ ", theme.Accent, theme.Raised, false) +
		theme.Render(layout.Pad(s.input.View(), width-2), theme.Foreground, theme.Raised, false)
}

func (m Menu) SearchField() (textinput.Model, layout.Region, bool) {
	if !m.open || m.search == nil || m.search.region.InputWidth == 0 {
		return textinput.Model{}, layout.Region{}, false
	}
	return m.search.input, m.search.region, true
}
