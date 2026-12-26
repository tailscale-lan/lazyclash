package widget

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func selectMenuItems() []MenuItem {
	return []MenuItem{{ID: "all", Label: "All"}, {ID: "info", Label: "Info"}, {ID: "warn", Label: "Warn"}, {ID: "error", Label: "Error"}}
}

func TestNerdSelectOptionIconStopsBeforeFrame(t *testing.T) {
	d := Select{Icons: NerdIcons, Value: "current", Items: []MenuItem{
		{ID: "current", Label: "当前选项"}, {ID: "edit", Label: "Edit", Command: true},
	}}
	for _, width := range []int{7, 24} {
		var menu Menu
		d.Show(&menu, layout.Region{W: 6, H: 1})
		rows := strings.Split(ansi.Strip(menu.View("", width, 16, 16, false)), "\n")
		if width == 24 && !strings.Contains(rows[menu.OptionRegion(0).Y], "当前选项 "+NerdIcons.Glyph(IconCheck)+" ") {
			t.Fatal("the longest option needs a gap before its checkmark")
		}
		for i, icon := range []string{IconCheck, IconDetail} {
			hit := menu.OptionRegion(i)
			right := hit.X + hit.W
			if got := ansi.Cut(rows[hit.Y], right-2, right); got != NerdIcons.Glyph(icon)+" " {
				t.Fatalf("width %d: missing icon padding on %q", width, rows[hit.Y])
			}
			for x := right - 2; x <= right; x++ {
				copy := menu
				copy.Mouse(tea.MouseMotionMsg{X: x, Y: hit.Y})
				result := copy.Mouse(tea.MouseClickMsg{X: x, Y: hit.Y, Button: tea.MouseLeft})
				if x == right {
					if result.Closed || copy.hovered != -1 {
						t.Fatal("option captured its frame")
					}
				} else if result.Action != d.Items[i].ID {
					t.Fatalf("width %d: click at %d returned %+v", width, x, result)
				}
			}
		}
	}
}

func TestSelectMenuKeepsCurrentCheckIndependentFromPendingChoice(t *testing.T) {
	items := selectMenuItems()
	var menu Menu
	(Select{Items: items, Value: "info"}).Show(&menu, layout.Region{X: 10, Y: 4, W: 8, H: 1})
	if menu.selected != 1 || !menu.items[1].Checked || items[1].Checked {
		t.Fatal("selection did not focus and check a copied current item")
	}
	menu.Key(menuSpecial(tea.KeyDown))
	for _, mono := range []bool{false, true} {
		view := ansi.Strip(menu.View("", 80, 24, 23, mono))
		if menu.selected != 2 || !strings.Contains(view, "│  Info  ✓│") || !strings.Contains(view, "│› Warn   │") {
			t.Fatalf("moving the cursor changed the current value or lost pending focus:\n%s", view)
		}
	}
	if result := menu.Key(menuSpecial(tea.KeyEnter)); result.Action != "warn" || !result.Closed || menu.open {
		t.Fatalf("confirming did not return the pending value: %+v", result)
	}
}

func TestSelectTriggerAndPopupShareGeometry(t *testing.T) {
	d := Select{Items: []MenuItem{{ID: "auto", Label: "Auto"}, {ID: "en", Label: "English"}, {ID: "zh", Label: "简体中文"}}}
	for i, language := range d.Items {
		d.Value = language.ID
		for _, expanded := range []bool{false, true} {
			value, hit := d.Render("language", ButtonOptions{Focused: true, Surface: theme.Panel}, expanded, 0)
			plain := ansi.Strip(value)
			arrow := "▾"
			if expanded {
				arrow = "▴"
			}
			if hit.W != 14 || ansi.StringWidth(plain) != hit.W || !strings.HasPrefix(ansi.Cut(plain, SelectGutter, hit.W), " "+language.Label) ||
				!strings.HasSuffix(plain, " "+arrow) || strings.Contains(plain, "›") == expanded {
				t.Fatalf("unexpected trigger for %s, expanded=%v: %q", language.ID, expanded, plain)
			}
			for _, right := range []bool{false, true} {
				hit.X, hit.Y, hit.SelectRight = 8, 3, right
				var menu Menu
				d.Show(&menu, hit)
				view := ansi.Strip(menu.View("", 80, 24, 23, true))
				row := strings.Split(view, "\n")[menu.OptionRegion(i).Y]
				if menu.bounds.X != hit.X || menu.bounds.W != 14 || !strings.HasPrefix(ansi.Cut(row, hit.X+3, 80), language.Label) {
					t.Fatalf("popup lost label alignment: %+v vs %+v\n%s", menu.bounds, hit, row)
				}
			}
		}
	}
	for _, right := range []bool{false, true} {
		hit := layout.Region{X: 24, W: 8, SelectRight: right}
		x, w, _ := d.popupGeometry(hit, 80)
		if (right && x+w != hit.X+hit.W) || (!right && x != hit.X) {
			t.Fatalf("popup missed clipped trigger: right=%v x=%d w=%d", right, x, w)
		}
	}
}

