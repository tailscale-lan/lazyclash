package sleepcat

// The About page has room and a continuous clock for a second, more distant
// range, a little cabin, and passing lights. The logo and cat are still painted
// last, using the same stencils and hit regions as the installation wizard.
func (o Options) halo(p pixels, g geometry, c scenery) {
	if o.Transition != 0 || o.Width < 84*g.zoom {
		return
	}
	outer, inner := "#152960", "#203676"
	if c.day {
		outer, inner = "#b4e5ff", "#e6f6eb"
	}
	glow := sprite{p, g.sunX, g.sunY, g.zoom}
	for dy := -6; dy <= 6; dy++ {
		for dx := -6; dx <= 6; dx++ {
			switch d := dx*dx + dy*dy; {
			case d <= 22:
				glow.put(dx, dy, inner)
			case d <= 40:
				glow.put(dx, dy, outer)
			}
		}
	}
}

func (o Options) valley(p pixels, g geometry, c scenery) {
	w, base := o.Width, len(p)-2*g.zoom
	far, shade, snow := "#595da6", "#404d92", "#b6a0db"
	if c.day {
		far, shade, snow = "#9cc7ed", "#81b0db", "#fffbeb"
	}
	for x := 0; x < w; x++ {
		// Keep the centre low to silhouette the cat against the evening sky.
		peak := w / 5
		if x > w/2 {
			peak = w * 4 / 5
		}
		d := x - peak
		h := max(0, min(base*9/20, base-22*g.zoom)-abs(d)*3/4)
		for j := 0; j < h; j++ {
			color := far
			if d*2 > j {
				color = shade
			}
			if j+abs(d)/3 < 3 && (j < 2 || x%4 != 0) {
				color = snow
			}
			p.put(x, base-h+j, color)
		}
	}
	// Send a meteor through the clear space to the left of the logo. Its
	// tail grows on entry and falls away as the head disappears.
	if !c.day && w >= 78 && o.Transition == 0 {
		t := (o.Frame + 4) % 96
		for i, ink := range []string{c.bright, c.soft, c.soft, c.dim, c.dim, c.dim} {
			if u := t - i; u >= 0 && u <= 13 {
				p.put(w/6-u, max(3, base/8)+u*2/3, ink)
			}
		}
	}
}

// Reserve four pixels of air by the cat, nine for the roof and fifteen
// for the pines. The lake uses the same window position as the hillside.
func (o Options) cabin(g geometry) (x, scale int) {
	if !g.stack {
		return o.Width, 0
	}
	scale = min(g.zoom, g.x/28)
	if scale == 0 {
		return o.Width, 0
	}
	return g.x + g.size + 4*scale + (g.x-28*scale)/3, scale
}

func (o Options) meadow(p pixels, g geometry, c scenery) {
	w, base := o.Width, len(p)-2*g.zoom
	cabinX, scale := o.cabin(g)
	if scale > 0 {
		cabin := sprite{p, cabinX, base - 8*scale, scale}
		roof, wall, window, smoke := "#182752", "#334e7a", "#ffcd78", "#7587c9"
		if c.day {
			roof, wall, window, smoke = "#b45851", "#ffdcab", "#457d94", "#f1faff"
		}
		for j, row := range [...]string{
			"    #  # ",
			"   ### # ",
			"  ###### ",
			" ####### ",
			"#########",
			" +**++++ ",
			" +**+##+ ",
			" ++++##+ ",
		} {
			for i, k := range row {
				switch k {
				case '#':
					cabin.put(i, j, roof)
				case '+':
					cabin.put(i, j, wall)
				case '*':
					cabin.put(i, j, window)
				}
			}
		}
		for i := 0; i < 3; i++ {
			rise := (o.Frame/5 + 2*i) % 7
			cabin.put(7+rise/3, -1-rise, smoke)
		}
	}
	for i, a := range []int{3, 7, 13, 19, 23, 29, 36} {
		if a >= g.x-1 {
			break
		}
		for _, x := range []int{a, w - 1 - a} {
			if x >= cabinX && x < cabinX+9*scale {
				continue
			}
			t := (o.Frame/3 + x*3) % 16
			if c.day {
				stem := base - 1 - i%2
				p.put(x, base, c.pine)
				p.put(x, stem, []string{"#ffe376", "#fff9f1", "#ff90a0"}[x%3])
			} else if t < 13 {
				ink := c.firefly
				if t < 3 || t > 9 {
					ink = "#cc9066"
				}
				p.put(x, base-abs(t-6)/3-i%2, ink)
			}
		}
	}
}
