package widget

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func testMenuItems() []MenuItem {
	return []MenuItem{
		{ID: "apply", Label: "Use profile"},
		{ID: "update", Label: "Update", DisabledReason: "Update in progress"},
		{ID: "rename", Label: "Rename"},
		{ID: "delete", Label: "Delete", Danger: true},
	}
}

func menuRowClick(m Menu, row int, button tea.MouseButton) tea.MouseClickMsg {
	padding := 0
	if m.framed {
		padding = 1
	}
	return tea.MouseClickMsg{X: m.bounds.X + padding, Y: m.optionY + row, Button: button}
}

func TestIconAnchoredActionMenuKeepsBoundsWithoutSelectState(t *testing.T) {
	items := []MenuItem{{ID: "edit", Label: "编辑网站"}, {ID: "remove", Label: "删除网站"}}
	var m Menu
	anchor := layout.Region{ID: "website", X: 10, Y: 3, W: 4, H: 1}
	m.ShowAtIcon(items, anchor)
	if !m.IsAnchored() || m.HasSelect() || m.SelectOpen(anchor.ID) || m.SelectedItem().ID != "edit" {
		t.Fatal("icon popup is not an anchored action menu")
	}
	width := ansi.StringWidth(items[0].Label) + 7
	for _, pos := range []struct {
		x, y, popupX, popupY int
	}{{10, 3, 12, 4}, {38, 16, 40 - width, 12}} {
		anchor.X, anchor.Y = pos.x, pos.y
		m.SetAnchor(anchor)
		view := ansi.Strip(m.View("", 40, 20, 19, false))
		if m.bounds != (layout.Region{X: pos.popupX, Y: pos.popupY, W: width, H: 4}) {
			t.Fatalf("action popup drifted from anchor %+v: %+v", anchor, m.bounds)
		}
		if !strings.Contains(view, "› 编辑网站") || strings.Contains(view, "✓") {
			t.Fatal("action popup must show focus but no selected value")
		}
		remove := m.OptionRegion(1)
		click := tea.MouseClickMsg{X: remove.X + 2, Y: remove.Y, Button: tea.MouseLeft}
		copy := m
		if result := copy.Mouse(click); result != (MenuResult{Action: "remove", Closed: true}) {
			t.Fatalf("action hit did not follow its flipped popup: %+v", result)
		}
	}
}

func TestActionMenuRendersOptionalNerdIcons(t *testing.T) {
	var m Menu
	m.Show([]MenuItem{{ID: "edit", Label: "编辑", Icon: IconConfig}, {ID: "delete", Label: "删除", Icon: IconClose, Danger: true}}, 0, 0)
	m.Icons = NerdIcons
	view := ansi.Strip(m.View("", 40, 10, 10, false))
	for _, icon := range []string{NerdIcons.Glyph(IconConfig), NerdIcons.Glyph(IconClose)} {
		if !strings.Contains(view, icon) {
			t.Fatalf("menu omitted Nerd icon %q from %q", icon, view)
		}
	}
	if strings.Contains(view, IconConfig) || strings.Contains(view, IconClose) {
		t.Fatalf("menu leaked basic icon keys: %q", view)
	}
}

func TestActionMenuKeyboardSkipsDisabledItemsAndReturnsAction(t *testing.T) {
	var m Menu
	items := testMenuItems()
	m.Show(items, 10, 10)
	items[0].ID = "changed outside menu"
	if m.selected != 0 {
		t.Fatal("menu did not select its first available action")
	}
	m.Key(menuSpecial(tea.KeyDown))
	if m.items[m.selected].ID != "rename" {
		t.Fatal("Down did not skip disabled Update")
	}
	m.Key(menuSpecial(tea.KeyUp))
	if m.items[m.selected].ID != "apply" {
		t.Fatal("Up did not skip disabled Update")
	}
	m.Key(menuSpecial(tea.KeyUp))
	if m.items[m.selected].ID != "delete" {
		t.Fatal("Up did not wrap to the last available action")
	}
	m.Key(menuSpecial(tea.KeyHome))
	if result := m.Key(tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true}); result != (MenuResult{}) || !m.open || m.SelectedItem().ID != "apply" {
		t.Fatalf("holding Enter accepted or moved the pending selection: %+v", result)
	}
	if result := m.Key(menuSpecial(tea.KeyEnter)); result.Action != "apply" || !result.Closed || m.open {
		t.Fatalf("selection did not return a stable action and close: %+v", result)
	}
	if result := m.Key(menuSpecial(tea.KeyEnter)); result != (MenuResult{}) {
		t.Fatal("closed menu accepted another action")
	}
}

func TestActionMenuOwnsKeyboardAndDismissesWithoutActivation(t *testing.T) {
	for _, closeKey := range []tea.KeyPressMsg{
		menuSpecial(tea.KeyEscape), menuSpecial(tea.KeyTab), {Code: tea.KeyTab, Mod: tea.ModShift},
	} {
		var m Menu
		m.Show(testMenuItems(), 0, 0)
		for _, globalKey := range []string{"q", "1", "a", "s"} {
			if result := m.Key(menuKey(globalKey)); result != (MenuResult{}) || !m.open {
				t.Fatalf("global key %q escaped or activated the menu: %+v", globalKey, result)
			}
		}
		if result := m.Key(closeKey); result.Action != "" || !result.Closed || m.open {
			t.Fatalf("%s did not close without action: %+v", closeKey, result)
		}
	}
}

