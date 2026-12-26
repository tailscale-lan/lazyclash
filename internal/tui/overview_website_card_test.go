package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestWebsiteViewAllUsesTextHover(t *testing.T) {
	m, _ := overviewWebsiteDragModel(t, 12)
	m.colorProfile, m.theme, m.noColor = colorprofile.TrueColor, prefs.ThemeDark, false
	m.layout()
	before := findTarget(t, m, "website.viewAll")
	m.hover = before.ID
	m.layout()
	if hit := findTarget(t, m, before.ID); hit != before {
		t.Fatal("hover moved View all")
	}
	screen := themeViewCells(m)
	for x := before.X; x < before.X+before.W; x++ {
		cell := screen.CellAt(x, before.Y)
		expectThemeColor(t, "View all surface", cell.Style.Bg, theme.Panel)
		if strings.TrimSpace(cell.Content) != "" {
			expectThemeColor(t, "View all text", cell.Style.Fg, theme.ButtonAccentHoverForeground)
		}
	}
}

func TestWebsiteCardScrollsFocusedTestIntoCompactViewport(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		m := themeSample("overview-running")
		m.locale, m.width, m.height, m.snapshot.MixedPort = i18n.New(lang), 40, 16, 7890
		stops := []string{"website.add", "website.all"}
		for _, site := range prefs.DefaultWebsites() {
			setWebsiteResult(&m, site, netprobe.WebsiteResult{StatusCode: 403, Duration: 231 * time.Millisecond})
			stops = append(stops, overview.WebsiteActionID(site))
		}
		focusControl(&m, "overview.card.dashboard.website.title")
		for _, id := range stops {
			k := special(tea.KeyTab)
			if id == "website.add" {
				k = special(tea.KeyEnter)
			}
			m, _ = update(m, k)
			if m.focus != id || !hasAction(m.targets, id) {
				t.Fatalf("%s: expected visible focus on %s, got %s", lang, id, m.focus)
			}
		}
	}
}

func TestWebsiteNamesAndResultsShowTheirOwnFooterActions(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		m := themeSample("overview-running")
		m.locale, m.width, m.height, m.snapshot.MixedPort = i18n.New(lang), 160, 60, 7890
		site, neighbor := m.overview.Sites()[0], m.overview.Sites()[1]
		m.focus = overview.WebsiteActionID(site)
		m.layout()
		check := func(terms ...string) {
			t.Helper()
			footer := strings.Split(ansi.Strip(m.screen), "\n")[m.height-1]
			for _, s := range terms {
				if !strings.Contains(footer, s) {
					t.Fatalf("%s: missing %q in %q", lang, s, footer)
				}
			}
			if strings.Contains(footer, site.URL) {
				t.Fatal("footer printed the target address")
			}
		}
		check("Enter "+m.tr("dashboard.website.testSite", site.Name), m.tr("dashboard.website.menuKey"))
		name := findTarget(t, m, overview.WebsiteDragID(site))
		m, _ = update(m, tea.MouseMotionMsg{X: name.X, Y: name.Y})
		check(m.tr("dashboard.website.dragName"), m.tr("dashboard.website.contextMenu"))
		result := findTarget(t, m, overview.WebsiteActionID(site))
		m, _ = update(m, tea.MouseMotionMsg{X: result.X, Y: result.Y})
		check(m.tr("dashboard.website.clickTest", site.Name), m.tr("dashboard.website.menuKey"))
		m.snapshot.Service.Active = false
		m.layout()
		check("Enter " + m.tr("navigation.controls.menu"))
		if strings.Contains(m.contextHelp(), m.tr("dashboard.website.testSite", site.Name)) || m.activate(overview.WebsiteActionID(site)) != nil || !m.menu.IsOpen() {
			t.Fatal("inactive proxy offered a website test")
		}
		m.dismissWebsiteMenu()
		m.overview.DragMouse(tea.MouseClickMsg{Button: tea.MouseLeft}, overview.WebsiteDragID(site), 3, true)
		m.hover, m.focus = "website.viewAll", "website.viewAll"
		m.layout()
		check(strings.Split(m.tr("dashboard.website.dragging"), " · ")...)
		m.overview.DragMouse(tea.MouseMotionMsg{Button: tea.MouseLeft}, overview.WebsiteDragID(neighbor), 3, true)
		m.layout()
		check(strings.Split(m.tr("dashboard.website.dropAfter", neighbor.Name), " · ")...)
	}
}

