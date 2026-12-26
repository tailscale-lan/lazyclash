package sleepcat

// Rows of the logo use a larger, brighter Z and a shallow arch. Four
// small alphabets keep the strokes legible without scaling the lettering.
type font map[rune][]string

var title = font{
	'l': {"110", "110", "110", "110", "110", "110", "110", "011"},
	'a': {"", "", "011110", "000011", "011111", "110011", "110011", "011111"},
	'z': {"1111111", "1111111", "0000110", "0001100", "0011000", "0110000", "1100000", "1111111", "1111111"},
	'y': {"", "", "110011", "110011", "110011", "110011", "011111", "000011", "000011", "011110"},
	'c': {"", "", "011110", "110011", "110000", "110000", "110011", "011110"},
	's': {"", "", "011111", "110000", "111100", "000111", "000011", "111110"},
	'h': {"110000", "110000", "111110", "110011", "110011", "110011", "110011", "110011"},
}

var regular = font{
	'l': {"10", "10", "10", "10", "10", "10", "10", "01"},
	'a': {"", "", "0111", "00001", "01111", "10001", "10001", "01111"},
	'z': title['z'],
	'y': {"", "", "10001", "10001", "10001", "10001", "10001", "01111", "00001", "01110"},
	'c': {"", "", "01111", "10000", "10000", "10000", "10000", "01111"},
	's': {"", "", "0111", "1000", "0110", "0001", "0001", "1110"},
	'h': {"10000", "10000", "10110", "11001", "10001", "10001", "10001", "10001"},
}

var medium = font{
	'l': {"10", "10", "10", "10", "10", "10", "01"},
	'a': {"", "", "1110", "0001", "0111", "1001", "0111"},
	'z': {"11111", "11111", "00011", "00110", "01100", "11000", "11111", "11111"},
	'y': {"", "", "1001", "1001", "1001", "1001", "0111", "0001", "1110"},
	'c': {"", "", "0111", "1000", "1000", "1000", "0111"},
	's': {"", "", "0111", "1000", "0110", "0001", "1110"},
	'h': {"1000", "1000", "1110", "1001", "1001", "1001", "1001"},
}

var small = font{
	'l': {"10", "10", "10", "10", "11"},
	'a': {"", "0110", "0001", "0111", "1011"},
	'z': {"11111", "00010", "00100", "01000", "11111"},
	'y': {"", "1001", "1001", "0111", "0001", "1110"},
	'c': {"", "0111", "1000", "1000", "0111"},
	's': {"", "0111", "1100", "0011", "1110"},
	'h': {"1000", "1000", "1110", "1001", "1001"},
}

var tinyZ = []string{"1111", "0010", "0100", "1111"}

func (c scenery) stamp(p sprite, x, y int, glyph []string, z bool) {
	gradient := []string{"#43e0ff", "#24c5ff", "#18b2ff", "#0a99ff", "#1985ff", "#2179f6", "#246bea", "#236fe8"}
	ink := "#edf5ff"
	if c.day {
		gradient = []string{"#00c1f8", "#00b4ff", "#00a2fa", "#0087fe", "#0078ff", "#0066f9", "#0060ed", "#015dec"}
		ink = "#081a3a"
	}
	for j, row := range glyph {
		if z {
			ink = gradient[min(j, len(gradient)-1)]
		}
		for i, k := range row {
			if k == '1' {
				p.put(x+i, y+j, ink)
			}
		}
	}
}

func (c scenery) word(p sprite, text string, x, y int, f font, offsets [9]int) int {
	zx := 0
	for i, k := range text {
		if k == 'z' {
			zx = x
		}
		c.stamp(p, x, y+offsets[i], f[k], k == 'z')
		width := 0
		for _, row := range f[k] {
			width = max(width, len(row))
		}
		x += width + 1
	}
	return zx
}

func (o Options) wordmark(dst pixels, g geometry, c scenery) {
	h := len(dst) / g.zoom
	width := (g.x - g.originX) / g.zoom
	p := sprite{dst, g.originX, g.originY, g.zoom}
	if g.stack {
		width = o.Width / g.zoom
	}
	f, extent, arc := medium, 41, [9]int{2, 1, 0, 0, 0, 0, 0, 1, 2}
	switch {
	case g.stack && o.Height < 16:
		// Keep the nine-pixel arch on short screens, even when wide.
	case g.stack && width >= 78:
		f, extent, arc = title, 57, [9]int{3, 2, 1, 1, 0, 0, 0, 1, 2}
	case width >= 51 && h >= 14 && (!g.stack || width >= 72):
		f, extent, arc = regular, 48, [9]int{3, 2, 1, 0, 0, 0, 0, 1, 2}
	case width >= 43 && h >= 14:
	case width >= 43:
		f, extent, arc = small, 41, [9]int{}
	case h >= 14:
		y := (h - 13) / 2
		c.word(p, "lazy", (width-17)/2-1, y, small, [9]int{})
		c.word(p, "clash", (width-22)/2, y+7, small, [9]int{})
		return
	default:
		// The compact scene uses a native text wordmark below 7 rows.
		return
	}
	x, y := (width-extent)/2, max(1, (h-16)/2)
	if g.stack {
		x, y = 0, 1
		p.x = (o.Width - extent*g.zoom) / 2
		if g.y < 14*g.zoom {
			// Share the spare row between the top margin and the ears.
			p.y -= g.zoom / 2
		}
	} else if h < 14 {
		y = (h - 7) / 2
	}
	zx := c.word(p, "lazyclash", x, y, f, arc)
	if o.Pet > 0 {
		return
	}
	// The little Z beside the cat rises first. The next follows half a
	// second later. Keep one empty pixel below the large, stationary Z.
	lift := func(delay int) int {
		t := max(0, o.Frame-delay) % 32
		return max(0, (min(t, 18-t)+2)/4)
	}
	switch {
	case g.stack:
		gap := max(0, g.y-p.y-14*g.zoom) / g.zoom
		// Leave one pixel clear even when the left ear flicks towards the Z.
		zx = min(zx, (g.x+g.size/4-p.x)/g.zoom-9)
		if o.Height < 16 {
			c.stamp(p, zx, 12-lift(4), small['z'], true)
			c.stamp(p, zx-5, 17-lift(0), tinyZ, true)
			return
		}
		c.stamp(p, zx+1, max(12, 13+gap/3-lift(4)), small['z'], true)
		c.stamp(p, max(-p.x/g.zoom, zx-4), 19+2*gap/3-lift(0), tinyZ, true)
	case h >= 20:
		c.stamp(p, zx+6, max(y+10, h-7-lift(4)), small['z'], true)
		c.stamp(p, zx+15, h-5-lift(0), tinyZ, true)
	}
}
