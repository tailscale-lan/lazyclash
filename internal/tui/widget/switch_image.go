package widget

import (
	"image"
	"image/color"
	"math"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// CapsuleImage covers the same cells as the text track. The
// terminal keeps the row's background behind the transparent corners.
func (s Switch) CapsuleImage(position float64, cell image.Point, profile colorprofile.Profile, light, hovered bool) tea.Image {
	rail, thumb := s.colors(true, position, hovered)
	resolve := func(s string) color.RGBA64 {
		c := theme.ForegroundForProfile(lipgloss.Color(s), profile, light)
		return color.RGBA64Model.Convert(c).(color.RGBA64)
	}
	// Keep the center in pixel coordinates all the way to rasterization.
	frame := capsuleImage{
		cell:    cell,
		centerX: float64(cell.X) * (1 + SwitchTravel*position),
		rail:    resolve(rail), thumb: resolve(thumb),
	}
	return tea.Image{Image: frame, Width: switchTrackWidth, Height: 1, Fit: tea.FitStretch}
}

// A comparable image lets Bubble Tea reuse one upload across identical
// controls and unchanged frames.
type capsuleImage struct {
	cell        image.Point
	centerX     float64
	rail, thumb color.RGBA64
}

func (c capsuleImage) ColorModel() color.Model { return color.RGBA64Model }
func (c capsuleImage) Bounds() image.Rectangle {
	return image.Rect(0, 0, switchTrackWidth*c.cell.X, c.cell.Y)
}
func (c capsuleImage) At(x, y int) color.Color { return c.RGBA64At(x, y) }

func (c capsuleImage) RGBA64At(x, y int) color.RGBA64 {
	if !image.Pt(x, y).In(c.Bounds()) {
		return color.RGBA64{}
	}
	w, h := float64(c.cell.X), float64(c.cell.Y)
	px := float64(x) + .5
	radius := min(w, h/2)
	dx := math.Abs(px - c.centerX)
	// Each end cap occupies one cell of the track.
	edge := max(0, w-px, px-(switchTrackWidth-1)*w)
	// Integrate horizontal runs so a fractional shift redistributes edge
	// coverage without changing the area of the circle.
	const samples = 4
	var track, dot float64
	for i := range samples {
		dy := float64(y) + (float64(i)+.5)/samples - h/2
		span := w * math.Sqrt(1-4*dy*dy/(h*h))
		track += min(1, max(0, span+.5-edge))
		if r2 := radius*radius - dy*dy; r2 > 0 {
			span = math.Sqrt(r2)
			dot += min(1, 2*span, max(0, span+.5-dx))
		}
	}
	// RGBA64 stores premultiplied channels. The part outside the track
	// remains transparent, including at the two end positions.
	mix := func(bg, fg uint16) uint16 {
		return uint16(math.Round((float64(bg)*(track-dot) + float64(fg)*dot) / samples))
	}
	return color.RGBA64{R: mix(c.rail.R, c.thumb.R), G: mix(c.rail.G, c.thumb.G), B: mix(c.rail.B, c.thumb.B), A: mix(c.rail.A, c.thumb.A)}
}
