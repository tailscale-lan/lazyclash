package widget

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestSelectUsesOneFrameAboveAndBelow(t *testing.T) {
	for _, kind := range []SelectLayout{SelectCompact, SelectField, SelectInline, SelectColumn} {
		for _, y := range []int{3, 16} {
			d := Select{Layout: kind, Value: "a", Items: []MenuItem{{ID: "a", Label: "规则"}, {ID: "b", Label: "Direct"}, {ID: "c", Label: "自动选择"}}}
			o := ButtonOptions{Surface: theme.Panel, Focused: true}
			face, hit := d.Render("select", o, false, 22)
			if !strings.HasSuffix(strings.TrimSpace(ansi.Strip(face)), IconSelectClosed) || !strings.Contains(face, IconFocus) {
				t.Fatalf("invalid trigger %q", ansi.Strip(face))
			}
			hit.X, hit.Y = 12, y
			var m Menu
			d.Show(&m, hit)
			m.Key(menuSpecial(tea.KeyDown))
			lines := strings.Split(ansi.Strip(m.View("", 60, 20, 19, false)), "\n")
			b := m.Bounds()
			at := func(row int) string { return ansi.Cut(lines[row], b.X, b.X+b.W) }
			top, bottom, rule := y-1, b.Y+b.H-1, y+1
			if y > 10 {
				top, bottom, rule = b.Y, y+1, y-1
			}
			for _, tc := range []struct {
				row         int
				left, right string
			}{{top, "╭", "╮"}, {bottom, "╰", "╯"}, {rule, "├", "┤"}, {y, "│", "│"}} {
				text := at(tc.row)
				if !strings.HasPrefix(text, tc.left) || !strings.HasSuffix(text, tc.right) {
					t.Fatalf("layout %d row %d: %q", kind, tc.row, text)
				}
			}
			if !strings.Contains(at(y), "规则") || !strings.Contains(at(y), IconSelectOpen) || !strings.Contains(at(m.OptionRegion(0).Y), "✓") || !strings.Contains(at(m.OptionRegion(1).Y), "› Direct") {
				t.Fatalf("cursor, trigger, or current check moved:\n%s", strings.Join(lines, "\n"))
			}
			copy := m
			if result := copy.Mouse(tea.MouseClickMsg{X: hit.X, Y: y, Button: tea.MouseLeft}); !result.Closed || result.Action != "" {
				t.Fatal("trigger click should dismiss without committing")
			}
			row := m.OptionRegion(2)
			if result := m.Mouse(tea.MouseClickMsg{X: row.X + 1, Y: row.Y, Button: tea.MouseLeft}); result.Action != "c" {
				t.Fatal("mouse selection did not follow the visible row")
			}
		}
	}
}

func TestSelectKeepsSquareFaceAcrossStates(t *testing.T) {
	for _, kind := range []SelectLayout{SelectCompact, SelectField, SelectInline, SelectColumn} {
		d := Select{Layout: kind, Value: "auto", Items: []MenuItem{{ID: "auto", Label: "自动选择 🇨🇳"}, {ID: "other", Label: "Direct"}}}
		for w := 1; w <= 30; w++ {
			for _, o := range []ButtonOptions{{}, {Focused: true}, {Hovered: true}, {Plain: true}, {Dim: true}} {
				face, hit := d.Render("choice", o, false, w)
				if strings.ContainsAny(face, "\ue0b6\ue0b4") {
					t.Fatalf("unexpected caps for layout %d at width %d: %q", kind, w, ansi.Strip(face))
				}
				if hit.W != ansi.StringWidth(face) || hit.W > w || !strings.Contains(face, IconSelectClosed) {
					t.Fatalf("bad face for %d cells: %q", w, ansi.Strip(face))
				}
			}
		}
	}
}

func TestNerdSelectUsesTriangleWithRightInset(t *testing.T) {
	d := Select{Icons: NerdIcons, Layout: SelectField, Value: "nerd", Items: []MenuItem{{ID: "nerd", Label: "Nerd Fonts"}}}
	for _, expanded := range []bool{false, true} {
		face, hit := d.Render("select", ButtonOptions{}, expanded, 18)
		plain := ansi.Strip(face)
		arrow := NerdIcons.SelectGlyph(IconSelectClosed)
		if expanded {
			arrow = NerdIcons.SelectGlyph(IconSelectOpen)
		}
		if hit.W != 18 || ansi.StringWidth(plain) != 18 || !strings.HasSuffix(plain, arrow+" ") {
			t.Fatalf("expanded=%v: Nerd triangle or right inset moved: %q", expanded, plain)
		}
	}
}
