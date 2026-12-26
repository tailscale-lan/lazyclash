package tui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
)

func overviewWebsiteDragModel(t *testing.T, count int) (Model, *fakeBackend) {
	t.Helper()
	sites := prefs.DefaultWebsites()
	if count < len(sites) {
		sites = sites[:count]
	}
	for i := len(sites); i < count; i++ {
		sites = append(sites, prefs.Website{Name: fmt.Sprintf("Site %d", i), URL: fmt.Sprintf("https://%d.example/", i)})
	}
	b := &fakeBackend{prefs: prefs.Values{Websites: sites}, snapshot: newOverviewPTYBackend("running").snapshot}
	m := newTestModel(t.Context(), b, "en")
	m.busy = false
	m.adoptSnapshot(b.snapshot)
	m.width, m.height, m.focus = 160, 48, "website.all"
	m.layout()
	return m, b
}

func TestOverviewWebsiteSingleNameFocusesStoppedSite(t *testing.T) {
	m, _ := overviewWebsiteDragModel(t, 1)
	m.snapshot.Service.Active, m.snapshot.Service.State = false, "inactive"
	m.layout()
	site := m.overview.Sites()[0]
	name := websitePointer(t, m, overview.WebsiteDragID(site))
	m, _ = update(m, tea.MouseClickMsg(name))
	m, _ = update(m, tea.MouseReleaseMsg(name))
	if m.focus != overview.WebsiteActionID(site) || m.overview.Dragging() || m.busy || m.overview.WebsiteTestsPending() {
		t.Fatal("a single stopped website should receive management focus without starting a drag or probe")
	}
}

func websitePointer(t *testing.T, m Model, id string) tea.Mouse {
	t.Helper()
	hit := findTarget(t, m, id)
	return tea.Mouse{X: hit.X + hit.W/2, Y: hit.Y, Button: tea.MouseLeft}
}

func websiteArrowPointer(t *testing.T, m Model, site prefs.Website, arrow string) tea.Mouse {
	t.Helper()
	hit := findTarget(t, m, "website.drop."+site.URL)
	lines := strings.Split(m.screen, "\n")
	for y := hit.Y; y < hit.Y+hit.H; y++ {
		face := ansi.Strip(ansi.Cut(lines[y], hit.X, hit.X+hit.W))
		if prefix, _, ok := strings.Cut(face, arrow); ok {
			return tea.Mouse{X: hit.X + ansi.StringWidth(prefix), Y: y, Button: tea.MouseLeft}
		}
	}
	t.Fatalf("%s is missing from the drop target for %s", arrow, site.Name)
	return tea.Mouse{}
}

