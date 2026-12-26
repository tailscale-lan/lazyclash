package sleepcat

// All three stencils share eight shades of blue. Resample only the fur
// so the eyes and little mouth stay sharp on the destination grid.
var fur = [...]string{
	"............43..........................",
	"...........4433.........55..............",
	"...........4433........455..............",
	"..........444333......4455..............",
	".........444445577...34455.....5555.....",
	"........4445666777766444554....666554...",
	"........4445566666665544554....5556554..",
	".......43444555666555544454....4445554..",
	"......3333444455555544433342.....345544.",
	".....3233334444444444433333201....34554.",
	".....32233333444444433333223022....3454.",
	".....222333333333333333332231222...3443.",
	".....2222333333333333333222223321..3443.",
	".....3322133333333333332222223322133433.",
	"..666654431233333333221122222433213443..",
	".5566554433022332345655421112433213332..",
	"4445544433312213566555443301243321222...",
	"334444333332113444444433330224332112....",
	"3333333323311233333333323112233221......",
	".333333212100233333333311122233211......",
}

var smallFur = [...]string{
	"........43..................",
	"........43......45..........",
	".......4433....445..........",
	"......4455677644454...655...",
	".....44556676655454..55555..",
	".....33455555554444...44554.",
	"....33334444444433311...454.",
	"...3233333444333332212..3443",
	"....2233333333333222222.344.",
	"...532123333333322223321343.",
	".56654312333344331223322432.",
	"44554433122466544312332132..",
	"334333330144444333123321....",
	"333332210233333321222321....",
}

var tinyFur = [...]string{
	"....4...5.....",
	"...445.45.....",
	"..44566544....",
	"..334443321.66",
	"..2333332232.5",
	".5422344313234",
	"333313333231..",
}

var blue = [...]string{"#081c41", "#0a2350", "#0c2b60", "#10336d", "#153e80", "#174a92", "#1c58a6", "#2268ba"}
var indexedBlue = [...]string{"#00005f", "#00005f", "#000087", "#005f87", "#005faf", "#005faf", "#0087d7", "#0087d7"}

type pose struct {
	content         bool
	ear, back, tail int
}

func (o Options) pose() pose {
	f := max(0, o.Frame)
	var p pose
	if o.Pet > 0 {
		p.content = true
		p.tail = max(0, min(o.Pet, 9-o.Pet)/2)
		if o.Pet <= 3 {
			p.ear = 1
		}
	} else {
		if f%24 >= 8 && f%24 < 18 {
			p.back = 1
		}
		if f%40 >= 12 && f%40 < 20 {
			p.tail = min(f%40-12, 20-f%40) / 2
		}
		if f%73 == 36 || f%73 == 38 {
			p.ear = 1
		}
	}
	return p
}

func (o Options) cat(dst pixels, g geometry, c scenery) {
	pose := o.pose()
	ink := blue
	edge, shadow, halo := "#487cbb", "#172539", "#2a4765"
	if o.Indexed {
		ink = indexedBlue
		edge, shadow, halo = "#5f87af", "#1c1c1c", "#303030"
	}
	if c.day {
		edge, shadow, halo = "#fffefa", "#c3d1e5", "#dce5f1"
	}

	p := sprite{dst, g.x, g.y, g.zoom}
	w := g.size / g.zoom
	h := w / 2
	stencil := fur[:]
	if w <= 28 {
		stencil = smallFur[:]
	}
	if w < 18 {
		stencil = tinyFur[:]
	}
	// Draw the outline first, then refill the interior. The shoulder
	// breathes, while the tail and ear tips move about fixed roots.
	var grid [len(fur)][2 * len(fur)]byte
	for j := 0; j < h; j++ {
		for i := 0; i < w; i++ {
			x, y := i, j
			switch {
			case i >= w*3/4 && j < h*3/4:
				x += pose.tail * (h - j) / h
			case i >= w*5/8 && j > h/4 && j < h*3/4:
				y += pose.back
			case i < w*5/8 && j < h*3/4:
				if j < h/4 && i < w/2 {
					x += pose.ear
				}
			}
			if x >= w {
				continue
			}
			sx := min(len(stencil[0])-1, (2*x+1)*len(stencil[0])/(2*w))
			sy := min(len(stencil)-1, (2*y+1)*len(stencil)/(2*h))
			v := stencil[sy][sx]
			if v == '.' {
				continue
			}
			grid[j][i] = v
			p.put(i, j-1, edge)
			p.put(i-1, j, edge)
			p.put(i+1, j, halo)
			p.put(i, j+1, halo)
		}
	}
	for x := 1; x < w-1; x++ {
		p.put(x, h, shadow)
	}
	for j := 0; j < h; j++ {
		for i := 0; i < w; i++ {
			if v := grid[j][i]; v != 0 {
				p.put(i, j, ink[v-'0'])
			}
		}
	}
	pose.face(p, w)
}

const eye = "#f3faff"

func (s pose) face(p sprite, w int) {
	h := w / 2
	y := min((54*h+50)/100, h-4)
	// The zoomed stencils have room for the full sleeping expression.
	// Keep its bottom row above the paws even in the shortest composition.
	full := w >= 36 || p.zoom > 1
	if p.zoom > 1 {
		y = min(y, h-8)
	} else if w >= 24 && w < 32 {
		y-- // Leave a clear row between the eyelids and the little mouth.
	}
	left := (27*w + 50) / 100
	right := max(left+4, w/2)
	for _, x := range []int{left, right} {
		row := y
		if x == right && full {
			row++
		}
		l, r := 1, 1
		if w >= 32 || full {
			l, r = 2, 2
		} else if w >= 24 {
			r = 2
		}
		// A stroke turns the resting eyelids into happy arcs.
		tip, middle := row, row+1
		if s.content {
			tip, middle = middle, tip
		}
		p.put(x-l, tip, eye)
		p.put(x+r, tip, eye)
		for i := 1 - l; i < r; i++ {
			p.put(x+i, middle, eye)
		}
	}
	x := (left + right) / 2
	y += 2
	if full || w >= 24 {
		y++
	}
	p.put(x, y, eye)
	if full || w >= 24 {
		p.put(x-2, y, "#769bd1")
		p.put(x+2, y, "#769bd1")
		p.put(x-1, y+1, eye)
		p.put(x+1, y+1, eye)
	}
}

const heartColor = "#ff708e"

func (o Options) heart(p pixels, g geometry) {
	x := g.x + g.size/4 - (10-o.Pet/3)*g.zoom
	y := max(12*g.zoom, g.y+(2-o.Pet/2)*g.zoom)
	heart := sprite{p, x, y, g.zoom}
	for j, row := range [...]string{" # # ", "#####", " ### ", "  #  "} {
		for i, ch := range row {
			if ch == '#' {
				heart.put(i, j, heartColor)
			}
		}
	}
}