func TestSelectFieldLabelAlignsWithFramedPopup(t *testing.T) {
	const width = 17
	for _, plain := range []bool{false, true} {
		d := Select{Layout: SelectField, Value: "selected", Items: []MenuItem{{ID: "selected", Label: "简体中文"}}}
		const inset = 3
		for _, expanded := range []bool{false, true} {
			face, hit := d.Render("field", ButtonOptions{Focused: true, Plain: plain}, expanded, width)
			if hit.W != width || !strings.HasPrefix(ansi.Strip(ansi.Cut(face, inset, width)), "简体中文") ||
				strings.Contains(face, "›") == expanded {
				t.Fatalf("field shifted its label or lost the focus slot: %q", ansi.Strip(face))
			}
			hit.X, hit.Y = 8, 3
			var menu Menu
			d.Show(&menu, hit)
			view := ansi.Strip(menu.View("", 80, 24, 23, plain))
			row := strings.Split(view, "\n")[menu.OptionRegion(0).Y]
			if menu.bounds.X != hit.X || menu.bounds.W != hit.W ||
				!strings.HasPrefix(ansi.Cut(row, hit.X+inset, 80), "简体中文") || !strings.Contains(row, "✓") {
				t.Fatalf("expanded field shifted its label or lost the check: %q", row)
			}
		}
	}
}

func TestNerdSelectArrowKeepsItsColumnWhenExpanded(t *testing.T) {
	const width = 18
	d := Select{Icons: NerdIcons, Layout: SelectField, Value: "selected", Items: []MenuItem{{ID: "selected", Label: "简体中文"}, {ID: "other", Label: "Direct"}}}
	closed, hit := d.Render("field", ButtonOptions{}, false, width)
	closedPlain := ansi.Strip(closed)
	closedArrow := d.Icons.SelectGlyph(IconSelectClosed)
	closedAt := strings.Index(closedPlain, closedArrow)
	if closedAt < 0 {
		t.Fatalf("closed field has no arrow: %q", closedPlain)
	}
	closedCell := ansi.StringWidth(closedPlain[:closedAt])
	hit.X, hit.Y = 8, 3
	var menu Menu
	d.Show(&menu, hit)
	view := strings.Split(ansi.Strip(menu.View("", 80, 24, 23, false)), "\n")
	joined := ansi.Cut(view[hit.Y], hit.X, hit.X+hit.W)
	openArrow := d.Icons.SelectGlyph(IconSelectOpen)
	openAt := strings.Index(joined, openArrow)
	if openAt < 0 {
		t.Fatalf("expanded field has no arrow: %q", joined)
	}
	openCell := ansi.StringWidth(joined[:openAt])
	if openCell != closedCell {
		t.Fatalf("expanded arrow moved from cell %d to %d: closed %q, expanded %q", closedCell, openCell, closedPlain, joined)
	}
}

func TestSelectNarrowFacesKeepTheirArrow(t *testing.T) {
	for _, field := range []SelectLayout{SelectCompact, SelectField, SelectInline} {
		d := Select{Value: "跨区域的长节点名字", Layout: field}
		for width := 1; width <= 12; width++ {
			for _, expanded := range []bool{false, true} {
				face, hit := d.Render("field", ButtonOptions{}, expanded, width)
				arrow := "▾"
				if expanded {
					arrow = "▴"
				}
				if hit.W > width || hit.W != ansi.StringWidth(face) || !strings.Contains(face, arrow) {
					t.Fatalf("layout=%d width=%d: trigger lost its arrow or escaped the row: %q (hit %+v)", field, width, ansi.Strip(face), hit)
				}
				if field != SelectInline && hit.W >= 5 && ansi.Strip(ansi.Cut(face, hit.W-1, hit.W)) != arrow {
					t.Fatalf("layout=%d width=%d: arrow did not stay in its own right-aligned cell: %q", field, width, ansi.Strip(face))
				}
			}
		}
	}
}

func TestPlainSelectBracketsStayPairedWithKeyboardFocus(t *testing.T) {
	for _, kind := range []SelectLayout{SelectCompact, SelectField} {
		d := Select{Value: "DIRECT", Layout: kind}
		for width := 1; width <= 20; width++ {
			for _, expanded := range []bool{false, true} {
				face, hit := d.Render("field", ButtonOptions{Plain: true, Focused: true}, expanded, width)
				plain := ansi.Strip(face)
				if strings.Contains(plain, "[") != strings.Contains(plain, "]") || hit.W > width || hit.W != ansi.StringWidth(plain) {
					t.Fatalf("layout %d, width %d: broken field boundaries %q", kind, width, plain)
				}
				if kind == SelectField && width >= 12 && !expanded && !strings.HasPrefix(plain, "[› DIRECT") {
					t.Fatalf("plain field lost its focus marker or opening bracket: %q", plain)
				}
			}
		}
	}
}

