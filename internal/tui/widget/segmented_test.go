package widget

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestSegmentedKeepsMarkersInFirstCellAndLabelsCentered(t *testing.T) {
	control := Segmented{
		Size:     SegmentedCompact,
		Items:    []Segment{{ID: "short", Label: "规则"}, {ID: "long", Label: "Long label"}},
		Selected: "short",
	}
	base := control.Layout(32)
	if len(base.Targets) != 2 || base.Targets[0].W != 12 || base.Targets[1].X != 12 {
		t.Fatalf("segments should remain equal with no separator: %+v", base.Targets)
	}
	plain := ansi.Strip(base.Lines[0])
	if !strings.HasPrefix(plain, "    规则") {
		t.Fatalf("short label must remain centered: %q", plain)
	}
	for _, focused := range []string{"short", "long"} {
		control.Focused = focused
		block := control.Layout(32)
		marked := ansi.Strip(block.Lines[0])
		x := 0
		if focused == "long" {
			x = 12
		}
		if ansi.Cut(marked, x, x+1) != "›" || strings.ReplaceAll(marked, "›", " ") != plain {
			t.Fatalf("%s focus must paint its first cell without moving labels: %q", focused, marked)
		}
	}
	control.Plain, control.Focused = true, "long"
	if line := ansi.Strip(control.Layout(32).Lines[0]); ansi.Cut(line, 0, 1) != "*" || ansi.Cut(line, 12, 13) != "›" {
		t.Fatalf("plain selection and focus must keep their own first cell: %q", line)
	}
	control.Focused = "short"
	if line := ansi.Strip(control.Layout(32).Lines[0]); ansi.Cut(line, 0, 1) != "+" {
		t.Fatalf("plain focused selection must use the first cell: %q", line)
	}
}

func TestSegmentedReportsSelectedCountOnlyWhenFullyVisible(t *testing.T) {
	control := Segmented{
		Items:    []Segment{{ID: "a", Label: "活动中", Count: "123"}, {ID: "b", Label: "已关闭", Count: "0"}},
		Selected: "a",
	}
	for _, selected := range []string{"a", "b"} {
		control.Selected = selected
		for width := 1; width <= 30; width++ {
			block, shown := control.LayoutWithCount(width)
			label := control.Items[control.index(selected)].Count
			if shown != strings.Contains(ansi.Strip(strings.Join(block.Lines, "\n")), label) {
				t.Fatalf("width %d: count %q, shown=%v, rows=%q", width, label, shown, block.Lines)
			}
		}
	}
}

func TestSegmentedWrapsWholeSegmentsAndKeepsCountReserve(t *testing.T) {
	control := Segmented{
		Items:   []Segment{{ID: "active", Label: "活动中", Count: "9"}, {ID: "closed", Label: "已关闭", Count: "0"}},
		Focused: "closed",
	}
	want := []layout.Region{{ID: "active", W: 11, H: 1}, {ID: "closed", Y: 1, W: 11, H: 1}}
	for _, count := range []string{"9", "10"} {
		control.Items[0].Count = count
		result := control.Layout(14)
		if len(result.Lines) != 2 || len(result.Targets) != 2 || result.Targets[0] != want[0] || result.Targets[1] != want[1] ||
			!strings.HasPrefix(ansi.Strip(result.Lines[1]), "›") || !strings.Contains(ansi.Strip(result.Lines[0]), " "+count) {
			t.Fatalf("count, focus or wrapped hit geometry shifted: %+v; %q", result.Targets, result.Lines)
		}
	}
	for _, line := range control.Layout(1).Lines {
		if ansi.StringWidth(line) != 1 || strings.Contains(ansi.Strip(line), "10") {
			t.Fatalf("extreme width must prioritize a clipped label over its marker/count: %q", line)
		}
	}
}

