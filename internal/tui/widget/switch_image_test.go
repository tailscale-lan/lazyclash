package widget

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/charmbracelet/colorprofile"
)

func TestCapsuleImageKeepsDiameterAtPixelAndSubpixelPositions(t *testing.T) {
	for _, cell := range []image.Point{image.Pt(14, 29), image.Pt(15, 30), image.Pt(11, 18)} {
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
			for _, light := range []bool{false, true} {
				var initial float64
				// Sample each pixel and its fractional offsets across the switch travel.
				for quarter := 0; quarter <= SwitchTravel*cell.X*4; quarter++ {
					offset := float64(quarter) / 4
					v := (Switch{}).CapsuleImage(offset/float64(SwitchTravel*cell.X), cell, profile, light, false)
					frame := v.Image.(capsuleImage)
					if v.Width != switchTrackWidth || v.Height != 1 || frame.Bounds() != image.Rect(0, 0, switchTrackWidth*cell.X, cell.Y) ||
						frame.RGBA64At(0, 0).A != 0 || frame.RGBA64At(switchTrackWidth*cell.X-1, 0).A != 0 {
						t.Fatalf("cell %v offset %.2f: wrong track or opaque corner", cell, offset)
					}
					// Measure color coverage so antialiased edges count proportionally.
					var area, moment float64
					for y := range frame.Bounds().Dy() {
						for x := range frame.Bounds().Dx() {
							p := frame.RGBA64At(x, y)
							ink := thumbCoverage(p, frame.rail, frame.thumb)
							area += ink
							moment += ink * (float64(x) + .5)
						}
					}
					if quarter == 0 {
						initial = area
					}
					center := float64(cell.X) + offset
					radius := min(float64(cell.X), float64(cell.Y)/2)
					if math.Abs(area-math.Pi*radius*radius) > 1 || math.Abs(area-initial) > .01 || math.Abs(moment/area-center) > .01 {
						t.Fatalf("%v %v light=%t offset %.2f: area %.3f (start %.3f), center %.3f, want %.2f", cell, profile, light, offset, area, initial, moment/area, center)
					}
				}
			}
		}
	}
}

func thumbCoverage(pixel, rail, thumb color.RGBA64) float64 {
	return (float64(pixel.R) - float64(pixel.A)*float64(rail.R)/65535) / (float64(thumb.R) - float64(rail.R))
}
