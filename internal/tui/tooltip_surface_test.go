package tui

import (
	"image"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestTooltipSurfacePlacement(t *testing.T) {
	m := Model{width: 20, height: 11, colorProfile: colorprofile.ANSI}
	area := layout.Region{X: 2, Y: 1, W: 16, H: 9}
	m.screen = strings.TrimSuffix(strings.Repeat(strings.Repeat(".", m.width)+"\n", m.height), "\n")
	for _, tc := range []struct {
		name   string
		anchor layout.Region
		toast  layout.Region
		want   layout.Region
	}{
		{"center above wide control", layout.Region{X: 6, Y: 5, W: 6, H: 2}, layout.Region{}, layout.Region{X: 5, Y: 2, W: 8, H: 3}},
		{"top left", layout.Region{X: 2, Y: 1, W: 1, H: 1}, layout.Region{}, layout.Region{X: 2, Y: 2, W: 8, H: 3}},
		{"bottom right", layout.Region{X: 17, Y: 9, W: 1, H: 1}, layout.Region{}, layout.Region{X: 10, Y: 6, W: 8, H: 3}},
		{"toast above overlaps centered box", layout.Region{X: 8, Y: 5, W: 1, H: 1}, layout.Region{X: 3, Y: 3, W: 2, H: 1}, layout.Region{X: 4, Y: 6, W: 8, H: 3}},
		{"toast beside box", layout.Region{X: 8, Y: 5, W: 1, H: 1}, layout.Region{X: 12, Y: 3, W: 2, H: 1}, layout.Region{X: 4, Y: 2, W: 8, H: 3}},
		{"toast below", layout.Region{X: 8, Y: 5, W: 1, H: 1}, layout.Region{X: 3, Y: 6, W: 6, H: 1}, layout.Region{X: 4, Y: 2, W: 8, H: 3}},
		{"covered icon", layout.Region{X: 5, Y: 4, W: 1, H: 1}, layout.Region{X: 3, Y: 4, W: 6, H: 1}, layout.Region{}},
		{"outside the body", layout.Region{X: 18, Y: 4, W: 1, H: 1}, layout.Region{}, layout.Region{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var notifications []notice.Overlay
			if tc.toast.W > 0 {
				notifications = []notice.Overlay{{Bounds: tc.toast}}
			}
			screen, bounds := m.renderTooltip("说明", tc.anchor, area, notifications)
			if bounds != tc.want {
				t.Fatalf("expected %+v, got %+v", tc.want, bounds)
			}
			rows := strings.Split(ansi.Strip(screen), "\n")
			for y, row := range rows {
				want := strings.Repeat(".", m.width)
				if y >= bounds.Y && y < bounds.Y+bounds.H {
					box := []string{"┌──────┐", "│ 说明 │", "└──────┘"}[y-bounds.Y]
					want = strings.Repeat(".", bounds.X) + box + strings.Repeat(".", m.width-bounds.X-bounds.W)
				}
				if row != want {
					t.Fatalf("row %d: got %q, want %q", y, row, want)
				}
			}
		})
	}
}

func TestTooltipPrefersFreeCellsAndMoreCompleteText(t *testing.T) {
	m := Model{width: 20, height: 8, colorProfile: colorprofile.TrueColor}
	area := layout.Region{W: m.width, H: m.height}
	anchor := layout.Region{X: 9, Y: 4, W: 1, H: 1}
	// The four-cell box starts at column 7. Either half of a wide glyph matters.
	for _, tc := range []struct {
		name         string
		above, below string
		wantY        int
	}{
		{"blank on both sides", "", "", 2},
		{"label outside box", "left", "", 2},
		{"wide glyph at left edge", "      界", "", 5},
		{"wide glyph at right edge", "          界", "", 5},
		{"text below", "", "       x", 2},
		{"text on both sides", "       x", "       y", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := make([]string, m.height)
			rows[2], rows[6] = tc.above, tc.below
			for i, line := range rows {
				rows[i] = theme.Render(layout.Pad(line, m.width), theme.Foreground, theme.Panel, false)
			}
			m.screen = strings.Join(rows, "\n")
			_, box := m.renderTooltip("AB\nCD", anchor, area, nil)
			if box.Y != tc.wantY || box.H != 2 {
				t.Fatalf("got %+v, want two lines at y=%d", box, tc.wantY)
			}
		})
	}
	for _, tc := range []struct{ anchorY, wantY int }{{2, 3}, {5, 0}} {
		anchor.Y = tc.anchorY
		screen, box := m.renderTooltip("A\nB\nC\nD\nE\nF", anchor, area, nil)
		if box.H != 5 || box.Y != tc.wantY || !strings.Contains(ansi.Strip(screen), "…") {
			t.Fatalf("expected five rows and truncation at y=%d, got %+v", tc.wantY, box)
		}
	}
}