func TestOverviewWebsiteHoverGripAcceptsImmediateDrag(t *testing.T) {
	m, _ := overviewWebsiteDragModel(t, 3)
	site := m.overview.Sites()[0]
	nameID := overview.WebsiteDragID(site)
	name := findTarget(t, m, nameID)
	text := tea.Mouse{X: name.X, Y: name.Y, Button: tea.MouseLeft}
	grip := tea.Mouse{X: name.X - 2, Y: name.Y, Button: tea.MouseLeft}
	hover := func(p tea.Mouse) {
		m, _ = update(m, tea.MouseMotionMsg{X: p.X, Y: p.Y})
	}
	hasGrip := func() bool { return strings.Contains(ansi.Strip(m.screen), "⠿") }

	hover(text)
	if m.hover != nameID || !hasGrip() {
		t.Fatal("hovering the name should immediately reveal its grip")
	}
	for _, start := range []tea.Mouse{text, grip} {
		hover(start)
		if m.hover != nameID || !hasGrip() {
			t.Fatal("moving between the name and its grip cleared the hover")
		}
		var cmd tea.Cmd
		m, cmd = update(m, tea.MouseClickMsg(start))
		if cmd != nil || !m.overview.Dragging() || !hasGrip() {
			t.Fatal("pressing the name or grip should immediately begin the same drag")
		}
		m, _ = update(m, tea.MouseReleaseMsg(start))
		if m.overview.Dragging() || m.busy || m.hover != nameID || !hasGrip() || m.overview.WebsiteTestsPending() {
			t.Fatal("a stationary release must preserve hover without sorting or testing")
		}
	}
	result := websitePointer(t, m, overview.WebsiteActionID(site))
	hover(result)
	if m.hover != overview.WebsiteActionID(site) || hasGrip() {
		t.Fatal("hovering the result should hide the grip")
	}
	hover(text)
	m, _ = update(m, tea.MouseClickMsg(grip))
	m, _ = update(m, tea.MouseReleaseMsg(result))
	if m.hover != overview.WebsiteActionID(site) || hasGrip() || m.overview.WebsiteTestsPending() {
		t.Fatal("releasing on the same site's result should hover it without testing")
	}
	hover(text)
	m, _ = update(m, tea.MouseClickMsg(grip))
	m, _ = update(m, tea.MouseMotionMsg(websitePointer(t, m, overview.WebsiteDragID(m.overview.Sites()[1]))))
	if !m.overview.Dragging() || !hasAction(m.targets, "website.drop."+m.overview.Sites()[1].URL) || m.overview.WebsiteTestsPending() {
		t.Fatal("the grip failed to drag immediately onto a neighboring site")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.overview.Dragging() || hasGrip() {
		t.Fatal("cancelling over another site left the source grip visible")
	}
	hover(text)
	m, _ = update(m, tea.MouseClickMsg(grip))
	hover(tea.Mouse{})
	if m.overview.Dragging() || hasGrip() {
		t.Fatal("a missing mouse release left a grip painted after moving away")
	}
	for _, msg := range []tea.Msg{tea.BlurMsg{}, tea.WindowSizeMsg{Width: m.width - 1, Height: m.height}} {
		hover(websitePointer(t, m, nameID))
		m, _ = update(m, msg)
		if hasGrip() || m.hover == nameID {
			t.Fatal("an invalidated screen kept the hovered source grip")
		}
	}
}

func TestOverviewWebsiteDragDropsOnNameOrResultWithoutTesting(t *testing.T) {
	for _, tc := range []struct {
		name            string
		count, from, to int
		targetID        func(prefs.Website) string
		arrow           string
	}{
		{"default grid down onto Bilibili", 4, 1, 3, overview.WebsiteActionID, "↓"},
		{"default grid up-left from Bilibili", 4, 3, 0, overview.WebsiteDragID, "↖"},
		{"right onto name", 6, 0, 1, overview.WebsiteDragID, "→"},
		{"left onto name", 6, 1, 0, overview.WebsiteDragID, "←"},
		{"up onto result", 6, 3, 0, overview.WebsiteActionID, "↑"},
		{"down onto result", 6, 1, 4, overview.WebsiteActionID, "↓"},
		{"up-left onto name", 6, 4, 0, overview.WebsiteDragID, "↖"},
		{"up-right onto result", 6, 3, 1, overview.WebsiteActionID, "↗"},
		{"down-right onto name", 6, 0, 4, overview.WebsiteDragID, "↘"},
		{"down-left onto result", 6, 1, 3, overview.WebsiteActionID, "↙"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b := overviewWebsiteDragModel(t, tc.count)
			original := slices.Clone(m.overview.Sites())
			source, target := original[tc.from], original[tc.to]
			before := netprobe.WebsiteResult{StatusCode: 200, Duration: 37 * time.Millisecond}
			setWebsiteResult(&m, source, before)
			m.layout()
			saves := 0
			want := slices.Clone(original)
			want = slices.Insert(slices.Delete(want, tc.from, tc.from+1), tc.to, source)
			b.relocateWebsite = func(_ context.Context, site, neighbor prefs.Website, after bool) ([]prefs.Website, error) {
				saves++
				if site != source || neighbor != target || after != (tc.to > tc.from) {
					t.Fatalf("unexpected move: %v to %v, after=%v", site, neighbor, after)
				}
				return want, nil
			}
			m, _ = update(m, tea.MouseClickMsg(websitePointer(t, m, overview.WebsiteDragID(source))))
			if m.focus != overview.WebsiteActionID(source) || !m.overview.Dragging() {
				t.Fatalf("name press must focus the result and begin sorting: focus=%q, drag=%+v", m.focus, m.overview.Dragging())
			}
			p := websitePointer(t, m, tc.targetID(target))
			m, _ = update(m, tea.MouseMotionMsg(p))
			if !hasAction(m.targets, "website.drop."+target.URL) || m.busy || !slices.Equal(m.overview.Sites(), original) {
				t.Fatal("moving the pointer should only preview the new position")
			}
			// Walk one terminal cell at a time from the name to the arrow.
			// Losing the preview in a gap would make the arrow unreachable.
			arrow := websiteArrowPointer(t, m, target, tc.arrow)
			name := findTarget(t, m, overview.WebsiteDragID(target))
			p.X, p.Y = max(name.X, min(arrow.X, name.X+name.W-1)), name.Y
			for {
				m, _ = update(m, tea.MouseMotionMsg(p))
				if !hasAction(m.targets, "website.drop."+target.URL) {
					t.Fatalf("the arrow disappeared approaching it at %d,%d", p.X, p.Y)
				}
				if p.X == arrow.X && p.Y == arrow.Y {
					break
				}
				p.X += cmp.Compare(arrow.X, p.X)
				p.Y += cmp.Compare(arrow.Y, p.Y)
			}
			m, cmd := update(m, tea.MouseReleaseMsg(p))
			if cmd == nil || !m.busy || m.overview.Dragging() {
				t.Fatal("drop did not finish the gesture and start saving")
			}
			m, _ = update(m, cmd())
			if strings.Contains(ansi.Strip(m.screen), "⠿") {
				t.Fatal("saving a reordered grid left the old source grip visible")
			}
			m, _ = update(m, tea.MouseReleaseMsg(p))
			if saves != 1 || m.form != "" || !slices.Equal(m.overview.Sites(), want) || m.focus != overview.WebsiteActionID(source) ||
				visibleLatencyLabel(t, m, overview.WebsiteActionID(source)) != "37 ms" || m.overview.WebsiteTestsPending() {
				t.Fatal("drop lost order, overview focus or measurement, or started an extra operation")
			}
		})
	}
}

