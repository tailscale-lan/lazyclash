package proxies

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func navigationFrame(count int) *Frame {
	model := New()
	m := &Frame{Model: &model, Page: "proxies", SnapshotReady: true, Locale: i18n.New(i18n.English),
		Width: 160, Height: 40, WideWidth: 115, BodyWidth: 135, BodyHeight: 35}
	m.Snapshot.Installed, m.Snapshot.Service.Active = true, true
	m.Snapshot.Mode.Actual, m.Snapshot.Mode.Desired = "rule", "rule"
	names := make([]string, count)
	for i := range names {
		names[i] = fmt.Sprintf("Node %05d", count-i)
	}
	m.Snapshot.Groups = []controller.Group{{Name: "MAIN", Type: "Selector", Now: names[0], All: names}}
	m.ExpandGroup("MAIN")
	return m
}

func BenchmarkProxyGridNavigation(b *testing.B) {
	for _, move := range []struct {
		name string
		key  rune
	}{
		{"Right", tea.KeyRight},
		{"Down", tea.KeyDown},
		{"End", tea.KeyEnd},
	} {
		b.Run(move.name, func(b *testing.B) {
			m := navigationFrame(10000)
			key := tea.KeyPressMsg{Code: move.key}
			b.ReportAllocs()
			for b.Loop() {
				m.Focus, m.Scroll = "node.0.5000", 5000
				m.Key(key)
			}
		})
	}
}

func TestGridNavigationUsesFilteredVisualIndexAcrossLayouts(t *testing.T) {
	m := navigationFrame(11)
	m.Model.Sorts["MAIN"] = "name"
	m.Model.Search.SetValue("Node 0000")
	// Nine matches sorted by name, with original IDs 10 through 2.
	m.Focus = "proxies.delay.0.7"
	check := func(key rune, want string) {
		t.Helper()
		before := m.Focus
		handled, _ := m.Key(tea.KeyPressMsg{Code: key})
		if !handled || m.Focus != want {
			t.Fatalf("%s from %s: got %s, want %s", tea.KeyPressMsg{Code: key}.String(), before, m.Focus, want)
		}
	}
	check(tea.KeyRight, "proxies.delay.0.7") // right edge
	check(tea.KeyDown, "node.0.3")
	check(tea.KeyDown, "node.0.2") // one slot on the final row
	check(tea.KeyLeft, "node.0.2")
	check(tea.KeyUp, "node.0.6")
	m.Model.History = []Location{{Group: "PARENT"}}
	m.PrepareResize(80)
	m.Width, m.BodyWidth = 80, 76
	check(tea.KeyRight, "node.0.5")
	check(tea.KeyDown, "node.0.3")
	check(tea.KeyDown, "node.0.2")
	m.Width, m.BodyWidth = 160, 135
	check(tea.KeyUp, "node.0.6")
	check(tea.KeyHome, "group.0")
	check(tea.KeyDown, "node.0.10")
	check(tea.KeyEnd, "node.0.2")
	if m.Model.ActiveGroup != "MAIN" || len(m.Model.History) != 1 || m.Snapshot.Groups[0].Now != "Node 00011" {
		t.Fatal("navigation changed the nested location or current selection")
	}
	m.Focus = "node.0.1"
	if _, ok := m.FocusTarget(); ok {
		t.Fatal("a filtered member retained an actionable target")
	}
	m.Model.SearchReturn = &SearchReturn{Group: "MAIN"}
	m.Model.Search.SetValue("MAIN")
	if m.ListFocusValid() {
		t.Fatal("matching only the group name kept a hidden member focused in a group search")
	}
}

func TestGridNavigationAcrossFoldedAndExpandedGroups(t *testing.T) {
	m := navigationFrame(10)
	m.Snapshot.Groups = append(m.Snapshot.Groups,
		controller.Group{Name: "FOLDED", Type: "Selector", All: []string{"DIRECT"}},
		controller.Group{Name: "LAST", Type: "Selector", All: []string{"C", "B", "A"}})
	m.ExpandGroup("LAST")
	m.Model.Sorts["LAST"] = "delay"
	m.Model.Order["LAST"] = []string{"B", "A", "C"}
	for _, tc := range []struct {
		from, key, want string
	}{
		{"group.1", "up", "node.0.8"},
		{"node.0.9", "down", "group.1"},
		{"proxies.sort.1", "down", "group.2"},
		{"group.2", "up", "group.1"},
		{"group.2", "down", "node.2.1"},
		{"node.2.0", "up", "group.2"},
		{"node.2.1", "down", "node.2.1"},
		{"content", "end", "node.2.0"},
	} {
		body := m.LayoutBody(m.BodyWidth)
		got := body.verticalTarget(listFocus(tc.from), tc.key)
		if got.ID != tc.want {
			t.Fatalf("%s from %s: got %s, want %s", tc.key, tc.from, got.ID, tc.want)
		}
		m.Focus = got.ID
		target, ok := m.FocusTarget()
		if !ok || target.X != got.X || target.Y != got.Y || target.H != got.H {
			t.Fatalf("target for %s disagrees with its logical row: %+v, %+v", tc.want, target, got)
		}
	}
}
