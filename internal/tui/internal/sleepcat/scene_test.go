package sleepcat

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

var sizes = [][2]int{
	{40, 5}, {40, 6}, {56, 7}, {56, 8}, {64, 14}, {72, 9}, {76, 10}, {80, 13}, {84, 14}, {96, 17}, {100, 18},
	{48, 56}, {214, 11}, {128, 28}, {135, 31}, {214, 40}, {321, 60},
}

func TestSceneFitsCells(t *testing.T) {
	for _, size := range sizes {
		for _, light := range []bool{false, true} {
			for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
				o := Options{Width: size[0], Height: size[1], Light: light, Indexed: profile == colorprofile.ANSI256}
				rows := Render(o)
				if len(rows) != o.Height {
					t.Fatalf("%+v has %d rows", o, len(rows))
				}
				content := theme.Adapt(strings.Join(rows, "\n"), profile, light)
				if !strings.Contains(content, "▀") {
					t.Fatalf("missing artwork for %+v", o)
				}
				for i, row := range strings.Split(content, "\n") {
					if w := ansi.StringWidth(row); w != o.Width {
						t.Fatalf("%+v row %d width %d", o, i, w)
					}
				}
			}
		}
	}
}

func TestRegions(t *testing.T) {
	for w := 40; w <= 360; w++ {
		for h := 5; h <= 80; h++ {
			o := Options{Width: w, Height: h}
			cat, sky := Regions(o)
			if layout.Overlap(cat, sky) {
				t.Fatalf("overlap for %+v", o)
			}
			for _, r := range []layout.Region{cat, sky} {
				if visible, ok := layout.Clip(r, 0, 0, w, h); !ok || visible != r {
					t.Fatalf("off-screen target for %+v: %+v", o, r)
				}
			}
			z := o.geometry().zoom
			if cat.W > 40*z || cat.W < 14*z || cat.W%(2*z) != 0 {
				t.Fatalf("cat is outside stencil size for %+v", o)
			}
		}
	}
}

func TestLargeSpritesRepeatEverySourcePixelOnBothAxes(t *testing.T) {
	// Use an even width for the 40-pixel cat and an odd one for the
	// 57-pixel logo so that centering introduces no half-pixel offsets.
	for _, part := range []struct {
		name  string
		width int
		draw  func(Options, pixels, geometry, scenery)
	}{
		{"cat", 96, Options.cat},
		{"wordmark", 95, Options.wordmark},
	} {
		o := Options{Width: part.width, Height: 18, Frame: 4}
		source := canvas(o.Width, 2*o.Height)
		part.draw(o, source, o.geometry(), o.palette())
		for _, scale := range []int{2, 3, 4} {
			big := o
			big.Width *= scale
			big.Height *= scale
			dst := canvas(big.Width, 2*big.Height)
			part.draw(big, dst, big.geometry(), big.palette())
			for y, row := range dst {
				for x, got := range row {
					if want := source[y/scale][x/scale]; got != want {
						t.Fatalf("%s at %dx (%+v): pixel %d,%d = %q, want %q", part.name, scale, big, x, y, got, want)
					}
				}
			}
		}
	}
}

func TestWordmarkClearsTheEarsAndSkyControl(t *testing.T) {
	// Include both sides of lettering and scale changes, with the Zs at
	// both ends of their drift. Check individual pixels, not bounding boxes.
	for _, size := range [][2]int{
		{46, 24}, {64, 14}, {72, 16}, {78, 16}, {80, 13}, {80, 17}, {85, 18}, {95, 18}, {128, 30}, {128, 31},
		{135, 31}, {168, 33}, {168, 36}, {168, 37}, {214, 40}, {214, 49}, {215, 11}, {320, 75},
	} {
		for _, frame := range []int{0, 4, 8, 15, 18, 20} {
			// At frames 18 and 20, both the left ear and the Zs move.
			o := Options{Width: size[0], Height: size[1], Light: true, Frame: frame}
			g, c := o.geometry(), o.palette()
			logo := canvas(o.Width, 2*o.Height)
			objects := canvas(o.Width, 2*o.Height)
			o.wordmark(logo, g, c)
			o.orb(objects, g, c)
			o.cat(objects, g, c)
			for y, row := range logo {
				for x, pixel := range row {
					if pixel != "" && objects[y][x] != "" {
						t.Fatalf("wordmark collision at %d,%d in %+v", x, y, o)
					}
				}
			}
		}
	}
}

func TestStarsPulseIndependentlyAndFadeAtDawn(t *testing.T) {
	o := Options{Width: 80, Height: 16}
	// These two stars in the compact sky used to blink in discrete steps.
	var a, b []int
	for o.Frame = 0; o.Frame < 64; o.Frame++ {
		a = append(a, o.starlight(7, 9))
		b = append(b, o.starlight(19, 17))
	}
	if slices.Equal(a, b) {
		t.Fatal("stars pulsed in lockstep")
	}
	for _, levels := range [][]int{a, b} {
		if slices.Min(levels) <= 0 || slices.Max(levels)-slices.Min(levels) < 4 {
			t.Fatalf("expected visible variation without blinking out: %v", levels)
		}
		for i := 1; i < len(levels); i++ {
			if abs(levels[i]-levels[i-1]) > 1 {
				t.Fatalf("abrupt brightness change: %v", levels)
			}
		}
	}
	o.Light = true
	prev := o.starlight(7, 9) // Noon.
	for o.Transition = 5; o.Transition >= 3; o.Transition-- {
		now := o.starlight(7, 9)
		if now <= prev {
			t.Fatalf("star failed to brighten at dusk step %d", o.Transition)
		}
		prev = now
	}
}

