package proxies

import (
	"fmt"
	"maps"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type SearchReturn struct {
	Location Location
	History  []Location
	Group    string
}

func (m *Frame) Query() string {
	return strings.ToLower(strings.TrimSpace(m.Model.Search.Value()))
}

func (m *Frame) matchesGroup(query string, group controller.Group) bool {
	if query == "" || strings.Contains(strings.ToLower(group.Name), query) || strings.Contains(strings.ToLower(group.Type), query) {
		return true
	}
	kind := ConfigType(group.Type)
	return kind != "" && (strings.Contains(kind, query) || strings.Contains(strings.ToLower(m.tr("proxies.search_type."+kind)), query))
}

func (m *Frame) SearchMatchesNode(query, group, node string) bool {
	if strings.Contains(strings.ToLower(node), query) {
		return true
	}
	if reference, ok := m.Reference(group, node); ok {
		// A group's current route is an observation, not the reference's name.
		return m.matchesGroup(query, reference)
	}
	member, _ := m.member(group, node)
	proxy := member.Proxy
	protocol := proxy.Type
	if proxy.UDP {
		protocol += " · UDP"
	}
	return strings.Contains(strings.ToLower(protocol), query)
}

func (m *Frame) groupMatches(query string, group controller.Group) bool {
	if m.matchesGroup(query, group) {
		return true
	}
	for _, node := range group.All {
		if m.SearchMatchesNode(query, group.Name, node) {
			return true
		}
	}
	return false
}

func (m *Frame) SearchGroup() string {
	if m.Model.SearchReturn != nil {
		return m.Model.SearchReturn.Group
	}
	return ""
}

func (m *Frame) MemberGroup() string {
	if group := m.SearchGroup(); group != "" {
		return group
	}
	if m.Narrow() || len(m.Model.History) > 0 {
		return m.Model.ActiveGroup
	}
	return ""
}

func (m *Frame) searchIncludesGroup(query string, group controller.Group) bool {
	return query == "" || m.SearchGroup() == "" && m.matchesGroup(query, group)
}

func (m *Frame) SearchVisible() bool {
	return m.Model.SearchReturn != nil && m.Ready() && !m.Direct()
}

func (m *Frame) CanFocusSearch() bool {
	return !m.Busy && !m.Quitting && m.Ready() && !m.Direct()
}

func (m *Frame) narrowGroupLabelVisible() bool {
	if !m.Narrow() || !m.Ready() || m.Direct() || m.Model.ActiveGroup == "" || m.compactMemberHeader(m.BodyWidth) {
		return false
	}
	_, group, exists := m.Group(m.Model.ActiveGroup)
	if exists && m.SearchGroup() == group.Name && m.availableHeight(0)-m.modeRows(m.BodyWidth) >= m.SearchRows()+2 {
		// A pinned group search can double as the title. Reserve the largest
		// possible count so typing never shifts the content by a row.
		label := m.tr("proxies.search_in_group", layout.Clean(group.Name)) + " · " + fmt.Sprint(len(group.All))
		return ansi.StringWidth(label) > m.BodyWidth-searchFieldWidth(m.BodyWidth)-1
	}
	return exists
}

func (m *Frame) FocusSearch() tea.Cmd {
	if !m.CanFocusSearch() {
		return nil
	}
	group := m.MemberGroup()
	if m.Model.SearchReturn == nil || group != "" && m.SearchGroup() == "" {
		location := m.Location()
		location.Group = m.Model.ActiveGroup
		m.suspendSearch(&location)
		m.Model.SearchReturn = &SearchReturn{Location: location, History: append([]Location(nil), m.Model.History...), Group: group}
	}
	return m.editSearch()
}

func (m *Frame) editSearch() tea.Cmd {
	m.Model.Editing = true
	m.Focus, m.Scroll = "proxies.search", 0
	return m.Model.Search.Focus()
}

func (m *Frame) suspendSearch(location *Location) {
	if m.Model.SearchReturn == nil {
		return
	}
	location.Search = m.Model.SearchReturn
	location.SearchValue = m.Model.Search.Value()
	location.SearchCollapsed = m.Model.SearchCollapsed
	m.restoreSearch(Location{})
}

func (m *Frame) restoreSearch(location Location) {
	m.Model.SearchReturn = location.Search
	m.Model.Editing = false
	m.Model.Search.Blur()
	m.Model.Search.Reset()
	m.Model.Search.SetValue(location.SearchValue)
	m.Model.SearchCollapsed = maps.Clone(location.SearchCollapsed)
}

func (m *Frame) CloseSearch() bool {
	saved := m.Model.SearchReturn
	if saved == nil {
		return false
	}
	m.restoreSearch(saved.Location)
	m.Model.History = saved.History
	m.Hover = ""
	m.restoreLocation(saved.Location)
	return true
}

func (m *Frame) CloseSearches() *SearchReturn {
	var saved *SearchReturn
	for m.Model.SearchReturn != nil {
		saved = m.Model.SearchReturn
		m.CloseSearch()
	}
	return saved
}

func (m *Frame) SearchKey(key tea.KeyPressMsg) tea.Cmd {
	switch key.String() {
	case "esc":
		m.CloseSearch()
		return nil
	case "enter":
		query := m.Query()
		if query == "" {
			m.CloseSearch()
			return nil
		}
		m.Model.Editing = false
		m.Model.Search.Blur()
		m.Focus = "proxies.search"
		body := m.LayoutBody(m.BodyWidth)
		if groups := body.listGroups(); len(groups) > 0 {
			first := groups[0]
			hit := first.heading
			if grid := first.grid; grid != nil && !m.searchIncludesGroup(query, m.Snapshot.Groups[grid.Group]) {
				hit = body.Grid.memberTarget(grid, 0)
			} else if m.SearchGroup() != "" {
				return nil // No matching member in this group.
			}
			m.Focus = hit.ID
			m.Reveal(hit)
		}
		return nil
	}
	return m.UpdateSearchInput(key, false)
}

func (m *Frame) UpdateSearchInput(msg tea.Msg, pasted bool) tea.Cmd {
	var cmd tea.Cmd
	before := m.Model.Search.Value()
	m.Model.Search, cmd = m.Model.Search.Update(msg)
	if pasted || before != m.Model.Search.Value() {
		m.searchChanged()
	}
	return cmd
}

func (m *Frame) searchChanged() {
	m.Model.SearchCollapsed = nil
	m.Scroll = 0
	if m.Model.SearchReturn != nil && m.SearchGroup() == "" && m.Query() != "" {
		m.Model.ActiveGroup = ""
		m.Model.History = nil
	}
}

// Opening a group reveals its observed selection without selecting a node.
func (m *Frame) FocusGroupMember(index int) {
	group := m.Snapshot.Groups[index]
	m.Focus = fmt.Sprintf("group.%d", index)
	members := m.Members(group)
	if len(members) > 0 {
		member := members[0]
		for _, candidate := range members {
			if group.All[candidate] == group.Now {
				member = candidate
				break
			}
		}
		m.Focus = fmt.Sprintf("node.%d.%d", index, member)
	}
	m.revealFocus()
}

// Count matching member slots in the original scope, including folded groups.
// A member can belong to several groups and have different actions in each.
func (m *Frame) searchSummary(width int) string {
	query, scope := m.Query(), m.SearchGroup()
	groups, members := 0, 0
	for _, group := range m.Snapshot.Groups {
		if scope != "" && group.Name != scope || scope == "" && !m.GroupInMode(group.Name) {
			continue
		}
		if m.searchIncludesGroup(query, group) {
			groups++
			members += len(group.All)
			continue
		}
		before := members
		for _, node := range group.All {
			if m.SearchMatchesNode(query, group.Name, node) {
				members++
			}
		}
		if members != before {
			groups++
		}
	}
	label := m.tr("proxies.search_all")
	count := m.tr("proxies.search_results", groups, members)
	if scope != "" {
		label = m.tr("proxies.search_in_group", layout.Clean(scope))
		count = m.tr("proxies.members", members)
	}
	if ansi.StringWidth(label+" · "+count) > width {
		count = fmt.Sprint(members)
	}
	suffix := " · " + count
	return ansi.Truncate(label, max(1, width-ansi.StringWidth(suffix)), "…") + suffix
}

// Keep the field and clear control stationary while the counts change.
func searchFieldWidth(width int) int {
	return min(widget.MaxInputWidth, max(12, width/2), width)
}

func SearchInputWidth(width int) int {
	return widget.InputTextWidth(searchFieldWidth(width), 0, true)
}

func (m *Frame) SearchBlock(width int) layout.Block {
	key := "proxies.search_placeholder"
	if m.SearchGroup() != "" {
		key = "proxies.search_group_placeholder"
	}
	input := m.Model.Search
	input.Placeholder = m.tr(key)
	field := searchFieldWidth(width)
	if SearchInputWidth(width) < ansi.StringWidth(input.Placeholder) {
		input.Placeholder = m.tr("proxies.search_short")
	}
	b := widget.Input(input, widget.InputOptions{
		ID: "proxies.search", Icons: m.Icons, ClearID: "proxies.clear", Surface: theme.Background,
		Width: field, Focused: m.Focus == "proxies.search",
		Hovered: m.Hover == "proxies.search", Disabled: m.Busy || m.Quitting, Compact: m.SearchRows() == 1,
		ClearFocused: m.Focus == "proxies.clear", ClearHovered: m.Hover == "proxies.clear",
	})
	if room := width - field - 1; room >= 6 {
		b.Lines[len(b.Lines)/2] += " " + theme.Render(layout.Crop(m.searchSummary(room), room), theme.Accent, theme.Background, false)
	}
	return b
}

func (m *Frame) SearchRows() int {
	if m.Height <= CompactMaxHeight {
		return 1
	}
	return 3
}

func (m *Frame) modeRows(width int) int {
	if m.Width >= ModeHeaderMinWidth {
		return 0
	}
	return m.ModeControl().Rows(width)
}

func (m *Frame) FixedRows() int {
	if m.Page != "proxies" {
		return 0
	}
	modeRows := m.modeRows(m.BodyWidth)
	rows, groupRows := 0, 0
	if m.SearchVisible() {
		rows = m.SearchRows()
	}
	if m.narrowGroupLabelVisible() {
		groupRows = 1
	}
	height := m.availableHeight(0) - modeRows
	if height >= rows+groupRows+2 {
		return modeRows + rows + groupRows
	}
	if height >= 3 {
		return modeRows + groupRows
	}
	return modeRows
}

func (m *Frame) SearchFixed() bool {
	rows := m.modeRows(m.BodyWidth)
	if m.narrowGroupLabelVisible() {
		rows++
	}
	return m.SearchVisible() && m.FixedRows() > rows
}

func (m *Frame) FixedToolbar() layout.Block {
	width := m.BodyWidth
	bar := m.ModeToolbar(width)
	if m.SearchFixed() {
		bar.Append(m.SearchBlock(width))
	}
	if m.FixedRows() > len(bar.Lines) && m.narrowGroupLabelVisible() {
		bar.Lines = append(bar.Lines, theme.Render(layout.Pad(m.tr("proxies.search_group", layout.Clean(m.Model.ActiveGroup)), width), theme.Accent, theme.Background, false))
	}
	return bar
}
