package sleepcat

import (
	"fmt"
	"image/color"
	"math"
	"math/rand/v2"
	"sync"

	"charm.land/lipgloss/v2"
)

// Dusk is shared by both directions of the transition. A fixed set of
// colour ramps keeps the same intermediate frames on the way back.
var skyRamps = [...][8]string{
	{"#080e2f", "#0c1641", "#111f55", "#172962", "#203676", "#30488f", "#5059a8", "#8f79bb"},
	{"#12103b", "#1b1b51", "#242362", "#2e2c72", "#393980", "#4c469a", "#735bab", "#ab78b5"},
	{"#24154c", "#321d65", "#432674", "#4c3683", "#604594", "#7c569d", "#a9639b", "#dc82a0"},
	{"#432268", "#532b7a", "#683a89", "#794799", "#985998", "#bd6997", "#d97d90", "#ff9887"},
	{"#5d367b", "#70418b", "#854891", "#9b5497", "#c36b90", "#e68184", "#fa967c", "#ffb079"},
	{"#77589e", "#905ea0", "#b46795", "#d67487", "#fa8c78", "#ffa16f", "#ffbc7a", "#ffda97"},
	{"#9584cb", "#af84bd", "#ca8ea8", "#f39b96", "#ffad86", "#ffbc87", "#ffd392", "#ffe5ad"},
	{"#a29fdf", "#b6a1db", "#d5afc6", "#ffb9ac", "#ffc69c", "#ffd599", "#ffe4ac", "#ffebbb"},
	{"#97baef", "#b3c2ef", "#cfc7e2", "#eaccdb", "#fed5c2", "#ffdfbc", "#ffebc2", "#fff1cd"},
	{"#89c4fb", "#a5cef9", "#bcd5f6", "#d0e1f9", "#dee9f8", "#ebeff3", "#fff0e0", "#fff3d4"},
	{"#78c6fd", "#90d1ff", "#a1daff", "#ade0ff", "#bfe8ff", "#cdeeff", "#d8f1fb", "#fff5d8"},
}

// In a tall sky the original eight colours would make very thick bands.
// Blend the intermediate shades once, only when a true-colour scene needs them.
var tallSkies = sync.OnceValue(func() *[len(skyRamps)][29]string {
	var ramps [len(skyRamps)][29]string
	for t, sky := range skyRamps {
		var stops [8]color.Color
		for i, value := range sky {
			stops[i] = lipgloss.Color(value)
		}
		for i, shade := range lipgloss.Blend1D(len(ramps[t]), stops[:]...) {
			r, g, b, _ := shade.RGBA()
			ramps[t][i] = fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
		}
	}
	return &ramps
})

type scenery struct {
	sky                                             [8]string
	far, snow, near, pine, grass, grassTop, firefly string
	bright, soft, dim, disc, rim                    string
	day                                             bool
}

// Daylight returns a reversible step between midnight (0) and noon (10).
func (o Options) Daylight() int {
	t := o.Transition
	if t < 1 || t > 9 {
		t = 10
	}
	if o.Light {
		return t
	}
	return 10 - t
}

// Daytime reports whether overlays should use dark ink on the current sky.
func (o Options) Daytime() bool { return o.Daylight() >= 6 }

func (o Options) palette() scenery {
	t := o.Daylight()
	if o.Daytime() {
		return scenery{
			skyRamps[t],
			"#92b4e9", "#fff0da", "#64a6cb", "#277a91", "#247f89", "#71c9aa", "#ffe891",
			"#fffefa", "#f1faff", "#d8edff", "#fff0a8", "#ffe098", true,
		}
	}
	if o.Indexed && t == 0 {
		return scenery{
			[8]string{"#00005f", "#00005f", "#00005f", "#00005f", "#000087", "#000087", "#000087", "#5f5faf"},
			"#5f5faf", "#afafff", "#005f87", "#00005f", "#00005f", "#005f87", "#ffdf87",
			"#eef7ff", "#87afff", "#5f87d7", "#fff2cc", "#ffe7bc", false,
		}
	}
	return scenery{
		skyRamps[t],
		"#5353a3", "#ac90d3", "#283f82", "#0f2653", "#081a39", "#1d476b", "#ffd780",
		"#e0f2ff", "#8abdff", "#466bb2", "#fff2cc", "#ffe7bc", false,
	}
}