func TestOrbEasesSymmetricallyBehindTheRidge(t *testing.T) {
	o := Options{Width: 120, Height: 21}
	g := o.geometry()
	prev, speed := g.sunY, 0
	for step := 1; step <= 5; step++ {
		o.Transition, o.Light = step, true
		y := o.orbY(g)
		o.Light = false
		if y != o.orbY(g) || y-prev <= speed {
			t.Fatalf("expected mirrored, accelerating descent at step %d: %d to %d", step, prev, y)
		}
		prev, speed = y, y-prev
	}
	if prev != 2*o.Height {
		t.Fatal("disc did not disappear behind the ridge")
	}
}

func TestDaylightReversesAtTheSameFrame(t *testing.T) {
	o := Options{Width: 96, Height: 17}
	previous := Render(o)
	for i := 1; i <= 9; i++ {
		o.Transition, o.Light = i, true
		frame := Render(o)
		lake := Lake(o, 5)
		o.Transition, o.Light = 10-i, false
		if slices.Equal(frame, previous) || !slices.Equal(frame, Render(o)) || !slices.Equal(lake, Lake(o, 5)) {
			t.Fatalf("transition is not reversible at %d", i)
		}
		previous = frame
	}
}

func TestAboutCabinFitsBesideTheCat(t *testing.T) {
	for _, tc := range []struct {
		width, height int
		visible       bool
	}{
		{60, 15, false}, {80, 17, false}, {95, 18, false}, {96, 18, true},
		{120, 21, true}, {160, 31, true}, {239, 43, true},
	} {
		o := Options{Width: tc.width, Height: tc.height}
		g := o.geometry()
		for _, window := range []string{"#ffcd78", "#457d94"} {
			p := canvas(o.Width, 2*o.Height)
			o.sky(p, g, o.palette())
			visible := false
			for _, row := range p {
				if slices.Contains(row[g.x+g.size:], window) {
					visible = true
					break
				}
			}
			if visible != tc.visible {
				t.Fatalf("cabin visible = %t at %+v", visible, o)
			}
			o.Light = true
		}
	}
}

func TestSleepingFaceAndPetHeart(t *testing.T) {
	for _, size := range [][2]int{{56, 14}, {60, 15}, {64, 13}, {80, 13}, {64, 14}, {80, 18}, {96, 18}, {120, 26}, {128, 28}, {160, 39}, {196, 48}} {
		o := Options{Width: size[0], Height: size[1]}
		g, c := o.geometry(), o.palette()
		for _, frame := range []int{0, 14, 36, 57} {
			o.Frame = frame
			art := canvas(o.Width, o.Height*2)
			o.sky(art, g, c)
			o.wordmark(art, g, c)
			o.cat(art, g, c)
			base := canvas(o.Width, o.Height*2)
			resting := o
			resting.Frame = 0
			resting.cat(base, g, c)
			for y, row := range base {
				for x, v := range row {
					if (v == eye) != (art[y][x] == eye) || art[y][x] == heartColor {
						t.Fatalf("unexpected face or heart at %d,%d in %+v", x, y, o)
					}
				}
			}
		}
		if !g.stack {
			continue
		}
		for o.Pet = 1; o.Pet <= 8; o.Pet++ {
			art := canvas(o.Width, o.Height*2)
			o.sky(art, g, c)
			o.wordmark(art, g, c)
			o.cat(art, g, c)
			hearts := 0
			for _, row := range art {
				for _, v := range row {
					if v == heartColor {
						hearts++
					}
				}
			}
			if hearts != 11*g.zoom*g.zoom {
				t.Fatalf("clipped pet heart at %+v (%d pixels)", o, hearts)
			}
		}
	}
}

func TestCatMotion(t *testing.T) {
	o := Options{Width: 96, Height: 18}
	// Compare the cat in isolation so that sky animation can't hide a
	// frozen or missing gesture.
	draw := func() []string {
		p := canvas(o.Width, o.Height*2)
		o.cat(p, o.geometry(), o.palette())
		return slices.Concat(p...)
	}
	idle := draw()
	for _, frame := range []int{12, 16, 36} {
		o.Frame = frame
		if slices.Equal(idle, draw()) {
			t.Fatalf("expected motion at frame %d", frame)
		}
	}
}

func BenchmarkRender(b *testing.B) {
	for _, o := range []Options{{Width: 96, Height: 17}, {Width: 214, Height: 40}} {
		b.Run(fmt.Sprintf("%dx%d", o.Width, o.Height), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				Render(o)
				o.Frame++
			}
		})
	}
}
