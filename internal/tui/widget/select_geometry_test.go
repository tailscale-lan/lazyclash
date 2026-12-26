package widget

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestSelectLongNamesKeepCompactTriggerAndStableOptionRows(t *testing.T) {
	prefix := strings.Repeat("跨区域", 8)
	d := Select{Value: "short", Items: []MenuItem{
		{ID: "short", Label: "Auto"},
		{ID: "a", Label: prefix + "上海"},
		{ID: "b", Label: prefix + "南京"},
	}}
	_, trigger := d.Render("group", ButtonOptions{}, false, 0)
	trigger.X, trigger.Y = 50, 2
	var m Menu
	d.Show(&m, trigger)
	full := ansi.Strip(m.View("", 160, 24, 23, true))
	if trigger.W != 48+SelectGutter || m.bounds.W != ansi.StringWidth(d.Items[2].Label)+6 ||
		!strings.Contains(full, d.Items[1].Label) || !strings.Contains(full, d.Items[2].Label) {
		t.Fatalf("wide popup did not reveal both full names independently of trigger width: %+v / %+v", trigger, m.bounds)
	}
	for _, y := range []int{2, 20} {
		trigger.X, trigger.Y = 3, y
		m.SetAnchor(trigger)
		m.Key(menuSpecial(tea.KeyHome))
		m.View("", 29, 23, 22, true)
		firstY := m.optionY
		for i := 1; i < len(d.Items); i++ {
			target := tea.MouseClickMsg{X: m.bounds.X + 2, Y: firstY + i, Button: tea.MouseLeft}
			m.Mouse(tea.MouseMotionMsg(target))
			m.View("", 29, 23, 22, true)
			if m.selected != i-1 || m.optionY != firstY {
				t.Fatal("hover moved the keyboard choice or the option rows")
			}
			copy := m
			if result := copy.Mouse(target); result.Action != d.Items[i].ID {
				t.Fatalf("click did not choose the pointed option: %+v", result)
			}
			m.Key(menuSpecial(tea.KeyDown))
			view := ansi.Strip(m.View("", 29, 23, 22, true))
			if m.optionY != firstY || m.optionCount != len(d.Items) || m.selected != i ||
				!strings.Contains(view, d.Items[i].Label[len(prefix):]) || strings.Join(m.detail.lines, "") != d.Items[i].Label {
				t.Fatalf("browsing failed to display the selected full label or moved its target at y=%d:\n%s", y, view)
			}
			copy = m
			target.Y = m.detail.y + len(m.detail.lines) - 1
			if result := copy.Mouse(target); result.Action != d.Items[i].ID {
				t.Fatalf("click on last line of the selected name chose %+v", result)
			}
		}
	}
}

func TestSelectPagesThroughOversizedNameAndRewrapsOnResize(t *testing.T) {
	label := strings.Repeat("华东🇨🇳e\u0301", 80) + "唯一末尾"
	d := Select{Value: "long", Items: []MenuItem{{ID: "long", Label: label}, {ID: "short", Label: "Direct"}}}
	for _, height := range []int{12, 2} {
		var m Menu
		d.Show(&m, layout.Region{ID: "field", X: 4, Y: 0, W: 12, H: 1})
		m.View("", 24, height, height, true)
		at := 0
		var read strings.Builder
		for {
			// The final page can overlap the previous one when it is shorter.
			for i, line := range m.detail.lines {
				if m.detail.offset+i == at {
					read.WriteString(line)
					at++
				}
			}
			if m.detail.offset == m.detail.maxOffset {
				break
			}
			before := m.detail.offset
			m.Key(menuSpecial(tea.KeyPgDown))
			m.View("", 24, height, height, true)
			if m.detail.offset <= before {
				t.Fatal("PgDown stopped before the end of the name")
			}
		}
		if read.String() != label || m.selected != 0 || !m.open {
			t.Fatalf("paging lost a character or changed the selection at %d rows", height)
		}
		before := m.detail.offset
		m.Mouse(tea.MouseWheelMsg{X: m.bounds.X + 1, Y: m.detail.y, Button: tea.MouseWheelUp})
		m.View("", 24, height, height, true)
		if m.detail.offset != before-1 || m.selected != 0 {
			t.Fatal("wheel over the reading area moved the option or skipped a line")
		}
		m.Key(menuSpecial(tea.KeyPgUp))
		m.View("", 160, 45, 44, true)
		m.Key(menuSpecial(tea.KeyDown))
		m.View("", 24, height, height, true)
		if len(m.detail.lines) != 0 || m.Key(menuSpecial(tea.KeyEnter)).Action != "short" {
			t.Fatal("resizing retained a stale reading pane or committed the wrong option")
		}
	}
}
