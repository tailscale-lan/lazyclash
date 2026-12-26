package sleepcat

import "math/rand/v2"

type lakeColors struct {
	water                      [6]string
	shadow, ridge, peak, shine string
	ripples                    [2]string
}

func (o Options) lakeColors() lakeColors {
	t := o.Daylight()
	day := lakeColors{
		[6]string{"#4caabf", "#59b4cf", "#62c0db", "#73cce2", "#81cee4", "#6cbcd5"},
		"#3689a9", "#539fc6", "#88c9df", "#ffedb1", [2]string{"#87d5e7", "#a0e4ee"},
	}
	if t == 10 {
		return day
	}
	if o.Indexed && t == 0 {
		// Preserve the silhouette and glints after 256-colour conversion.
		return lakeColors{
			[6]string{"#005f87", "#005f87", "#000087", "#000087", "#00005f", "#00005f"},
			"#00005f", "#000087", "#5f5f87", "#d7af87", [2]string{"#005f87", "#5f87af"},
		}
	}
	night := lakeColors{
		[6]string{"#1d4468", "#1d3a65", "#1e3560", "#172f58", "#10254a", "#0a193b"},
		"#0b2041", "#334d80", "#6967a0", "#a49c7c", [2]string{"#28476c", "#385d84"},
	}
	if t == 0 {
		return night
	}
	// Use the same daylight step in both directions, including a reversal.
	blend := func(a, b string) string { return mix(a, b, (t*FadeSteps+5)/10) }
	for i := range night.water {
		night.water[i] = blend(night.water[i], day.water[i])
	}
	for i := range night.ripples {
		night.ripples[i] = blend(night.ripples[i], day.ripples[i])
	}
	night.shadow = blend(night.shadow, day.shadow)
	night.ridge = blend(night.ridge, day.ridge)
	night.peak = blend(night.peak, day.peak)
	night.shine = blend(night.shine, day.shine)
	return night
}

// Lake reflects the final landscape into the space reserved for the controls.
// Keep rows constant as the panel rises and cover the water from the bottom.
func Lake(o Options, rows int) []string {
	if rows <= 0 || !o.valid() {
		return nil
	}
	water := canvas(o.Width, 2*rows)
	o.lake(water)
	return water.lines()
}

// Match the website's depth gradient and alternate scanlines. A single
// terminal row has no depth to separate, so keep its original cadence.
func waveFrame(frame, y, height int) int {
	phase := max(0, frame)
	if height > 2 {
		phase = int(float64(phase) * (.82 + .32*float64(y)/float64(height)))
	}
	return (phase + 1 - y%2) / 2
}

func (o Options) lake(water pixels) {
	g, c := o.geometry(), o.lakeColors()
	// Only allocate the scanlines that reach the lake. The drawing primitives
	// clip the other rows, so even a tall sky costs just a few rows of pixels.
	land := make(pixels, 2*o.Height)
	base := len(land) - 2*g.zoom
	reflection := make(pixels, len(water))
	for y := range reflection {
		i := base - 1 - y*base*5/(6*len(water))
		if land[i] == nil {
			land[i] = make([]string, o.Width)
		}
		reflection[y] = land[i]
	}
	// Treat the whole cat, including its face, as a single shadow. The
	// lettering never enters the reflection.
	o.mountains(land, g, scenery{far: "ridge", near: "shore", snow: "peak", pine: "pine"})
	o.cat(land, g, o.palette())

	wave := [...]int{0, 1, 1, 0, -1, -1, 0, 1, 2, 1, 0, -1, -2, -1}
	// Let the glint fade as the sun or moon slips behind the ridge.
	t := o.Daylight()
	horizon := min(t, 10-t)
	cabinX, scale := o.cabin(g)
	c.shine = mix(c.shine, c.ripples[1], max(0, horizon-2)*FadeSteps/3)
	for y, row := range water {
		frame := waveFrame(o.Frame, y, len(water))
		dx := wave[(frame%len(wave)+5*y)%len(wave)]
		depth := c.water[y*len(c.water)/len(water)]
		for x := range row {
			switch reflection[y][min(o.Width-1, max(0, x-dx))] {
			case "":
				row[x] = depth
			case "ridge":
				row[x] = c.ridge
			case "shore":
				row[x] = c.water[0]
			case "peak":
				row[x] = c.peak
			default:
				row[x] = c.shadow
			}
		}
		// Fix each glint's position within its strip as the waves move.
		rng := rand.New(rand.NewPCG(17, uint64(y)))
		for x := rng.IntN(18); x < o.Width; x += 14 + rng.IntN(15) {
			color := c.ripples[0]
			if (rng.IntN(8)+frame%8)%8 >= 5 {
				color = c.ripples[1]
			}
			for i := range 1 + rng.IntN(5) {
				water.put(x+dx+i, y, color)
			}
		}
		// A short, broken reflection under the lit window at night.
		if t < 5 && y < min(4*scale, len(water)/2) && y%2 == 0 {
			for i := range 2*scale - y/2 {
				water.put(cabinX+2*scale+dx+i, y, c.shine)
			}
		}
		// The sun and crescent share a broken path of light on the water.
		if horizon < 5 && y%3 != 1 {
			w := g.zoom + (7*y+g.radius)%(2*g.radius)
			for i := range w {
				water.put(g.sunX+dx+i-w/2, y, c.shine)
			}
		}
	}
}
