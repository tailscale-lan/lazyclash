package sleepcat

import (
	"slices"
	"testing"
)

func TestStaggeredZs(t *testing.T) {
	o := Options{Width: 96, Height: 18}
	// The cyan top rows identify all three Zs independently of the lettering.
	tops := func(frame int) []int {
		o.Frame = frame
		p := canvas(o.Width, o.Height*2)
		o.wordmark(p, o.geometry(), o.palette())
		var ys []int
		for y, row := range p {
			if slices.Contains(row, "#43e0ff") {
				ys = append(ys, y)
			}
		}
		return ys
	}
	a, b, c := tops(0), tops(4), tops(8)
	if len(a) != 3 || len(b) != 3 || len(c) != 3 || !slices.Equal(a[:2], b[:2]) ||
		b[2] >= a[2] || c[1] >= b[1] || c[0] != a[0] || !slices.Equal(tops(32), a) {
		t.Fatalf("expected two staggered, rising Zs under a fixed letter: %v %v %v", a, b, c)
	}
	o.Pet = 1
	if !slices.Equal(tops(8), a[:1]) {
		t.Fatal("petting the cat should leave only the large Z")
	}
}
