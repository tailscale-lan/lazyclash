package widget

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestSelectSearchKeepsOptionIdentityAndGeometry(t *testing.T) {
	d := Select{Layout: SelectInline, Value: "node-093", SearchPlaceholder: "搜索组内节点…", NoMatches: "未找到匹配的节点"}
	for i := range 120 {
		d.Items = append(d.Items, MenuItem{ID: fmt.Sprintf("node-%03d", i), Label: fmt.Sprintf("节点 HK %03d", i), Suffix: "81ms"})
	}
	for _, y := range []int{2, 21} {
		var m Menu
		d.Show(&m, layout.Region{ID: "trigger", X: 32, Y: y, W: 8, H: 1})
		paint := func() string { return ansi.Strip(m.View(strings.Repeat("\n", 23), 64, 24, 23, false)) }
		screen := paint()
		if !strings.Contains(screen, "81ms") || !strings.Contains(screen, "✓") ||
			m.optionCount != maxSearchRows || m.checkedID() != "node-093" || m.OptionRegion(93).H == 0 {
			t.Fatalf("missing active row in bounded list:\n%s", screen)
		}
		start := m.Bounds()
		_, field, ok := m.SearchField()
		if !ok || field.Y != start.Y+1 {
			t.Fatal("search field left its menu")
		}
		m.Mouse(tea.MouseClickMsg{X: field.X + 2, Y: field.Y, Button: tea.MouseLeft})
		if !m.IsOpen() || m.SelectedItem().ID != "node-093" {
			t.Fatal("clicking the search row chose an item")
		}
		m.SearchInput(tea.PasteMsg{Content: "节点 hk 11"})
		paint()
		filtered := m.Bounds()
		if len(m.Items()) != 10 || m.SelectedItem().ID != "node-110" || filtered.X != start.X || filtered.W != start.W ||
			(filtered.Y > y) != (start.Y > y) || m.checkedID() != "" {
			t.Fatalf("filter changed the anchor or checked value: %+v %+v", start, filtered)
		}
		m.Key(menuSpecial(tea.KeyDown))
		d.Sync(&m)
		paint()
		row := m.OptionRegion(m.SelectedIndex())
		if row.H != 1 || m.SelectedItem().ID != "node-111" {
			t.Fatal("refresh lost pending member")
		}
		result := m.Mouse(tea.MouseClickMsg{X: row.X + 1, Y: row.Y, Button: tea.MouseLeft})
		if result.Action != "node-111" || !result.Closed || m.search != nil {
			t.Fatalf("wrong action: %+v", result)
		}
	}
}

func (m Menu) checkedID() string {
	for _, item := range m.items {
		if item.Checked {
			return item.ID
		}
	}
	return ""
}

func TestSelectSearchLongNamesAndNoResults(t *testing.T) {
	name := strings.Repeat("很长的节点", 18) + " 末尾"
	d := Select{Layout: SelectInline, Value: "raw", SearchPlaceholder: "Search", NoMatches: "No matches",
		Items: []MenuItem{{ID: "raw", Label: name, Suffix: "48ms"}, {ID: "direct", Label: "DIRECT"}}}
	for _, width := range []int{16, 36, 40, 160} {
		var m Menu
		d.Show(&m, layout.Region{ID: "trigger", Y: 9, W: 12, H: 1})
		m.SearchInput(tea.PasteMsg{Content: "末尾"})
		base := strings.Repeat("\n", 15)
		view := m.View(base, width, 16, 15, false)
		if m.SelectedItem().ID != "raw" || !strings.Contains(ansi.Strip(view), "很长") || m.Bounds().W > min(width, 50) {
			t.Fatalf("lost a long member or exceeded width %d:\n%s", width, ansi.Strip(view))
		}
		m.SearchInput(tea.PasteMsg{Content: "x"})
		view = m.View(base, width, 16, 15, false)
		if !strings.Contains(ansi.Strip(view), "No matches") || m.SelectedIndex() != -1 ||
			m.Key(menuSpecial(tea.KeyEnter)).Closed || !m.IsOpen() {
			t.Fatalf("no results accepted at %d", width)
		}
		if _, ok := m.SearchKey(menuSpecial(tea.KeyBackspace)); !ok {
			t.Fatal("editor missed backspace")
		}
		if result := m.Key(menuSpecial(tea.KeyEnter)); result.Action != "raw" {
			t.Fatalf("lost raw identity %+v", result)
		}
	}
}