func TestActionMenuDisabledItemsCannotBeSelected(t *testing.T) {
	var m Menu
	m.Show([]MenuItem{{ID: "delete", Label: "Delete", DisabledReason: "Current profile"}}, 0, 0)
	view := m.View("", 80, 10, 10, false)
	if !strings.Contains(ansi.Strip(view), "Delete · Current profile") || m.selected != -1 {
		t.Fatal("disabled action lost its explanation or became selected")
	}
	for _, msg := range []tea.KeyPressMsg{menuSpecial(tea.KeyDown), menuSpecial(tea.KeyUp), menuSpecial(tea.KeyHome), menuSpecial(tea.KeyEnd), menuSpecial(tea.KeyEnter)} {
		if result := m.Key(msg); result.Action != "" || !m.open || m.selected != -1 {
			t.Fatal("keyboard activated a disabled item", result)
		}
	}
	if result := m.Mouse(menuRowClick(m, 0, tea.MouseLeft)); result.Action != "" || !m.open {
		t.Fatal("mouse activated a disabled item", result)
	}
}

func TestActionMenuMouseHoverReleaseAndClick(t *testing.T) {
	var m Menu
	m.Show(testMenuItems(), 5, 4)
	m.View("", 80, 20, 20, false)
	disabled := menuRowClick(m, 1, tea.MouseLeft)
	if result := m.Mouse(disabled); result.Action != "" || !m.open || m.selected != 0 {
		t.Fatal("disabled mouse target changed selection or ran an action")
	}
	delete := menuRowClick(m, 3, tea.MouseLeft)
	if result := m.Mouse(tea.MouseMotionMsg(delete)); result.Action != "" || !m.open || m.items[m.selected].ID != "delete" {
		t.Fatal("hover did not select without activating")
	}
	if result := m.Mouse(tea.MouseReleaseMsg(delete)); result.Action != "" || !m.open {
		t.Fatal("release activated the hovered item")
	}
	if result := m.Mouse(delete); result.Action != "delete" || !result.Closed || m.open {
		t.Fatalf("left click did not return selected action: %+v", result)
	}
}

func TestActionMenuOutsideClickOnlyDismisses(t *testing.T) {
	for _, button := range []tea.MouseButton{tea.MouseLeft, tea.MouseRight} {
		var m Menu
		m.Show(testMenuItems(), 5, 4)
		m.View("", 80, 20, 20, false)
		if result := m.Mouse(tea.MouseClickMsg{X: 79, Y: 19, Button: button}); result.Action != "" || !result.Closed || m.open {
			t.Fatalf("outside %s click did not dismiss without action: %+v", button, result)
		}
	}
}

func TestActionMenuWheelOnlyMovesInsideMenu(t *testing.T) {
	var m Menu
	m.Show(testMenuItems(), 5, 4)
	m.View("", 80, 20, 20, false)
	m.Mouse(tea.MouseWheelMsg{X: 79, Y: 19, Button: tea.MouseWheelDown})
	if m.selected != 0 {
		t.Fatal("wheel outside the popup scrolled menu selection")
	}
	m.Mouse(tea.MouseWheelMsg{X: m.bounds.X + 1, Y: m.bounds.Y + 1, Button: tea.MouseWheelDown})
	if m.items[m.selected].ID != "rename" {
		t.Fatal("wheel inside the popup failed to skip a disabled item")
	}
}

func TestActionMenuClampsToWindowAndKeepsSelectionVisible(t *testing.T) {
	for _, size := range [][2]int{{160, 40}, {80, 24}, {24, 7}, {8, 4}, {3, 2}, {1, 1}} {
		for _, anchor := range [][2]int{{0, 0}, {size[0] - 1, size[1] - 1}, {-100, -100}, {1000, 1000}} {
			var m Menu
			m.Show(testMenuItems(), anchor[0], anchor[1])
			view := m.View("", size[0], size[1], size[1], false)
			assertMenuCanvas(t, view, size[0], size[1])
			if m.bounds.X < 0 || m.bounds.Y < 0 || m.bounds.X+m.bounds.W > size[0] || m.bounds.Y+m.bounds.H > size[1] {
				t.Fatalf("menu escaped %v at %v: %+v", size, anchor, m.bounds)
			}
			m.Key(menuSpecial(tea.KeyEnd))
			view = m.View("", size[0], size[1], size[1], false)
			assertMenuCanvas(t, view, size[0], size[1])
			if size[0] >= 8 && !strings.Contains(ansi.Strip(view), "Del") {
				t.Fatalf("selected last item is not visible in %v", size)
			}
			m.Key(menuSpecial(tea.KeyHome))
			view = m.View("", size[0], size[1], size[1], false)
			if size[0] >= 24 && !strings.Contains(ansi.Strip(view), "Use profile") {
				t.Fatalf("selected first item is not visible in %v", size)
			}
		}
	}
}