func TestTooltipKeepsAdjacentIconsOnTheSameSideWhenTied(t *testing.T) {
	for _, keyboard := range []bool{false, true} {
		m := Model{width: 40, height: 7, colorProfile: colorprofile.TrueColor}
		area := layout.Region{W: m.width, H: m.height}
		icon := func(id string, x int) layout.Region {
			return layout.Region{ID: id, X: x, Y: 3, W: 4, H: 1, Tooltip: layout.Tooltip{Text: "Go", OnFocus: true}}
		}
		first, next, far := icon("first", 4), icon("next", 10), icon("far", 30)
		tip := &m.tooltip
		tip.anchors = []layout.Region{first, next, far}
		m.screen = "\n\n     x\n\n\n\n"
		show := func(hit layout.Region, wantY int) {
			t.Helper()
			if keyboard {
				tip.leaveIcon()
				tip.delayFocus(hit.ID)
				tip.showFocused(tip.pendingFocus, hit.ID)
			} else {
				tip.motion(hit.ID, image.Pt(hit.X, hit.Y))
				tip.showAfterDelay(tip.generation)
			}
			_, box := m.renderTooltip(hit.Tooltip.Text, hit, area, nil)
			if tip.open != hit.ID || box.Y != wantY {
				t.Fatalf("keyboard=%v icon=%s got %+v, want y=%d", keyboard, hit.ID, box, wantY)
			}
		}
		show(first, 4)
		show(next, 4)
		show(far, 2)
		show(first, 4)
		m.screen = "\n\n     x\n\n           y\n\n"
		show(next, 2) // A free side takes priority over consistency.
	}
}

func TestTooltipSurfacePlacementAtName(t *testing.T) {
	m := Model{width: 20, height: 10, colorProfile: colorprofile.TrueColor}
	m.screen = strings.TrimSuffix(strings.Repeat(strings.Repeat(".", m.width)+"\n", m.height), "\n")
	for _, tc := range []struct {
		name            string
		x, y, aboveRows int
		toast           layout.Region
		want            layout.Region
	}{
		{"above the name", 4, 5, 1, layout.Region{}, layout.Region{X: 5, Y: 5, W: 6, H: 1}},
		{"below without free rows above", 4, 5, 0, layout.Region{}, layout.Region{X: 5, Y: 7, W: 6, H: 1}},
		{"below at body top", 4, 1, 1, layout.Region{}, layout.Region{X: 5, Y: 3, W: 6, H: 1}},
		{"below an overlapping toast", 4, 5, 2, layout.Region{X: 5, Y: 5, W: 6, H: 1}, layout.Region{X: 5, Y: 7, W: 6, H: 1}},
		{"clamp at the right edge", 15, 5, 1, layout.Region{}, layout.Region{X: 14, Y: 5, W: 6, H: 1}},
		{"within the body at the bottom", 4, 7, 1, layout.Region{}, layout.Region{X: 5, Y: 7, W: 6, H: 1}},
		{"no room in either direction", 4, 7, 0, layout.Region{}, layout.Region{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			anchor := layout.Region{X: tc.x, Y: tc.y, W: 5, H: 4, Tooltip: layout.Tooltip{TextAnchor: image.Rect(2, 1, 5, 2), AboveRows: tc.aboveRows}}
			var notifications []notice.Overlay
			if tc.toast.W > 0 {
				notifications = []notice.Overlay{{Bounds: tc.toast}}
			}
			_, bounds := m.renderTooltip("说明", anchor, layout.Region{Y: 2, W: m.width, H: 7}, notifications)
			if bounds != tc.want {
				t.Fatalf("expected %+v, got %+v", tc.want, bounds)
			}
		})
	}
}

func TestTooltipSurfaceClipsBelowWhenTheNameCannotFitAbove(t *testing.T) {
	m := Model{width: 20, height: 8, colorProfile: colorprofile.TrueColor}
	m.screen = strings.TrimSuffix(strings.Repeat(strings.Repeat(".", m.width)+"\n", m.height), "\n")
	anchor := layout.Region{X: 4, Y: 4, W: 5, H: 4, Tooltip: layout.Tooltip{TextAnchor: image.Rect(2, 1, 5, 2), AboveRows: 2}}
	content := strings.Repeat("香港", 15)
	screen, bounds := m.renderTooltip(content, anchor, layout.Region{W: m.width, H: 7}, nil)
	if bounds.Y != 6 || bounds.H != 1 || !strings.Contains(screen, "…") {
		t.Fatalf("tooltip should use the single row below with a truncation marker: %+v", bounds)
	}
}