func TestOverviewWebsiteDragCancellationKeepsMeasurementIdle(t *testing.T) {
	for _, reason := range []string{"name click", "outside", "unmarked gutter", "escape", "resize", "blur", "open menu", "lost button", "new name press", "new arrow press"} {
		t.Run(reason, func(t *testing.T) {
			m, _ := overviewWebsiteDragModel(t, 3)
			original := slices.Clone(m.overview.Sites())
			name := websitePointer(t, m, overview.WebsiteDragID(original[0]))
			drop := websitePointer(t, m, overview.WebsiteActionID(original[1]))
			m, _ = update(m, tea.MouseClickMsg(name))
			switch reason {
			case "name click":
				drop = name
			case "outside":
				drop.X, drop.Y = 0, 0
			case "unmarked gutter":
				name := findTarget(t, m, overview.WebsiteDragID(original[1]))
				drop.X, drop.Y = name.X-2, name.Y
			case "escape":
				m, _ = update(m, special(tea.KeyEscape))
			case "resize":
				m, _ = update(m, tea.WindowSizeMsg{Width: m.width - 1, Height: m.height})
			case "blur":
				m, _ = update(m, tea.BlurMsg{})
			case "open menu":
				name.Button = tea.MouseRight
				m, _ = update(m, tea.MouseClickMsg(name))
				if !m.menu.IsOpen() {
					t.Fatal("right clicking a site should open its menu")
				}
				m, _ = update(m, special(tea.KeyEscape))
			case "lost button":
				m, _ = update(m, tea.MouseMotionMsg{X: drop.X, Y: drop.Y})
			case "new name press":
				drop = websitePointer(t, m, overview.WebsiteDragID(original[1]))
				m, _ = update(m, tea.MouseClickMsg(drop))
			case "new arrow press":
				m, _ = update(m, tea.MouseMotionMsg(drop))
				drop = websitePointer(t, m, "website.drop."+original[1].URL)
				m, _ = update(m, tea.MouseClickMsg(drop))
				if m.overview.Dragging() || m.focus != overview.WebsiteActionID(original[0]) {
					t.Fatal("pressing a transient arrow should cancel the drag and keep focus on its source")
				}
			}
			m, _ = update(m, tea.MouseReleaseMsg(drop))
			if m.overview.Dragging() || m.busy ||
				!slices.Equal(m.overview.Sites(), original) || m.overview.WebsiteTestsPending() {
				t.Fatal("cancelling or clicking a name issued a probe or move")
			}
			if reason == "name click" && m.focus != overview.WebsiteActionID(original[0]) {
				t.Fatal("a stationary name click did not focus its result")
			}
			m, _ = update(m, tea.MouseClickMsg(websitePointer(t, m, overview.WebsiteActionID(original[1]))))
			if !m.overview.WebsiteTestsPending() || !m.overview.WebsiteTestsPending() {
				t.Fatal("an independent result click should issue exactly one test")
			}
			m.overview.Stop()
		})
	}
}

func TestWebsiteListDragAcrossScrolledRows(t *testing.T) {
	m, b := overviewWebsiteDragModel(t, 15)
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 15})
	m.activate("website.viewAll")
	m.layout()
	sites := slices.Clone(m.overview.Sites())
	source, target := sites[0], sites[14]
	b.relocateWebsite = func(_ context.Context, s, neighbor prefs.Website, after bool) ([]prefs.Website, error) {
		if s != source || neighbor != target || !after {
			t.Fatal("wrong move across rows")
		}
		return append(slices.Clone(sites[1:]), source), nil
	}
	m, _ = update(m, tea.MouseClickMsg(websitePointer(t, m, overview.WebsiteDragID(source))))
	box := m.websiteList.gridBounds
	for range 4 {
		m, _ = update(m, tea.MouseWheelMsg{X: box.X, Y: box.Y, Button: tea.MouseWheelDown})
	}
	if !m.overview.Dragging() || m.websiteList.viewport.YOffset() == 0 {
		t.Fatal("wheel lost the drag")
	}
	drop := websitePointer(t, m, overview.WebsiteDragID(target))
	m, _ = update(m, tea.MouseMotionMsg(drop))
	if !hasAction(m.targets, "website.drop."+sites[14].URL) {
		t.Fatal("missing drop target in the scrolled viewport")
	}
	m, cmd := update(m, tea.MouseReleaseMsg(drop))
	if cmd == nil {
		t.Fatal("drop did not save")
	}
	m, _ = update(m, cmd())
	if m.form != "website-list" || m.overview.Sites()[14] != source || !hasAction(m.targets, overview.WebsiteActionID(source)) || m.overview.WebsiteTestsPending() {
		t.Fatal("drop lost the list, focus, or issued a measurement")
	}
	m.websiteListAction("website.back")
	m.layout()
	if m.form != "" || m.focus != "website.viewAll" || hasAction(m.contentTargets(), overview.WebsiteActionID(source)) {
		t.Fatal("overview did not reflect saved order")
	}
}
