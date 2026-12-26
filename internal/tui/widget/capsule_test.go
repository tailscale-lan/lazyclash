package widget

import (
	"slices"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestCapsuleSegmentsKeepTargetsCountsAndWrapping(t *testing.T) {
	s := Segmented{Surface: theme.Panel, Items: []Segment{{ID: "rule", Label: "规则", Count: "8"}, {ID: "global", Label: "Global", Count: "11"}, {ID: "direct", Label: "直连", Disabled: true}}, Selected: "global"}
	for w := 1; w <= 42; w++ {
		for _, focus := range []string{"", "rule", "global"} {
			s.Focused, s.Shape = focus, ShapeSquare
			before := s.Layout(w)
			s.Shape = ShapeCapsule
			after := s.Layout(w)
			if !slices.Equal(before.Targets, after.Targets) || len(before.Lines) != len(after.Lines) {
				t.Fatalf("width %d changed hit regions", w)
			}
			for i, row := range after.Lines {
				plain := ansi.Strip(row)
				want := ansi.Strip(before.Lines[i])
				if w >= 3 {
					want = strings.ReplaceAll(want, IconFocus, " ")
				}
				if strings.NewReplacer("\ue0b6", " ", "\ue0b4", " ").Replace(plain) != want || ansi.StringWidth(plain) > w {
					t.Fatalf("width %d focus %s row %d: %q / %q", w, focus, i, ansi.Strip(before.Lines[i]), plain)
				}
				if w >= 3 && (!strings.HasPrefix(plain, "\ue0b6") || !strings.HasSuffix(plain, "\ue0b4")) {
					t.Fatalf("a wrapped rail needs its own caps: %q", plain)
				}
			}
		}
	}
	for _, dim := range []bool{false, true} {
		s.Plain, s.Dim = !dim, dim
		if strings.ContainsAny(s.Layout(40).Lines[0], "\ue0b6\ue0b4") {
			t.Fatal("invisible end caps on plain or dimmed surface")
		}
	}
}

func TestCapsuleSegmentFocusUnderlinesOnlyTheLabel(t *testing.T) {
	s := Segmented{
		Shape: ShapeCapsule, Surface: theme.Panel, Selected: "global",
		Items: []Segment{{ID: "rule", Label: "规则"}, {ID: "global", Label: "全局"}, {ID: "direct", Label: "直连"}},
	}
	for _, focus := range []string{"global", "rule", "direct", ""} {
		s.Focused = focus
		row := s.Layout(18).Lines[0]
		if got := ansi.Strip(row); got != "\ue0b6规则 \ue0b6全局\ue0b4 直连\ue0b4" {
			t.Fatalf("focus %q changed the rail or the selected capsule: %q", focus, got)
		}
		cells := uv.NewScreenBuffer(18, 1)
		uv.NewStyledString(row).Draw(cells, cells.Bounds())
		for i, item := range s.Items {
			for _, offset := range []int{0, 1, 3, 5} {
				style := cells.CellAt(i*6+offset, 0).Style
				text := offset == 1 || offset == 3
				if (style.Underline == uv.UnderlineSingle) != (text && item.ID == focus) ||
					(style.Attrs&uv.AttrBold != 0) != (text && item.ID == s.Selected) {
					t.Fatalf("focus %q changed emphasis on %s at cell %d", focus, item.ID, offset)
				}
			}
		}
	}
}
