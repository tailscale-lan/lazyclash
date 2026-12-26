package widget

import (
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func selectEdgeCell(screen string, x, y int) string {
	line := strings.Split(screen, "\n")[y]
	return ansi.Strip(layout.Slice(line, x, x+1))
}

func TestSelectScrollbarTracksOptionsAndUsesSharedClickMapping(t *testing.T) {
	var items []MenuItem
	for i := range 12 {
		items = append(items, MenuItem{ID: strconv.Itoa(i), Label: "节点 " + strconv.Itoa(i)})
	}
	d := Select{Value: "11", Items: items, Layout: SelectField}
	anchor := layout.Region{ID: "selector", X: 3, W: 16, H: 1}
	var m Menu
	d.Show(&m, anchor)
	check := func(wantRail string, wantOffset int) string {
		t.Helper()
		screen := m.View("", 24, 7, 7, true)
		assertMenuCanvas(t, screen, 24, 7)
		right := m.bounds.X + m.bounds.W - 1
		var rail strings.Builder
		for row := range m.optionCount {
			rail.WriteString(selectEdgeCell(screen, right, m.optionY+row))
			if region := m.OptionRegion(m.offset + row); region.X != anchor.X+1 || region.W != anchor.W-2 || region.Y != m.optionY+row {
				t.Fatalf("option %d hit geometry changed: %+v", m.offset+row, region)
			}
		}
		if m.bounds.X != anchor.X || m.bounds.W != anchor.W || m.optionY != anchor.Y+anchor.H ||
			rail.String() != wantRail || m.offset != wantOffset || strings.ContainsAny(ansi.Strip(screen), "↑↓") {
			t.Fatalf("offset=%d rail=%q bounds=%+v\n%s", m.offset, rail.String(), m.bounds, screen)
		}
		return screen
	}
	m.Key(menuSpecial(tea.KeyHome))
	check("┃┃┃│││", 0)
	for range 7 {
		m.Key(menuSpecial(tea.KeyDown))
	}
	check("│┃┃┃││", 2)
	if wanted := m.selected; wanted != 7 {
		t.Fatalf("keyboard selected %d, want 7", wanted)
	}
	frame := tea.MouseClickMsg{X: m.bounds.X + m.bounds.W - 1, Y: m.optionY, Button: tea.MouseLeft}
	m.Mouse(tea.MouseMotionMsg(frame))
	if result := m.Mouse(frame); result != (MenuResult{}) || m.selected != 0 || m.offset != 0 || !m.open {
		t.Fatalf("rail click did not jump to the first page: %+v, selected %d, offset %d", result, m.selected, m.offset)
	}
	bottom := tea.MouseClickMsg{X: frame.X, Y: m.optionY + m.optionCount - 1, Button: tea.MouseLeft}
	if result := m.Mouse(bottom); result != (MenuResult{}) || m.selected != 6 || m.offset != 6 || !m.open {
		t.Fatalf("rail click did not jump to the last page: %+v, selected %d, offset %d", result, m.selected, m.offset)
	}
	m.Key(menuSpecial(tea.KeyHome))
	m.offset = 0
	for range 7 {
		m.Key(menuSpecial(tea.KeyDown))
	}
	m.Mouse(tea.MouseWheelMsg{X: frame.X, Y: frame.Y, Button: tea.MouseWheelDown})
	check("│┃┃┃││", 3)
	m.Key(menuSpecial(tea.KeyEnd))
	screen := check("│││┃┃┃", 6)
	checked := m.OptionRegion(11)
	line := strings.Split(screen, "\n")[checked.Y]
	option := ansi.Strip(layout.Slice(line, checked.X, checked.X+checked.W))
	if !strings.Contains(option, "节点 11") || !strings.Contains(option, "✓") || !strings.Contains(option, "›") {
		t.Fatalf("rail displaced the option name, cursor, or check: %q", option)
	}
	if result := m.Mouse(tea.MouseClickMsg{X: checked.X, Y: checked.Y, Button: tea.MouseLeft}); result.Action != "11" {
		t.Fatalf("option click no longer commits the same item: %+v", result)
	}
}

func TestSelectReturnsBothBorderRowsToShortLists(t *testing.T) {
	d := Select{Items: selectMenuItems(), Value: "info"}
	for _, y := range []int{0, 4} {
		var m Menu
		d.Show(&m, layout.Region{X: 1, Y: y, W: 12, H: 1})
		screen := m.View("", 24, 5, 5, true)
		if !m.framed || m.bounds.H != 4 || m.optionCount != 4 || m.optionY != m.bounds.Y ||
			(y == 0 && m.optionY != 1) || (y == 4 && m.optionY != 0) {
			t.Fatalf("four choices must fit on four rows at y=%d: %+v\n%s", y, m.bounds, screen)
		}
		for i, item := range d.Items {
			r := m.OptionRegion(i)
			if r.Y != m.optionY+i || selectEdgeCell(screen, r.X-1, r.Y) != "│" || selectEdgeCell(screen, r.X+r.W, r.Y) != "│" {
				t.Fatalf("missing side borders at option %d: %+v\n%s", i, r, screen)
			}
			copy := m
			if result := copy.Mouse(tea.MouseClickMsg{X: r.X, Y: r.Y, Button: tea.MouseLeft}); result.Action != item.ID {
				t.Fatalf("clicked %q, got %+v", item.ID, result)
			}
		}
	}
}

func TestSelectScrollbarSkipsLongNameDetailsAboveAndBelow(t *testing.T) {
	d := Select{
		Value: "long", Layout: SelectField,
		Items: []MenuItem{{ID: "long", Label: strings.Repeat("很长的名称", 30)}},
	}
	for i := range 20 {
		d.Items = append(d.Items, MenuItem{ID: strconv.Itoa(i), Label: "Short"})
	}
	for _, y := range []int{1, 18} {
		var m Menu
		d.Show(&m, layout.Region{ID: "selector", X: 5, Y: y, W: 12, H: 1})
		screen := m.View("", 24, 21, 21, true)
		right := m.bounds.X + m.bounds.W - 1
		if len(m.detail.lines) < 2 || m.detail.maxOffset == 0 || m.optionCount >= len(d.Items) ||
			(m.bounds.Y < y) != (y == 18) || selectEdgeCell(screen, right, m.optionY) != "┃" {
			t.Fatalf("did not exercise an overflowing dropdown with details at y=%d\n%s", y, screen)
		}
		for row := m.bounds.Y; row < m.bounds.Y+m.bounds.H; row++ {
			if row >= m.optionY && row < m.optionY+m.optionCount {
				continue
			}
			if cell := selectEdgeCell(screen, right, row); cell != "│" {
				t.Fatalf("rail leaked outside option rows (terminal row %d): %q", row, cell)
			}
		}
		optionY := m.optionY
		m.Key(menuSpecial(tea.KeyPgDown))
		paged := m.View("", 24, 21, 21, true)
		if m.detail.offset == 0 || m.selected != 0 || m.optionY != optionY || selectEdgeCell(paged, right, m.optionY) != "┃" {
			t.Fatal("paging the details changed the list offset or rail")
		}
	}
}

func TestScrollbarLeavesFittingAndUnframedSelectsAndActionMenusUnchanged(t *testing.T) {
	items := []MenuItem{{ID: "a", Label: "One"}, {ID: "b", Label: "Two"}, {ID: "c", Label: "Three"}}
	d := Select{Value: "a", Items: items}
	var m Menu
	d.Show(&m, layout.Region{ID: "dropdown", W: 6, H: 1})
	view := ansi.Strip(m.View("", 24, 9, 9, true))
	if !m.framed || m.optionCount != len(items) || strings.ContainsAny(view, "┃↑↓") ||
		!strings.Contains(view, "›") || !strings.Contains(view, "✓") {
		t.Fatalf("small dropdown changed geometry or drew an unnecessary rail: %s", view)
	}
	view = ansi.Strip(m.View("", 6, 2, 2, true))
	if m.framed || m.optionCount != 1 || strings.ContainsAny(view, "│┃") ||
		!strings.Contains(view, "›") || !strings.Contains(view, "✓") {
		t.Fatalf("frameless fallback lost a cursor/checkmark cell to the rail: %s", view)
	}
	m.Show(append(items, items...), 0, 0)
	view = ansi.Strip(m.View("", 24, 5, 5, true))
	if !m.framed || !strings.Contains(view, "↓") || strings.Contains(view, "┃") {
		t.Fatalf("action menu lost its existing edge marks or drew a rail: %s", view)
	}
}

func TestSelectNavigationStopsAtEndsEvenWhenAllOptionsFit(t *testing.T) {
	items := []MenuItem{
		{ID: "disabled-first", Label: "Off", DisabledReason: "Unavailable"},
		{ID: "first", Label: "A"},
		{ID: "disabled-middle", Label: "Off", DisabledReason: "Unavailable"},
		{ID: "last", Label: "B"},
		{ID: "disabled-last", Label: "Off", DisabledReason: "Unavailable"},
	}
	for _, tc := range []struct {
		name          string
		width, height int
		selector      bool
		overflow      bool
		framed        bool
	}{
		{"framed overflow", 40, 5, true, true, true},
		{"frameless overflow", 10, 2, true, true, false},
		{"fitting dropdown", 40, 14, true, false, true},
		{"overflowing action menu", 40, 5, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var m Menu
			if tc.selector {
				(Select{Items: items, Value: "last"}).Show(&m, layout.Region{W: tc.width, H: 1})
			} else {
				m.Show(items, 0, 0)
			}
			redraw := func() { m.View("", tc.width, tc.height, tc.height, true) }
			redraw()
			if m.framed != tc.framed || (m.optionCount < len(items)) != tc.overflow {
				t.Fatalf("wrong test geometry: framed=%v, option rows=%d", m.framed, m.optionCount)
			}
			upAtFirst, downAtLast := "last", "first"
			if tc.selector {
				upAtFirst, downAtLast = "first", "last"
			}
			selected := func(want string) {
				t.Helper()
				redraw()
				if got := m.SelectedItem().ID; got != want || m.OptionRegion(m.selected).H == 0 {
					t.Fatalf("selected=%q (want %q), option range=[%d,%d)", got, want, m.offset, m.offset+m.optionCount)
				}
			}
			key := func(code rune) { m.Key(menuSpecial(code)) }
			wheel := func(direction tea.MouseButton) {
				t.Helper()
				pointer := m.OptionRegion(m.selected)
				if result := m.Mouse(tea.MouseWheelMsg{X: pointer.X, Y: pointer.Y, Button: direction}); result != (MenuResult{}) {
					t.Fatalf("wheel unexpectedly opened or closed a selection: %+v", result)
				}
			}
			key(tea.KeyHome)
			selected("first")
			key(tea.KeyUp)
			selected(upAtFirst)
			key(tea.KeyHome)
			selected("first")
			wheel(tea.MouseWheelUp)
			selected(upAtFirst)

			key(tea.KeyEnd)
			selected("last")
			key(tea.KeyDown)
			selected(downAtLast)
			key(tea.KeyEnd)
			selected("last")
			wheel(tea.MouseWheelDown)
			selected(downAtLast)

			key(tea.KeyHome)
			selected("first")
			key(tea.KeyDown)
			selected("last") // The disabled middle item does not trap navigation.
			m.Mouse(tea.MouseWheelMsg{X: m.bounds.X + m.bounds.W, Y: m.optionY, Button: tea.MouseWheelUp})
			selected("last") // A wheel event outside the popup is ignored.
			wheel(tea.MouseWheelUp)
			selected("first")
			key(tea.KeyEnd)
			selected("last")
			if result := m.Key(menuSpecial(tea.KeyEnter)); result != (MenuResult{Action: "last", Closed: true}) {
				t.Fatalf("out-of-range navigation changed what Enter confirms: %+v", result)
			}
		})
	}
}
