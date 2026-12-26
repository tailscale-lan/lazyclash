package widget

import "testing"

func TestScrollbarPositionUsesRailEndpoints(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		height, visible, total, cell int
		want                         int
	}{
		{name: "top", height: 6, visible: 6, total: 12, cell: 0, want: 0},
		{name: "middle", height: 6, visible: 6, total: 12, cell: 3, want: 3},
		{name: "bottom", height: 6, visible: 6, total: 12, cell: 5, want: 6},
		{name: "clamp above", height: 6, visible: 6, total: 12, cell: -1, want: 0},
		{name: "clamp below", height: 6, visible: 6, total: 12, cell: 9, want: 6},
		{name: "fitting", height: 6, visible: 6, total: 6, cell: 3, want: 0},
		{name: "single row", height: 1, visible: 1, total: 12, cell: 0, want: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ScrollbarPosition(tc.height, tc.visible, tc.total, tc.cell); got != tc.want {
				t.Fatalf("ScrollbarPosition(%d, %d, %d, %d) = %d, want %d", tc.height, tc.visible, tc.total, tc.cell, got, tc.want)
			}
		})
	}
}