func (o Options) skyColor(c scenery, y int) string {
	if o.Height > 18 && !o.Indexed {
		return tallSkies()[o.Daylight()][min(28, y*28/(o.Height*5/3))]
	}
	if o.Height < 7 {
		return c.sky[min(4, y/2*5/o.Height)]
	}
	k := min(7, y*8/(o.Height*5/3))
	if o.Height < 10 {
		k = min(k, 4)
	}
	return c.sky[k]
}

func (o Options) sky(p pixels, g geometry, c scenery) {
	for y, row := range p {
		color := o.skyColor(c, y)
		for x := range row {
			row[x] = color
		}
	}
	if g.stack {
		o.halo(p, g, c)
	}
	o.orb(p, g, c)
	if c.day {
		o.clouds(p, g, c)
	} else {
		o.stars(p, g, c)
	}
	if g.stack {
		o.valley(p, g, c)
	}
	o.mountains(p, g, c)
	if g.stack {
		o.meadow(p, g, c)
		if o.Pet != 0 {
			o.heart(p, g)
		}
	}
}

// Mirror the website's cosine easing around dusk. Only the disc moves
// on this curve, so reversing the sky keeps both position and colour.
func (o Options) orbY(g geometry) int {
	t := o.Daylight()
	fall := 1 - math.Cos(math.Pi*float64(min(t, 10-t))/10)
	return g.sunY + int(math.Round(fall*float64(2*o.Height-g.sunY)))
}

func (o Options) orb(p pixels, g geometry, c scenery) {
	y := o.orbY(g)
	var disc []string
	radius := g.radius / g.zoom
	switch radius {
	case 1:
		disc = []string{" # ", "###", " # "}
		if !c.day {
			disc = []string{" # ", "  #", "## "}
		}
	case 2:
		disc = []string{" ### ", "#####", "#####", "#####", " ### "}
		if !c.day {
			disc = []string{"  ## ", "   ##", "    #", "   ##", " ### "}
		}
	default:
		disc = []string{"  ###  ", " ##### ", "#######", "#######", "#######", " ##### ", "  ###  "}
		if !c.day {
			disc = []string{"    #  ", "     # ", "     ##", "     ##", "    ###", " ##### ", "  ###  "}
		}
	}
	orb := sprite{p, g.sunX - g.radius, y - g.radius, g.zoom}
	for j, row := range disc {
		color := c.disc
		if j >= len(disc)-radius/2-1 {
			color = c.rim
		}
		for i, v := range row {
			if v == '#' {
				orb.put(i, j, color)
			}
		}
	}
}

func (o Options) clouds(p pixels, g geometry, c scenery) {
	drift := min(o.Frame%112, 112-o.Frame%112) / 9
	cloud := func(x, y int, large bool) {
		brush := sprite{p, x, y, g.zoom}
		rows := []string{"     @@", "   @@@@@@", " @@@@@@@@@@", "-------"}
		if large {
			rows = []string{"          @@", "        @@@@@@", "    @@@@@@@@@@@", "  @@@@@@@@@@@@@@@@", " ===================", "-------   -----"}
		}
		for v, row := range rows {
			for u, k := range row {
				if k == ' ' {
					continue
				}
				color := c.bright
				switch k {
				case '-':
					color = c.dim
				case '=':
					color = c.soft
				}
				brush.put(u, v, color)
			}
		}
	}
	switch {
	case o.panorama():
		w, h, z := o.Width, len(p), g.zoom
		cloud(w/10-14*z-drift, h/6, true)
		cloud(w/5-6*z+drift, h*2/5, false)
		cloud(w-w/10-7*z+drift, h/3, true)
		cloud(w-w/10+drift, h/3-2*z, false)
	case g.stack || o.Height >= 14 && o.Width >= 64:
		if o.Width < 90 {
			cloud(-4-drift, 5, false)
			cloud(o.Width-10+drift, 10, false)
			return
		}
		cloud(-4-drift, 5, true)
		cloud(11+drift, 14, false)
		cloud(o.Width-16+drift, 10, true)
		cloud(o.Width-8+drift, 8, false)
	case o.Height >= 10 && o.Width >= 72:
		cloud(-5-drift, len(p)-7, false)
		cloud(g.x-4+drift, 0, false)
	default:
		cloud(-8-drift, 0, false)
	}
}

