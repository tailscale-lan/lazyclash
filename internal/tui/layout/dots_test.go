package layout

import (
	"image"
	"slices"
	"testing"
)

func TestBrailleDotCoordinates(t *testing.T) {
	// Unicode orders the bottom pair after the first three rows of both columns.
	for bit, p := range []image.Point{{0, 0}, {0, 1}, {0, 2}, {1, 0}, {1, 1}, {1, 2}, {0, 3}, {1, 3}} {
		if BrailleBit(p.X+10, p.Y+12) != 1<<bit {
			t.Errorf("dot %v should set bit %d", p, bit)
		}
	}
}

func TestRasterLine(t *testing.T) {
	for _, want := range [][]image.Point{
		{{1, 4}},
		{{3, 1}, {2, 1}, {1, 2}, {0, 2}},
		{{1, 4}, {1, 3}, {2, 2}, {2, 1}},
	} {
		var got []image.Point
		first, last := want[0], want[len(want)-1]
		RasterLine(first.X, first.Y, last.X, last.Y, func(x, y int) {
			got = append(got, image.Pt(x, y))
		})
		if !slices.Equal(got, want) {
			t.Errorf("rasterized %v, want %v", got, want)
		}
	}
}