func TestSelectMenuCancellationAndPointerMovementDoNotCommit(t *testing.T) {
	for _, close := range []string{"esc", "tab", "outside"} {
		t.Run(close, func(t *testing.T) {
			var menu Menu
			(Select{Items: selectMenuItems(), Value: "info"}).Show(&menu, layout.Region{X: 10, Y: 4, W: 8, H: 1})
			menu.View("", 80, 24, 23, false)
			pointer := menuRowClick(menu, 3, tea.MouseLeft)
			for _, step := range []struct {
				event tea.MouseMsg
				want  int
			}{
				{tea.MouseMotionMsg(pointer), 1},
				{tea.MouseReleaseMsg(pointer), 1},
				{tea.MouseWheelMsg{X: pointer.X, Y: pointer.Y, Button: tea.MouseWheelUp}, 0},
			} {
				if result := menu.Mouse(step.event); result != (MenuResult{}) || !menu.open || !menu.items[1].Checked || menu.selected != step.want {
					t.Fatalf("%T returned %+v, candidate=%d, want %d", step.event, result, menu.selected, step.want)
				}
			}
			var result MenuResult
			if close == "outside" {
				result = menu.Mouse(tea.MouseClickMsg{X: 79, Y: 23, Button: tea.MouseLeft})
			} else {
				result = menu.Key(menuKey(close))
			}
			if result.Action != "" || !result.Closed || menu.open || !menu.items[1].Checked {
				t.Fatalf("cancel committed or changed the current value: %+v", result)
			}
		})
	}
}

func TestSelectMenuAnchorsBelowOrAboveWithoutMovingPage(t *testing.T) {
	const width, height = 80, 24
	footer := layout.Pad("Ctrl+T Hide bar · q Quit", width)
	base := strings.Repeat(strings.Repeat(" ", width)+"\n", height-1) + footer
	for _, anchor := range []layout.Region{{X: 10, Y: 4, W: 8, H: 1}, {X: 72, Y: 20, W: 8, H: 1}} {
		var menu Menu
		(Select{Items: selectMenuItems(), Value: "error"}).Show(&menu, anchor)
		view := menu.View(base, width, height, height-1, false)
		assertMenuCanvas(t, view, width, height)
		if anchor.Y < 10 && menu.bounds.Y != anchor.Y+anchor.H {
			t.Fatalf("menu did not open below its trigger: %+v", menu.bounds)
		}
		if anchor.Y > 10 && menu.bounds.Y+menu.bounds.H > anchor.Y {
			t.Fatalf("menu did not flip above the low trigger: %+v", menu.bounds)
		}
		if got := strings.Split(view, "\n")[height-1]; got != footer {
			t.Fatal("selection popup changed the footer")
		}
		for y, row := range strings.Split(view, "\n") {
			if y < menu.bounds.Y || y >= menu.bounds.Y+menu.bounds.H {
				if row != strings.Split(base, "\n")[y] {
					t.Fatalf("popup changed page row %d outside its bounds", y)
				}
			}
		}
	}
}

func TestSelectMenuResizeKeepsCurrentAndCursorVisible(t *testing.T) {
	var menu Menu
	(Select{Items: selectMenuItems(), Value: "info"}).Show(&menu, layout.Region{X: 70, Y: 20, W: 8, H: 1})
	menu.Key(menuSpecial(tea.KeyEnd))
	for _, size := range [][2]int{{80, 24}, {40, 16}, {24, 7}, {8, 4}, {3, 2}, {1, 1}, {80, 24}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			menu.SetAnchor(layout.Region{X: size[0] - 8, Y: size[1] / 2, W: 8, H: 1})
			view := menu.View("", size[0], size[1], size[1], false)
			assertMenuCanvas(t, view, size[0], size[1])
			bounds := menu.bounds
			if bounds.X < 0 || bounds.Y < 0 || bounds.X+bounds.W > size[0] || bounds.Y+bounds.H > size[1] {
				t.Fatalf("resized menu left the terminal: %+v", bounds)
			}
			rows := menu.optionCount
			if menu.selected != 3 || !menu.items[1].Checked || menu.selected < menu.offset || menu.selected >= menu.offset+rows {
				t.Fatalf("resize lost current or pending choice: selected=%d offset=%d rows=%d", menu.selected, menu.offset, rows)
			}
			if size[0] >= 8 && !strings.Contains(ansi.Strip(view), "Err") {
				t.Fatalf("resize hid the pending last value:\n%s", ansi.Strip(view))
			}
			click := menuRowClick(menu, menu.selected-menu.offset, tea.MouseLeft)
			copy := menu
			if result := copy.Mouse(click); result.Action != "error" || !result.Closed {
				t.Fatalf("resized pending value was not clickable: %+v", result)
			}
		})
	}
}