// Each star keeps its phase and period when the terminal is resized.
// At eight ticks per second the cycles last about 3.5–7.4 seconds.
func (o Options) starlight(x, y int) int {
	period := 28 + (13*x+7*y)%32
	phase := (o.Frame + 7*x + 13*y) % period
	pulse := .78 + .22*math.Sin(2*math.Pi*float64(phase)/float64(period))
	opacity := float64(min(3, max(0, 6-o.Daylight()))) / 3
	return int(math.Round(FadeSteps * pulse * opacity))
}

func (o Options) stars(p pixels, g geometry, c scenery) {
	w, h := o.Width, len(p)
	star := func(x, y, light int) {
		if g.stack && x >= g.x-10 && x <= g.x+9 && y >= 11 && y <= 22 {
			return // Keep twinkling highlights away from the drifting Zs.
		}
		if abs(x-g.sunX) <= g.radius+g.zoom && abs(y-g.sunY) <= g.radius+g.zoom {
			return
		}
		amount := o.starlight(x, y)
		put := func(x, y int, ink string) {
			if x < 0 || x >= w || y < 0 || y >= h {
				return
			}
			p[y][x] = mix(p[y][x], ink, amount)
		}
		color := c.dim
		if light > 0 {
			color = c.soft
		}
		if light > 1 {
			put(x-1, y, c.dim)
			put(x+1, y, c.dim)
			put(x, y-1, c.dim)
			put(x, y+1, c.dim)
			color = c.bright
		}
		put(x, y, color)
	}
	if o.panorama() {
		// Give each band a stable constellation, even while resizing.
		for y := 1; y < h*2/3; y += 7 {
			rng := rand.New(rand.NewPCG(42, uint64(y)))
			for x := 2; x < w-2; x += 10 {
				u, v, light := x+rng.IntN(9), y+rng.IntN(6), rng.IntN(10)/4
				if u >= w-1 || v >= h*2/3 {
					continue
				}
				if !g.stack && u >= g.originX && u < g.x+g.size {
					continue
				}
				if g.stack && v >= g.originY && abs(u-w/2) < min(30*g.zoom, w/2-5) {
					continue
				}
				star(u, v, light)
			}
		}
		return
	}
	if !g.stack {
		star(2, 1, 0)
		if h > 16 || h < 14 || g.x >= 43 {
			star(9, 1, 1)
		}
		star(g.x+g.size/2, 1, 0)
		if h >= 16 {
			star(g.x-2, 2, 0)
			star(g.x+1, 1, 1)
			star(w-1, 8, 0)
		}
		if h >= 20 || g.x < 43 && h < 14 {
			star(g.x-5, h-5, 1)
			star(3, h-5, 0)
		}
		return
	}
	for _, s := range [][3]int{
		{2, 4, 0}, {7, 9, 2}, {15, 7, 0}, {20, 3, 1}, {4, 15, 0}, {13, 19, 1}, {19, 17, 2}, {26, 21, 0}, {22, 10, 0},
		{w - 3, 3, 1}, {w - 6, 9, 0}, {w - 21, 5, 0}, {w - 21, 11, 2}, {w - 9, 16, 2}, {w - 23, 19, 0}, {w - 15, 19, 0},
		{w - 30, 14, 1}, {w - 3, 12, 0}, {w - 12, 12, 1}, {w - 27, 3, 0},
	} {
		if abs(s[0]-w/2) >= 31 || s[1] >= 14 {
			star(s[0], s[1], s[2])
		}
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func (o Options) panorama() bool {
	return o.Height > 18 || o.Width > 96 && o.Height >= 10
}

func (o Options) mountains(p pixels, g geometry, c scenery) {
	w, base := o.Width, len(p)-2*g.zoom
	if o.panorama() {
		o.ridges(p, g, c, base)
		return
	}
	for x := 0; x < w; x++ {
		d := min(x, w-1-x)
		a := 0
		switch {
		case o.Height < 10:
		case g.stack:
			a = max(9-abs(d-1)*2/3, 13-abs(d-w*15/100)*3/4, 8-abs(d-w*29/100)*3/5)
			if x > w/2 {
				a = max(10-abs(d-3)*3/4, 11-abs(d-w*12/100)*2/3, 7-abs(d-w*23/100)/2)
			}
			a = a * min(base, 32) / 32
		default:
			a = max(4-d/3, 3-abs(d-10)/2)
		}
		for j := 0; j < a; j++ {
			color := c.far
			if a > 9 && j <= (a-9)/2 {
				color = c.snow
			}
			if j >= a/2 {
				color = c.near
			}
			p.put(x, base-a+j, color)
		}
		p.put(x, base, c.grassTop)
		p.put(x, base+1, c.grass)
	}
	if !g.stack || w < 70 {
		return
	}
	for _, tree := range [][2]int{{0, 11}, {5, 7}, {8, 4}, {w - 2, 14}, {w - 7, 10}, {w - 11, 6}} {
		x, h := tree[0], tree[1]
		for j := 0; j < h; j++ {
			reach := (j + 1) * 3 / 10
			if j%4 == 0 && j > 3 {
				reach = max(0, reach-1)
			}
			for dx := -reach; dx <= reach; dx++ {
				p.put(x+dx, base-h+j, c.pine)
			}
		}
	}
}

// The ridges span the available width independently of the sprite grid.
// Their snow line and the nearer foothills use different slopes.
func (o Options) ridges(p pixels, g geometry, c scenery, base int) {
	w := o.Width
	depth := min(base*2/5, w/4)
	for x := range w {
		d := min(x, w-1-x)
		u := d * 1000 / w
		height := max(70-abs(u-10)/3, 100-abs(u-155)/2, 65-abs(u-285)/3)
		if x >= w/2 {
			height = max(84-abs(u-27)/3, 90-abs(u-128)/2, 56-abs(u-240)/3)
		}
		far := depth * height / 100
		near := depth * max(48-abs(u-110)/5, 33-abs(u-265)/6, 12) / 100
		for j := 0; j < max(far, near); j++ {
			color := c.far
			if j < near {
				color = c.near
			} else if j*4 > 3*depth && far-j <= depth/10+1 {
				color = c.snow
			}
			p.put(x, base-1-j, color)
		}
		for j := range 2 * g.zoom {
			color := c.grassTop
			if j >= g.zoom {
				color = c.grass
			}
			p.put(x, base+j, color)
		}
	}
	if depth == 0 {
		return
	}
	for _, side := range []int{1, -1} {
		x := 0
		if side < 0 {
			x = w - 1
		}
		for i, n := range []int{90, 50, 68, 36} {
			height := min(depth, depth*(n-side*8)/100)
			for j := range height {
				p.put(x, base-height+j, c.pine)
			}
			for tier := range 3 {
				top := base - height + tier*height/5
				for j := range height * (tier + 3) / 10 {
					reach := (j + 1) * 2 / 5
					for dx := -reach; dx <= reach; dx++ {
						p.put(x+dx, top+j, c.pine)
					}
				}
			}
			x += side * (height/3 + 1 + i%2)
		}
	}
}
