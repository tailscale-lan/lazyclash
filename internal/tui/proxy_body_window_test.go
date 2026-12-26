package tui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
)

func TestProxyWindowMatchesFullBody(t *testing.T) {
	for _, size := range [][2]int{{200, 45}, {120, 22}, {80, 24}, {40, 16}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m := proxyHoverModel(t, 48)
			m.width, m.height = size[0], size[1]
			if !m.proxyFrame().Narrow() {
				moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup("AUTO") })
			}
			m.focus, m.hover = "node.0.4", "node.0.8"
			full := m.dashboardOptions()
			full.Snapshot = m.snapshot
			g := dashboardGeometry(full)
			full.Body.Block = m.proxyBlock(g.Width)
			if full.BodyTopRows > 0 {
				full.Body.Top = m.proxyFrameFor(full).FixedToolbar()
			}
			lines := len(full.Body.Lines)
			layout := m.proxyFrame().LayoutBody(g.Width)
			for _, offset := range []int{0, 1, 2, 3, 4, 17, lines / 2, max(0, lines-g.Height-1), lines} {
				m.scroll, full.Scroll = offset, offset
				start := min(offset, max(0, lines-g.Height))
				full.Body.Pinned = layout.PinnedHeader(start, g.Height)
				window := full
				m.populatePageBody(&window)
				want, wantHits, wantTotal := renderDashboard(full)
				view, hits, total := renderDashboard(window)
				if view != want || !reflect.DeepEqual(hits, wantHits) || total != wantTotal {
					t.Fatalf("window differs from full body at offset %d (view equal %t, hit regions equal %t, total %d vs %d)",
						offset, view == want, reflect.DeepEqual(hits, wantHits), total, wantTotal)
				}
			}
		})
	}
}

func TestProxyMemberRangeCountsVisibleCardRowsAndSkipsGaps(t *testing.T) {
	type viewport struct {
		name       string
		start, end int // offsets from the first card
		members    string
	}
	for _, mode := range []struct {
		profile colorprofile.Profile
		windows []viewport
	}{
		{colorprofile.TrueColor, []viewport{
			{"heading above visible names", -1, 2, "1–4 / 8"},
			{"top edge only", 0, 1, ""},
			{"edge above visible names", 0, 2, "1–4 / 8"},
			{"name only", 1, 2, "1–4 / 8"},
			{"protocol only", 2, 3, "1–4 / 8"},
			{"two adjacent edges only", 3, 5, ""},
			{"last edge at viewport bottom", 1, 5, "1–4 / 8"},
			{"first edge at viewport top", 3, 6, "5–8 / 8"},
		}},
		{colorprofile.ASCII, []viewport{
			{"heading above visible names", -2, 1, "1–4 / 8"},
			{"gutter only", -1, 0, ""},
			{"gutter above visible names", -1, 1, "1–4 / 8"},
			{"name only", 0, 1, "1–4 / 8"},
			{"protocol only", 1, 2, "1–4 / 8"},
			{"row gap only", 2, 4, ""},
			{"row gap at viewport top", 2, 5, "5–8 / 8"},
		}},
	} {
		m, _ := proxiesModel(t, 160, 40)
		m.colorProfile = mode.profile
		width := dashboardBodyWidth(m.dashboardOptions())
		layout := m.proxyFrame().LayoutBody(width)
		_, hits := bodyText(m.proxyBlock(width))
		first := listSearchTarget(t, hits, "node.0.0").Y
		for _, tc := range mode.windows {
			t.Run(fmt.Sprintf("%v/%s", mode.profile, tc.name), func(t *testing.T) {
				start, end := first+tc.start, first+tc.end
				label := ""
				if tc.members != "" {
					label = m.tr("proxies.range.group", tc.members)
				}
				if got := m.proxyFrame().BodyRangeLabel(layout, start, end); got != label {
					t.Fatalf("viewport shows range %q, want %q", got, label)
				}
				if got := proxies.VisibleRange(m.locale, hits, start, end-start, width); got != label {
					t.Fatalf("full body shows range %q, want %q", got, label)
				}
			})
		}
	}
}

func TestProxyKeyboardTargetsMatchMouseGeometry(t *testing.T) {
	for _, width := range []int{40, 80, 120, 200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, _ := proxiesModel(t, width, 30)
			defer m.proxies.StopTests()
			g := dashboardGeometry(m.dashboardOptions())
			assertGeometry := func(phase string) {
				t.Run(phase, func(t *testing.T) {
					_, all := bodyText(m.proxyBlock(g.Width))
					seen := make(map[string]bool)
					var want []layout.Region
					for _, target := range all {
						if !seen[target.ID] && !strings.HasPrefix(target.ID, "proxies.reference.") {
							seen[target.ID] = true
							want = append(want, target)
						}
					}
					var got []layout.Region
					clear(seen)
					for _, target := range m.proxyFrame().Targets(g.Width, false) {
						if !seen[target.ID] {
							seen[target.ID] = true
							got = append(got, target)
						}
					}
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("keyboard target geometry differs from first mouse rectangles:\ngot %#v\nwant %#v", got, want)
					}
					frame := m.proxyFrame()
					for _, target := range want {
						frame.Focus = target.ID
						if hit, ok := frame.FocusTarget(); !ok || hit != target {
							t.Fatalf("direct lookup of %s gave %+v, want %+v", target.ID, hit, target)
						}
					}
				})
			}
			assertGeometry("untested")
			if cmd := commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestNode("PROXY", "AUTO") }); cmd == nil {
				t.Fatal("reference delay test did not start")
			}
			assertGeometry("testing")
			commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd {
				return frame.ApplyDelayUpdates([]app.ProxyDelayRunUpdate{proxyNodeTestResult(t, &m, "PROXY", "AUTO", 123)})
			})
			assertGeometry("result")
		})
	}
}