func TestActionMenuEmptyAndZeroSizedWindows(t *testing.T) {
	var m Menu
	m.Show(nil, 0, 0)
	if m.open || m.View("unchanged", 20, 10, 10, false) != "unchanged" {
		t.Fatal("empty menu obscured the page")
	}
	m.Show(testMenuItems(), 0, 0)
	for _, size := range [][2]int{{0, 10}, {10, 0}, {-1, -1}} {
		if actual := m.View("", size[0], size[1], size[1], false); actual != "" {
			t.Fatal("zero-size canvas produced content")
		}
	}
}

func TestActionMenuPreservesFooterWhenAnchoredAtBottom(t *testing.T) {
	for _, height := range []int{18, 24, 40} {
		const width = 80
		footer := layout.Pad("Ctrl+T Hide bar · q Quit", width)
		base := strings.Repeat(strings.Repeat(" ", width)+"\n", height-1) + footer
		var menu Menu
		menu.Show(testMenuItems(), width-1, height-1)
		view := menu.View(base, width, height, height-1, false)
		assertMenuCanvas(t, view, width, height)
		if menu.bounds.Y+menu.bounds.H > height-1 {
			t.Fatalf("menu overlaps the footer: %+v", menu.bounds)
		}
		if got := strings.Split(view, "\n")[height-1]; got != footer {
			t.Fatalf("menu changed the footer: %q", ansi.Strip(got))
		}
		menu.Key(menuSpecial(tea.KeyEnd))
		menu.View(base, width, height, height-1, false)
		if result := menu.Mouse(menuRowClick(menu, menu.selected-menu.offset, tea.MouseLeft)); result.Action != "delete" {
			t.Fatalf("clamped last action is not clickable: %+v", result)
		}
	}
}

func TestActionMenuItemUpdatesPreserveSelectionAndSkipNewlyDisabledActions(t *testing.T) {
	var m Menu
	m.Show(testMenuItems(), 0, 0)
	m.Key(menuSpecial(tea.KeyDown))
	m.SetItems([]MenuItem{{ID: "rename", Label: "Rename"}, {ID: "apply", Label: "Use profile"}})
	if m.selected != 0 || m.items[m.selected].ID != "rename" {
		t.Fatal("item reorder changed the selected action's identity")
	}
	m.SetItems([]MenuItem{{ID: "rename", Label: "Rename", DisabledReason: "Unavailable"}, {ID: "apply", Label: "Use profile"}})
	if m.selected != 1 {
		t.Fatal("newly disabled selection did not move to an available action")
	}
	m.SetItems([]MenuItem{{ID: "apply", Label: "Use profile", DisabledReason: "Unavailable"}})
	if m.selected != -1 || m.Key(menuSpecial(tea.KeyEnter)).Action != "" {
		t.Fatal("a fully disabled updated menu retained an actionable selection")
	}
	m.SetItems(nil)
	if m.open {
		t.Fatal("empty updated menu did not close")
	}
}

func TestActionMenuDestructiveSelectionKeepsAnIndependentFocusMarker(t *testing.T) {
	var menu Menu
	menu.Show(testMenuItems(), 5, 4)
	menu.View("", 80, 24, 24, false)
	before := menu.bounds
	menu.Key(menuSpecial(tea.KeyEnd))
	view := menu.View("", 80, 24, 24, false)
	if menu.bounds != before || menu.items[menu.selected].ID != "delete" {
		t.Fatal("moving focus to Delete changed the menu geometry or selection")
	}
	if !strings.Contains(view, theme.Render("› ", theme.Focus, theme.SelectionBackground, false)) {
		t.Fatal("the destructive label color replaced the focus marker color")
	}
	label := layout.Pad("Delete", menu.bounds.W-4)
	if !strings.Contains(view, theme.Render(label, theme.Error, theme.SelectionBackground, false)) {
		t.Fatal("Delete lost its destructive text color when focused")
	}
	click := menuRowClick(menu, 3, tea.MouseLeft)
	click.X = menu.bounds.X + menu.bounds.W - 2
	if result := menu.Mouse(click); result.Action != "delete" || !result.Closed {
		t.Fatal("the last painted menu-item cell did not activate Delete", result)
	}
}

func assertMenuCanvas(t *testing.T, value string, width, height int) {
	t.Helper()
	lines := strings.Split(value, "\n")
	if len(lines) > height {
		t.Fatalf("%dx%d: got %d lines", width, height, len(lines))
	}
	for i, line := range lines {
		if w := ansi.StringWidth(line); w > width {
			t.Fatalf("%dx%d: line %d width %d: %q", width, height, i, w, ansi.Strip(line))
		}
	}
}

func menuKey(value string) tea.KeyPressMsg {
	r := []rune(value)
	code := rune(0)
	if len(r) > 0 {
		code = r[0]
	}
	return tea.KeyPressMsg{Code: code, Text: value}
}

func menuSpecial(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code} }