func TestSelectMenuUnavailableCurrentFallsBackToAvailableCursor(t *testing.T) {
	items := selectMenuItems()
	items[1].DisabledReason = "Unavailable"
	var menu Menu
	(Select{Items: items, Value: "info"}).Show(&menu, layout.Region{H: 1})
	if menu.selected != 0 || !menu.items[1].Checked {
		t.Fatal("disabled current value became actionable or lost its check")
	}
	(Select{Items: nil, Value: "info"}).Show(&menu, layout.Region{H: 1})
	if menu.open {
		t.Fatal("empty selection menu opened")
	}
}

func TestSelectCommandHasNoValueCheck(t *testing.T) {
	d := Select{Layout: SelectField, Value: "direct", Items: []MenuItem{
		{ID: "direct", Label: "Direct"},
		{ID: "configure", Label: "Configure…", Command: true},
	}}
	var m Menu
	d.Show(&m, layout.Region{W: 18, H: 1})
	m.Key(menuSpecial(tea.KeyEnd))
	view := ansi.Strip(m.View("", 32, 12, 12, false))
	if strings.Count(view, "✓") != 1 || !strings.Contains(view, "› Configure…") || !strings.Contains(view, "❯") || !m.Items()[0].Checked {
		t.Fatalf("command mixed with choices:\n%s", view)
	}
	if got := m.Key(menuSpecial(tea.KeyEnter)); got.Action != "configure" || !got.Closed {
		t.Fatal("command did not dispatch", got)
	}
}

func TestSelectLayoutsKeepOneFocusAndStableTargets(t *testing.T) {
	for _, kind := range []SelectLayout{SelectCompact, SelectField, SelectInline} {
		d := Select{Layout: kind, Value: "warn", Items: selectMenuItems()}
		for _, plain := range []bool{false, true} {
			o := ButtonOptions{Surface: theme.Panel, Focused: true, Plain: plain}
			face, hit := d.Render("test", o, false, 21)
			open, other := d.Render("test", o, true, 21)
			if hit != other || hit.W != ansi.StringWidth(face) || !strings.Contains(face, "›") || strings.Contains(open, "›") || !strings.Contains(open, "▴") {
				t.Fatalf("layout %d lost focus or moved trigger: %q -> %q", kind, ansi.Strip(face), ansi.Strip(open))
			}
			for _, o := range []ButtonOptions{{Busy: true}, {Disabled: true}} {
				if _, off := d.Render("test", o, false, 21); off.H != 0 {
					t.Fatalf("inactive layout %d still accepts clicks", kind)
				}
			}
		}
	}
}

func TestSelectHoverNeverChangesWhatEnterConfirms(t *testing.T) {
	var m Menu
	d := Select{Items: selectMenuItems(), Value: "info"}
	d.Show(&m, layout.Region{X: 5, Y: 3, W: 12, H: 1})
	m.Key(menuSpecial(tea.KeyDown))
	draw := func() string { return m.View("", 80, 24, 23, true) }
	before := draw()
	pointer := tea.MouseMotionMsg(menuRowClick(m, 3, tea.MouseLeft))
	m.Mouse(pointer)
	d.Sync(&m)
	after := draw()
	if m.selected != 2 || before == after || ansi.Strip(before) != ansi.Strip(after) {
		t.Fatal("hover should affect styling alone, including after a refresh")
	}
	copy := m
	if got := copy.Key(menuSpecial(tea.KeyEnter)); got.Action != "warn" {
		t.Fatalf("Enter committed the hovered row: %+v", got)
	}
	copy = m
	if got := copy.Mouse(tea.MouseClickMsg(pointer)); got.Action != "error" {
		t.Fatalf("click did not commit the hovered row: %+v", got)
	}
	m.Mouse(tea.MouseMotionMsg{X: m.bounds.X, Y: pointer.Y})
	if draw() != before {
		t.Fatal("moving onto the frame retained a stale hover")
	}
	m.Mouse(pointer)
	m.Key(menuSpecial(tea.KeyUp))
	if draw() == after || m.hovered >= 0 || m.selected != 1 {
		t.Fatal("keyboard navigation did not clear hover")
	}
	m.Mouse(pointer)
	d.Items[3], d.Items[0] = d.Items[0], d.Items[3]
	d.Sync(&m)
	if m.hovered >= 0 || m.SelectedItem().ID != "info" {
		t.Fatal("refresh left a stale hover or moved the keyboard candidate")
	}
}
