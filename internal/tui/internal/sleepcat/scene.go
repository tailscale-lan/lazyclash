// Package sleepcat draws the About page in terminal cells.
// Frames are pure functions of the caller's presentation state.
package sleepcat

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Reverse starts a sky transition, or mirrors the current step so changing
// direction mid-flight keeps the sun at the same height.
func Reverse(step int) int {
	if step == 0 {
		return 1
	}
	return 10 - step
}

// AdvanceGestures steps the two finite animations independently of the host's
// clock. Zero is the resting state for both.
func AdvanceGestures(pet, transition int) (int, int) {
	if pet > 0 {
		pet = (pet + 1) % 9
	}
	if transition > 0 {
		transition = (transition + 1) % 10
	}
	return pet, transition
}

type Options struct {
	Width, Height int  // Terminal cells.
	Light         bool // Daytime, or the destination during a transition.
	Indexed       bool // Increase colour separation before ANSI256 conversion.
	Frame         int  // Local animation clock, independent of the backdrop.
	Pet           int  // 1..8 briefly turns the eyelids up.
	Transition    int  // 1..9 approaches Light, zero is the final scene.
}

func (o Options) valid() bool { return o.Width >= 40 && o.Height >= 5 }

// Every cell provides two independent vertical pixels via the foreground
// and background of an upper half block.
type geometry struct {
	x, y, size         int // Cat position and width in half-cell pixels.
	sunX, sunY, radius int
	originX, originY   int // Offset of the lettering in the landscape.
	zoom               int // One source pixel covers zoom × zoom half-cell pixels.
	stack              bool
}

func (o Options) geometry() geometry {
	w, h := o.Width, o.Height*2
	// At 128 × 62 the compact lettering and a 32 × 16 cat fit at 2x.
	// Each additional scale step needs a full 84 × 36 composition.
	z := 1 + max(0, min((w-44)/84, (h-26)/36))
	stack := h >= 26 && w >= 56 || h >= 48 && w >= 46
	g := geometry{zoom: z, stack: stack}
	if g.stack {
		overhead := 16
		if z > 1 {
			overhead-- // The two-pixel outline provides separation from the title.
		} else if h < 32 {
			overhead -= 2 // The compact arch leaves room for the ears at 80 × 24.
		}
		g.size = min(2*len(fur), (h/z-overhead)*2) * z
		g.x = (w - g.size) / 2
	} else {
		g.size = min(36, max(14, (h-4)*2))
		switch {
		case w < 74:
			g.size = min(g.size, 26)
		case w < 86:
			g.size = min(g.size, 28)
		}
		if h == 14 || h == 16 {
			g.size -= 2
		}
		g.size = min(g.size, w-26)
		g.size -= g.size % 2
		g.x = w - g.size - 2
		if w >= 89 {
			g.x -= 3
		}
		// In a short, wide terminal center the side-by-side pair as one
		// unit.
		g.originX = max(0, (w-100)/2)
		g.x -= g.originX
	}
	g.y = h - 2*z - g.size/2
	switch {
	case g.stack && w < 64:
		g.sunX, g.sunY, g.radius = w-5, 5, 2
	case h >= 28 && w >= 64 || g.stack:
		g.sunX = w - min(w*15/100, max(6*z, (w-56*z)/4))
		g.sunY, g.radius = max(6*z, h/6), 3*z
	case h >= 20:
		g.sunX, g.sunY, g.radius = w-5, 2, 2
	case h == 10:
		g.sunX, g.sunY, g.radius = w-2, 1, 1
	default:
		g.sunX, g.sunY, g.radius = w-4, 1, 1
	}
	if g.stack {
		g.originY = max(0, h-36*z) * 2 / 3
	}
	return g
}

// Regions returns local pointer targets in cells. The sky target stays at
// its resting position even while the sun or moon moves towards the horizon.
func Regions(o Options) (cat, sky layout.Region) {
	if !o.valid() {
		return
	}
	g := o.geometry()
	r := g.radius
	sky = layout.Region{X: g.sunX - r, Y: (g.sunY - r) / 2, W: 2*r + g.zoom, H: (g.sunY+r+g.zoom-1)/2 - (g.sunY-r)/2 + 1}
	top := max(sky.Y+sky.H, g.y/2)
	cat = layout.Region{X: g.x, Y: top, W: g.size, H: o.Height - g.zoom - top}
	return
}