func TestSegmentedCentersLabelAndVisibleCountWithinReservedWidth(t *testing.T) {
	s := Segmented{
		Shape: ShapeCapsule, Selected: "active", Focused: "closed", MinCountWidth: 6,
		Items: []Segment{{ID: "active", Label: "活动中"}, {ID: "closed", Label: "已关闭", Count: "0"}},
	}
	for _, tc := range []struct{ width, segment int }{{20, 15}, {30, 15}, {34, 17}} {
		for _, count := range []string{"--", "9", "10", "123", "1234", "12345", "123456"} {
			s.Items[0].Count = count
			for _, plain := range []bool{false, true} {
				s.Plain = plain
				block, shown := s.LayoutWithCount(tc.width)
				if !shown || len(block.Targets) != 2 {
					t.Fatalf("width=%d count=%s: missing count or target", tc.width, count)
				}
				for i, hit := range block.Targets {
					item := s.Items[i]
					face := ansi.Cut(ansi.Strip(block.Lines[hit.Y]), hit.X, hit.X+hit.W)
					before, after, ok := strings.Cut(face, item.Label+" "+item.Count)
					left, right := ansi.StringWidth(before), ansi.StringWidth(after)
					if hit.W != tc.segment || !ok || left > right || right-left > 1 {
						t.Fatalf("width=%d plain=%t: expected centered content in %d cells, got %q", tc.width, plain, tc.segment, face)
					}
				}
			}
		}
	}
}

func TestSegmentedSizeFitsWholeRailsBeforeAddingPadding(t *testing.T) {
	s := Segmented{
		Shape: ShapeCapsule, Selected: "global",
		Items: []Segment{{ID: "rule", Label: "规则"}, {ID: "global", Label: "全局"}, {ID: "direct", Label: "直连"}},
	}
	for _, tc := range []struct {
		size                          SegmentedSize
		width, reserve, segment, rows int
	}{
		{SegmentedAuto, 24, 0, 8, 1},
		{SegmentedAuto, 23, 0, 6, 1},
		{SegmentedAuto, 16, 0, 6, 2},
		{SegmentedCompact, 120, 0, 6, 1},
		{SegmentedComfortable, 24, 0, 8, 1},
		{SegmentedComfortable, 20, 0, 6, 1},
		{SegmentedComfortable, 16, 0, 8, 2},
		{SegmentedComfortable, 15, 0, 6, 2},
		{SegmentedAuto, 32, 8, 8, 1},
		{SegmentedAuto, 32, 9, 6, 1},
		{SegmentedAuto, 32, 40, 6, 1},
	} {
		s.Size, s.Reserve = tc.size, tc.reserve
		for _, id := range []string{"rule", "global", "direct"} {
			s.Focused, s.Hovered = id, id
			block := s.Layout(tc.width)
			if len(block.Lines) != tc.rows || s.Rows(tc.width) != tc.rows || len(block.Targets) != 3 {
				t.Fatalf("unexpected rows or targets for %+v: %+v", tc, block)
			}
			for i, hit := range block.Targets {
				perRow := tc.width / tc.segment
				if hit.X != (i%perRow)*tc.segment || hit.Y != i/perRow || hit.W != tc.segment {
					t.Fatalf("wrong segment for %+v: %+v", tc, hit)
				}
				row := ansi.Strip(block.Lines[hit.Y])
				inset := (hit.W - 4) / 2
				if ansi.Cut(row, hit.X+inset, hit.X+hit.W-inset) != s.Items[i].Label || ansi.StringWidth(row) > tc.width {
					t.Fatalf("label not centered for %+v: %q", tc, row)
				}
			}
		}
	}
}

func TestSegmentedComfortKeepsCountAndBackdropStable(t *testing.T) {
	s := Segmented{Shape: ShapeCapsule, Selected: "a", Items: []Segment{
		{ID: "a", Label: "活动中", Count: "9"}, {ID: "b", Label: "已关闭", Count: "1"},
	}}
	for _, count := range []string{"9", "10"} {
		s.Items[0].Count = count
		for _, dim := range []bool{false, true} {
			s.Dim = dim
			block, shown := s.LayoutWithCount(26)
			row := ansi.Strip(block.Lines[0])
			if !shown || block.Targets[1].X != 13 || !strings.Contains(row, " 活动中 "+count+" ") || strings.ContainsAny(row, "\ue0b6\ue0b4") == dim {
				t.Fatalf("unexpected count, rail or geometry for %q: %q", count, row)
			}
		}
	}
	s.Dim, s.Plain = false, true
	if got := ansi.Strip(s.Layout(26).Lines[0]); !strings.HasPrefix(got, "* 活动中 10") || ansi.StringWidth(got) != 26 {
		t.Fatalf("plain controls must retain the marker and geometry: %q", got)
	}
}
