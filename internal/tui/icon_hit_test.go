package tui

import (
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Locate the rendered glyph. A target can have the right width while
// starting one cell too far left.
func nerdIconPoint(t *testing.T, m *Model, id, symbol string) image.Point {
	return nerdIconPointGlyph(t, m, id, widget.NerdIcons.Glyph(symbol))
}

func nerdIconPointGlyph(t *testing.T, m *Model, id, glyph string) image.Point {
	t.Helper()
	rows := strings.Split(ansi.Strip(m.screen), "\n")
	for _, hit := range m.targets {
		if hit.ID != id {
			continue
		}
		for y := hit.Y; y < hit.Y+hit.H; y++ {
			row := ansi.Cut(rows[y], hit.X, hit.X+hit.W)
			before, after, ok := strings.Cut(row, glyph)
			if !ok {
				continue
			}
			// Select markers are intentionally flush with the trigger edge,
			// so their row can end immediately after the glyph.
			selectMarker := glyph == widget.NerdIcons.SelectGlyph(widget.IconSelectClosed) || glyph == widget.NerdIcons.SelectGlyph(widget.IconSelectOpen)
			if !selectMarker && !strings.HasPrefix(after, " ") {
				t.Fatalf("%s does not include a blank cell after its icon at %dx%d: %q", id, m.width, m.height, row)
			}
			return image.Pt(hit.X+ansi.StringWidth(before), y)
		}
	}
	t.Fatalf("%s has no %q at %dx%d", id, glyph, m.width, m.height)
	return image.Point{}
}

func TestNerdClearIconOwnsBothCells(t *testing.T) {
	for _, tc := range []struct{ scenario, id string }{
		{"search-rules", "rules.clear"}, {"search-connections", "conn.clear"},
		{"search-logs", "logs.reset-search"}, {"search-providers", "providers.clear"},
		{"profile-url", "profiles.url.clear"}, {"generic-form", "import-input.clear"},
		{"ports-mixed", "ports.mixed.clear"}, {"inline-version", "setup.version-input.clear"},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			m, _, writes := inputFieldsScenario(t, tc.scenario, i18n.Chinese)
			directionCleanup(t, &m)
			defer m.providers.Stop()
			m.iconOverride = prefs.IconsNerd
			for _, dx := range []int{1, 0} {
				m, _ = update(m, paste("7"))
				p := nerdIconPoint(t, &m, tc.id, widget.IconClear)
				hit := findTarget(t, m, tc.id)
				if hit.X != p.X || hit.W != 2 {
					t.Fatalf("clear target %v does not start at %v", hit, p)
				}
				m, _ = update(m, tea.MouseMotionMsg{X: p.X + dx, Y: p.Y})
				if m.hover != tc.id {
					t.Fatalf("hover at offset %d landed on %s", dx, m.hover)
				}
				m, _ = update(m, tea.MouseClickMsg{X: p.X + dx, Y: p.Y, Button: tea.MouseLeft})
				if hasAction(m.targets, tc.id) || writes.Load() != 0 {
					t.Fatalf("click at offset %d did not clear the field without submitting", dx)
				}
			}
		})
	}
}

func TestNerdTooltipDoesNotActivateEnclosingRow(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.width, m.height, m.page, m.focus, m.iconOverride = 160, 45, "settings", "settings.language", prefs.IconsNerd
	m.layout()
	const id = "tooltip:settings.allowLAN"
	p := nerdIconPoint(t, &m, id, widget.TooltipIcon)
	for _, x := range []int{p.X, p.X + 1} {
		m, _ = update(m, tea.MouseMotionMsg{X: x, Y: p.Y})
		m, _ = update(m, m.tooltip.generation)
		if m.tooltip.open != id {
			t.Fatalf("hover at %d opened %q", x, m.tooltip.open)
		}
		m, _ = update(m, tea.MouseClickMsg{X: x, Y: p.Y, Button: tea.MouseLeft})
		if m.network.Open || m.focus != "settings.language" {
			t.Fatalf("click on help at %d activated %q", x, m.focus)
		}
	}
	m, _ = update(m, tea.MouseClickMsg{X: p.X + 2, Y: p.Y, Button: tea.MouseLeft})
	if m.network.Open || m.focus != "settings.language" {
		t.Fatalf("adjacent row cell activated the setting, focus=%q", m.focus)
	}
}

func TestNerdRoutePickerClicks(t *testing.T) {
	m, _ := overviewMemberFixture(t, 160, 45)
	defer m.stopRuntime()
	m.iconOverride = prefs.IconsNerd
	m.layout()
	for _, id := range []string{overview.RouteGroupID, overview.RouteMemberID} {
		p := nerdIconPointGlyph(t, &m, id, widget.NerdIcons.SelectGlyph(widget.IconSelectClosed))
		m, _ = update(m, tea.MouseClickMsg{X: p.X + 1, Y: p.Y, Button: tea.MouseLeft})
		if !m.menu.SelectOpen(id) {
			t.Fatalf("right half did not open %s", id)
		}
		m, _ = update(m, special(tea.KeyEscape))
	}
}

func TestNerdDisclosureClicks(t *testing.T) {
	form, _, _ := inputFieldsScenario(t, "ports-controller", i18n.Chinese)
	directionCleanup(t, &form)
	form.iconOverride = prefs.IconsNerd
	form.layout()
	for _, symbol := range []string{widget.IconDisclosureClosed, widget.IconDisclosureOpen} {
		p := nerdIconPoint(t, &form, "ports.tlsSection", symbol)
		form, _ = update(form, tea.MouseClickMsg{X: p.X + 1, Y: p.Y, Button: tea.MouseLeft})
	}
	nerdIconPoint(t, &form, "ports.tlsSection", widget.IconDisclosureClosed)
}

func TestNerdProxyGroupIconHover(t *testing.T) {
	m, _ := proxiesModel(t, 160, 45)
	defer m.stopRuntime()
	m.iconOverride = prefs.IconsNerd
	for _, width := range []int{160, 40, 31, 22, 20} {
		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 45})
		arrow := widget.IconCollapse
		if width == 40 {
			arrow = widget.IconBack
		}
		for _, tc := range []struct{ id, icon string }{
			{"group.0", arrow},
			{"proxies.test.0", widget.IconTest},
			{"proxies.locate.0", widget.IconLocate},
			{"proxies.sort.0", widget.IconSort},
		} {
			if width == 20 && tc.icon == widget.IconLocate {
				continue // At 22 columns all three actions still fit.
			}
			p := nerdIconPoint(t, &m, tc.id, tc.icon)
			for _, x := range []int{p.X, p.X + 1} {
				m, _ = update(m, tea.MouseMotionMsg{X: x, Y: p.Y})
				m, _ = update(m, m.tooltip.generation)
				if m.hover != tc.id || m.tooltip.open != tc.id {
					t.Fatalf("width %d, %s at %d: hover %q, tooltip %q", width, tc.id, x, m.hover, m.tooltip.open)
				}
			}
			// On a narrow screen the hint can cover the next action.
			m, _ = update(m, tea.MouseMotionMsg{X: 0, Y: 0})
		}
	}
}