// Render returns independent, full-width rows. The caller applies
// theme.Adapt to the composed screen.
func Render(o Options) []string {
	if o.Width <= 0 || o.Height <= 0 {
		return nil
	}
	if !o.valid() {
		blank := strings.Repeat(" ", o.Width)
		rows := make([]string, o.Height)
		for i := range rows {
			rows[i] = blank
		}
		return rows
	}
	p := canvas(o.Width, o.Height*2)
	g := o.geometry()
	colors := o.palette()
	o.sky(p, g, colors)
	o.wordmark(p, g, colors)
	o.cat(p, g, colors)
	rows := p.lines()
	o.labels(rows, p, g, colors)
	return rows
}

func (o Options) labels(rows []string, p pixels, g geometry, colors scenery) {
	ink, color := "#edf5ff", "#43e0ff"
	if colors.day {
		ink, color = "#081a3a", "#015dec"
	}
	if o.Height < 7 && g.x < 43 {
		x, y := (g.x-9)/2, (o.Height-1)/2
		bg := p[2*y][x]
		logo := theme.Render("la", ink, bg, false) + theme.Render("Z", color, bg, false) + theme.Render("yclash", ink, bg, false)
		layout.PutRows(rows, x, y, logo, o.Width)
	}
	var symbol string
	switch {
	case o.Pet > 0 && g.stack:
		return // The pixel heart fits above the paws.
	case o.Pet > 0:
		symbol, color = "♥", heartColor
	case !g.stack && (o.Height < 10 || g.x < 43):
		symbol = "z"
	}
	if symbol != "" {
		x, y := g.x+g.size/10, g.y/2
		if g.size < 18 {
			x = g.x - 1
		}
		layout.PutRows(rows, x, y, theme.Render(symbol, color, p[2*y][x], false), o.Width)
	}
}

type pixels [][]string

func canvas(w, h int) pixels {
	p := make(pixels, h)
	backing := make([]string, w*h)
	for y := range p {
		p[y] = backing[y*w : (y+1)*w]
	}
	return p
}

func (p pixels) put(x, y int, color string) {
	if y >= 0 && y < len(p) && x >= 0 && x < len(p[y]) {
		p[y][x] = color
	}
}

// A sprite is drawn directly into the landscape. Its origin and every
// source pixel are integral, including the face and the animated outline.
type sprite struct {
	dest pixels
	x, y int
	zoom int
}

func (s sprite) put(x, y int, color string) {
	left, top := s.x+x*s.zoom, s.y+y*s.zoom
	for j := range s.zoom {
		for i := range s.zoom {
			s.dest.put(left+i, top+j, color)
		}
	}
}

func (p pixels) lines() []string {
	// Pixel runs are opaque. Reuse their SGR prefixes for this frame and
	// reset once per row, avoiding a nested style renderer for every block.
	styles := make(map[[2]string]string, 128)
	rows := make([]string, len(p)/2)
	for y := range rows {
		top, bottom := p[2*y], p[2*y+1]
		var line strings.Builder
		line.Grow(len(top) * 10)
		for x := 0; x < len(top); {
			end := x + 1
			for end < len(top) && top[end] == top[x] && bottom[end] == bottom[x] {
				end++
			}
			glyph := "▀"
			if top[x] == bottom[x] {
				glyph = " "
			}
			pair := [2]string{top[x], bottom[x]}
			prefix, ok := styles[pair]
			if !ok {
				prefix = ansi.NewStyle().ForegroundColor(lipgloss.Color(top[x])).BackgroundColor(lipgloss.Color(bottom[x])).String()
				styles[pair] = prefix
			}
			line.WriteString(prefix)
			for i := x; i < end; i++ {
				line.WriteString(glyph)
			}
			x = end
		}
		line.WriteString(ansi.ResetStyle)
		rows[y] = line.String()
	}
	return rows
}
