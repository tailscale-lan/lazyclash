package frame

import (
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"image"
	"slices"
	"strings"
	"testing"
)

func TestWindowMeasuresFixedRowsBeforeScrolling(t *testing.T) {
	for _, tc := range []struct {
		name                string
		window              Window
		x, y, width, height int
		sidebar             bool
	}{
		{"narrow setup", Window{Page: "overview", Width: 37, Height: 14, InlineInstall: true}, 0, 2, 37, 11, false},
		{"short proxies", Window{Page: "proxies", Width: 90, Height: 18, HasHeaderActions: true, BodyTopRows: 2, BodyRange: true}, 2, 5, 86, 11, false},
		{"expanded transfer", Window{Width: 96, Height: 17, InstallOnly: true, HideKeyHints: true, BodyTopRows: 1}, 0, 1, 96, 16, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := tc.window.Measure()
			if g.X != tc.x || g.Y != tc.y || g.Width != tc.width || g.Height != tc.height || g.Sidebar != tc.sidebar {
				t.Fatalf("unexpected body bounds %+v", g)
			}
		})
	}
}

func TestBodyPaintClipsRowsAndHitsAtTheSamePinnedEdge(t *testing.T) {
	g := Geometry{X: 3, Width: 5, ContentY: 1, Y: 2, Height: 3}
	fixed := func(id string) layout.Block {
		return layout.Block{Lines: []string{id}, Targets: []layout.Region{{ID: id, W: 5, H: 1}}}
	}
	item := layout.Region{ID: "item", Y: 7, W: 6, H: 2, InputWidth: 2, TitleRow: 1, Tooltip: layout.Tooltip{Owner: "item", TextAnchor: image.Rect(0, 0, 2, 1)}}
	b := Body{Top: fixed("tools"), Pinned: fixed("group"), Start: 7, Total: 10, Block: layout.Block{Lines: []string{"mask", "body", "tail"}, Targets: []layout.Region{item, {ID: "earlier", Y: 3, W: 2, H: 2}}}}
	scroll, total := b.Viewport(100, g.Height)
	if scroll != 7 || total != 10 {
		t.Fatalf("end of window: scroll=%d total=%d", scroll, total)
	}
	var lines []string
	var hits []layout.Region
	off := b.Paint(g, scroll, "item", func(x, y int, s string) {
		if x != g.X || y != g.ContentY+len(lines) {
			t.Fatalf("paint at %d,%d", x, y)
		}
		lines = append(lines, strings.TrimSpace(s))
	}, func(hit layout.Region) { hits = append(hits, hit) })
	if !slices.Equal(lines, []string{"tools", "group", "body", "tail"}) || len(hits) != 3 || hits[0].Y != 1 || hits[1].Y != 2 || hits[0].ID != "tools" || hits[1].ID != "group" {
		t.Fatalf("paint=%q hits=%+v", lines, hits)
	}
	visible, ok := b.Project(g, scroll, item)
	if !ok || visible != hits[2] || visible.Y != 3 || visible.X != 3 || visible.W != 5 || visible.H != 1 || visible.InputWidth != 0 || !visible.PointerOnly || visible.Tooltip.Owner != "" || off != item {
		t.Fatalf("hidden title remained actionable or lost its offscreen hint: %+v, %+v", visible, off)
	}
	b.Total = 0
	if top, rows := b.Viewport(-1, 5); top != 0 || rows != len(b.Lines) {
		t.Fatalf("full document top=%d total=%d", top, rows)
	}
}