func TestWebsiteListHoverSeparatesNameGapAndResult(t *testing.T) {
	m, _ := overviewWebsiteDragModel(t, 9)
	m.colorProfile, m.theme, m.noColor = colorprofile.TrueColor, prefs.ThemeDark, false
	m.activate("website.viewAll")
	sites := m.overview.Sites()
	m.focus = overview.WebsiteActionID(sites[2])
	m.layout()
	left := findTarget(t, m, overview.WebsiteDragID(sites[2]))
	right := findTarget(t, m, overview.WebsiteDragID(sites[3]))
	result := findTarget(t, m, overview.WebsiteActionID(sites[3]))
	x, y := right.X+right.W+2, right.Y
	focus := m.focus
	idle := themeViewCells(m)
	expectThemeColor(t, "focused site", idle.CellAt(left.X, y).Style.Bg, theme.SelectionBackground)
	for _, col := range []int{right.X, x, result.X} {
		m, _ = update(m, tea.MouseMotionMsg{X: col, Y: y})
		cells := themeViewCells(m)
		for _, line := range []int{y - 1, y, y + 1} {
			if !cells.CellAt(left.X, line).Equal(idle.CellAt(left.X, line)) {
				t.Fatal("pointer changed the focused site's highlight")
			}
			for pos := right.X - 3; pos < result.X+result.W; pos++ {
				if line == y && (pos == right.X-2 || pos >= result.X) {
					continue // Grip and test icon have their own feedback.
				}
				if !cells.CellAt(pos, line).Equal(idle.CellAt(pos, line)) {
					t.Fatalf("hover changed the site outside its controls at %d,%d", pos, line)
				}
			}
		}
		if grip := cells.CellAt(right.X-2, y).Content == "⠿"; grip != (col == right.X) || m.focus != focus || col == x && m.hover != "" {
			t.Fatal("website name, gap and reading did not keep separate hover targets")
		}
	}
	m, _ = update(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if m.focus != focus || m.overview.WebsiteTestsPending() || m.overview.Dragging() {
		t.Fatal("space between the label and reading captured a click")
	}
	m, _ = update(m, tea.MouseClickMsg{X: right.X, Y: y, Button: tea.MouseLeft})
	if !m.overview.Dragging() {
		t.Fatal("site name should start a drag")
	}
}

func TestWebsiteUntestedLightningHighlightsOnlyUnderPointer(t *testing.T) {
	for _, surface := range []struct {
		name, background string
		openList         bool
	}{
		{"overview card", theme.Panel, false},
		{"all sites", modalBackground, true},
	} {
		t.Run(surface.name, func(t *testing.T) {
			m, _ := overviewWebsiteDragModel(t, 8)
			m.colorProfile, m.theme, m.noColor = colorprofile.TrueColor, prefs.ThemeDark, false
			if surface.openList {
				m.activate("website.viewAll")
				if m.form != "website-list" {
					t.Fatal("all sites did not open")
				}
			}
			m.layout()
			hit := findTarget(t, m, overview.WebsiteActionID(m.overview.Sites()[0]))
			check := func(want, background string) {
				t.Helper()
				screen := themeViewCells(m)
				cell := screen.CellAt(hit.X, hit.Y)
				if cell.Content != widget.IconTest {
					t.Fatalf("result glyph = %q, want %q", cell.Content, widget.IconTest)
				}
				expectThemeColor(t, "result foreground", cell.Style.Fg, want)
				expectThemeColor(t, "result background", cell.Style.Bg, background)
			}
			check(theme.Muted, surface.background)
			m, _ = update(m, tea.MouseMotionMsg{X: hit.X, Y: hit.Y})
			check(theme.Accent, surface.background)
			m, _ = update(m, tea.MouseMotionMsg{X: hit.X + hit.W, Y: hit.Y})
			check(theme.Muted, surface.background)
		})
	}
}
