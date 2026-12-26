package tui

import (
	"fmt"
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func TestDashboardFrameSeparatesKeyboardAndPaintedRegions(t *testing.T) {
	for _, page := range []string{"overview", "settings"} {
		t.Run(page, func(t *testing.T) {
			m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
			defer m.stopRuntime()
			m.page, m.width, m.height = page, 160, 45
			m.focus = "overview.card.dashboard.control.core"
			if page == "settings" {
				m.focus = "settings.language"
			}
			o := m.navigationOptions()
			o.tooltips = &m.tooltip
			g := dashboardGeometry(o)
			var frame dashboardFrame
			body := frame.cardBody(o, g)
			targets, cards := slices.Clone(body.Targets), slices.Clone(frame.overview.Cards)
			stops := m.frameTargets(&frame)
			if !hasAction(stops, m.focus) {
				t.Fatalf("missing keyboard focus %q", m.focus)
			}
			if page == "settings" && (hasAction(stops, settings.Network.ID()) || !hasAction(stops, settings.Access.ID())) {
				t.Fatal("only the active tab should be a keyboard stop")
			}
			clear(stops) // Traversal may reorder or filter the keyboard slice.
			_, hits, _, _ := drawDashboardFrame(o, &frame)
			if page == "settings" && !hasAction(hits, settings.Network.ID()) {
				t.Fatal("inactive settings tab is no longer clickable")
			}
			if page == "overview" && (hasAction(hits, m.focus) || !hasAction(hits, "core.manage")) {
				t.Fatal("overview card must leave its inner controls clickable")
			}
			clear(hits)
			reused := frame.cardBody(o, g)
			if &body.Lines[0] != &reused.Lines[0] || !slices.Equal(reused.Targets, targets) || !slices.Equal(frame.overview.Cards, cards) {
				t.Fatal("keyboard navigation or painting replaced or mutated the shared page")
			}
		})
	}
}

func TestDashboardFrameRefreshesAfterFocusRepairAndTabChange(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	defer m.stopRuntime()
	m.page, m.width, m.height = "settings", 160, 45
	m.focus = "settings.noLongerAvailable"
	m.layout()
	if m.focus != "settings.language" || !hasAction(m.targets, "runtime-settings") {
		t.Fatalf("unexpected initial settings focus %q", m.focus)
	}
	screen, targets := m.screen, slices.Clone(m.targets)
	m.renderLayout()
	if screen != m.screen || !slices.Equal(targets, m.targets) {
		t.Fatal("focus repair painted the previous focus")
	}

	m.settings.Tab = settings.Network
	m.renderLayout()
	if hasAction(m.targets, "runtime-settings") || !hasAction(m.targets, "settings.dnsOverride") {
		t.Fatal("render with unchanged focus retained the previous tab's controls")
	}
}

func TestDashboardFrameDropsStaleHoverOnRecursivePaint(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	defer m.stopRuntime()
	m.page, m.width, m.height, m.focus = "overview", 160, 45, "core.toggle"
	m.layout()
	screen := m.screen

	// The old pointer no longer matches a tooltip anchor. Clearing the
	// hover triggers a second paint within layout with the same focus.
	m.hover, m.tooltip.pointer.ID = "core.manage", "core.manage"
	m.layout()
	if m.hover != "" || m.screen != screen {
		t.Fatal("recursive paint retained the dismissed hover")
	}
}

func BenchmarkDashboardFrame(b *testing.B) {
	for _, tc := range []struct{ page, focus string }{
		{"overview", "overview.card.dashboard.control.core"},
		{"overview", "core.manage"},
		{"settings", "settings.language"},
		{"settings", "nav.settings"},
	} {
		for _, size := range [][2]int{{40, 16}, {160, 45}} {
			b.Run(fmt.Sprintf("%s/%s/%dx%d", tc.page, tc.focus, size[0], size[1]), func(b *testing.B) {
				m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
				defer m.stopRuntime()
				if tc.page == "overview" {
					fixture := newOverviewPTYBackend("running")
					m.snapshot = fixture.snapshot
					m.runtime.snapshot, _ = fixture.Runtime(b.Context())
					m.runtime.received = true
				}
				m.width, m.height, m.page, m.focus = size[0], size[1], tc.page, tc.focus
				m.layout()
				if m.focus != tc.focus && !(tc.focus == "nav.settings" && m.focus == "menu") {
					b.Fatalf("layout changed focus to %q", m.focus)
				}
				b.ReportAllocs()
				for b.Loop() {
					m.layout()
				}
			})
		}
	}
}