func TestTooltipFrameMatchesTerminalPalette(t *testing.T) {
	for _, tc := range []struct {
		name    string
		profile colorprofile.Profile
		noColor bool
		framed  bool
	}{
		{"truecolor", colorprofile.TrueColor, false, false},
		{"256", colorprofile.ANSI256, false, false},
		{"16", colorprofile.ANSI, false, true},
		{"monochrome", colorprofile.ASCII, false, true},
		{"NO_COLOR", colorprofile.TrueColor, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := Model{width: 12, height: 7, colorProfile: tc.profile, noColor: tc.noColor}
			row := theme.Render(strings.Repeat(".", m.width), theme.Foreground, theme.Raised, false)
			m.screen = strings.TrimSuffix(strings.Repeat(row+"\n", m.height), "\n")
			// Only a borderless tooltip fits in the single row above the icon.
			anchor := layout.Region{X: 10, Y: 1, W: 1, H: 1}
			var bounds layout.Region
			m.screen, bounds = m.renderTooltip("说明", anchor, layout.Region{W: m.width, H: m.height - 1}, nil)
			want := layout.Region{X: 6, Y: 0, W: 6, H: 1}
			lines := []string{" 说明 "}
			if tc.framed {
				want = layout.Region{X: 4, Y: 2, W: 8, H: 3}
				lines = []string{"┌──────┐", "│ 说明 │", "└──────┘"}
			}
			if bounds != want {
				t.Fatalf("got bounds %+v, want %+v", bounds, want)
			}
			view := m.View().Content
			rows := strings.Split(ansi.Strip(view), "\n")
			for i, line := range lines {
				if got := ansi.Cut(rows[bounds.Y+i], bounds.X, bounds.X+bounds.W); got != line {
					t.Fatalf("row %d: got %q, want %q", i, got, line)
				}
			}
			if !tc.framed {
				cells := uv.NewScreenBuffer(m.width, m.height)
				uv.NewStyledString(view).Draw(cells, cells.Bounds())
				body := cells.CellAt(bounds.X+1, bounds.Y).Style
				padding := cells.CellAt(bounds.X, bounds.Y).Style
				base := cells.CellAt(anchor.X, anchor.Y).Style
				if padding.Bg != body.Bg || terminalContrast(base.Bg, body.Bg) < 1.5 || terminalContrast(body.Fg, body.Bg) < 4.5 {
					t.Fatalf("borderless surface lost its fill or contrast: text %v, fill %v, padding %v, base %v", body.Fg, body.Bg, padding.Bg, base.Bg)
				}
			}
		})
	}
}

func TestTooltipSurfaceRewrapsStyledGraphemesOnResize(t *testing.T) {
	content := "\x1b[1m甲乙👩‍💻e\u0301丙丁\x1b[0m"
	m := Model{width: 32, height: 8, colorProfile: colorprofile.TrueColor}
	anchor := layout.Region{X: 3, Y: 1, W: 1, H: 1}
	for _, width := range []int{24, 10} {
		area := layout.Region{X: 3, Y: 1, W: width, H: 6}
		screen, bounds := m.renderTooltip(content, anchor, area, nil)
		if bounds.X != area.X || bounds.Y != anchor.Y+1 || bounds.W > width {
			t.Fatalf("wrapped tooltip %+v should fit below the icon in %+v", bounds, area)
		}
		assertCanvas(t, screen, m.width, m.height)
		cells := uv.NewScreenBuffer(m.width, m.height)
		cells.Method = ansi.GraphemeWidth
		uv.NewStyledString(screen).Draw(cells, cells.Bounds())
		var body strings.Builder
		for y := bounds.Y; y < bounds.Y+bounds.H; y++ {
			for x := bounds.X + 1; x < bounds.X+bounds.W-1; x++ {
				cell := cells.CellAt(x, y)
				if cell.Content == "" || cell.Content == " " {
					continue
				}
				if cell.Style.Attrs&uv.AttrBold == 0 {
					t.Fatalf("style lost at (%d,%d) on width %d: %+v", x, y, width, cell)
				}
				body.WriteString(cell.Content)
			}
		}
		if body.String() != ansi.Strip(content) {
			t.Fatalf("wrapped text at width %d: %q", width, body.String())
		}
	}

	m.width, m.height = 10, 2
	for _, y := range []int{0, 1} {
		anchor := layout.Region{X: 3, Y: y, W: 1, H: 1}
		screen, bounds := m.renderTooltip(content, anchor, layout.Region{W: m.width, H: m.height}, nil)
		assertCanvas(t, screen, m.width, m.height)
		if bounds.H != 1 || bounds.Y == y || !strings.Contains(ansi.Strip(screen), "…") {
			t.Fatalf("expected clipped text in the only free row:\n%s", ansi.Strip(screen))
		}
	}
}
