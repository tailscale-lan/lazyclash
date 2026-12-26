package tui

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
)

func proxyHoverModel(t testing.TB, count int) Model {
	t.Helper()
	backend := newProxiesPTYBackend()
	group := &backend.snapshot.Groups[0]
	group.All = nil
	for i := 0; i < count; i++ {
		name := fmt.Sprintf("节点 %03d", i)
		group.All = append(group.All, name)
		backend.snapshot.Proxies[name] = controller.Proxy{Name: name, Type: "Shadowsocks", UDP: true}
	}
	group.Now = group.All[0]
	m := newTestModel(context.Background(), backend, "zh-Hans")
	t.Cleanup(m.cancel)
	m.snapshot = backend.snapshot
	m.snapshotReady, m.busy = true, false
	m.message = ""
	m.width, m.height, m.page = 200, 45, "proxies"
	m.syncProxies()
	moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup("PROXY") })
	m.focus = "group.0"
	m.layout()
	return m
}

// This wrapper keeps identical mouse hit testing while exercising the ordinary
// update/reconciliation path for comparison with the motion-only path.
type reconciledProxyHoverMsg struct{ tea.MouseMotionMsg }

func BenchmarkProxyHover(b *testing.B) {
	for _, count := range []int{48, 300} {
		for _, mode := range []string{"reconcile", "switch", "same-card"} {
			b.Run(fmt.Sprintf("%d/%s", count, mode), func(b *testing.B) {
				m := proxyHoverModel(b, count)
				var nodes []layout.Region
				seen := make(map[string]bool)
				for _, hit := range m.targets {
					if !seen[hit.ID] && (hit.ID == "node.0.1" || hit.ID == "node.0.2") {
						nodes = append(nodes, hit)
						seen[hit.ID] = true
					}
				}
				if len(nodes) < 2 {
					b.Fatal("need two visible nodes")
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					hit := nodes[0]
					if mode != "same-card" {
						hit = nodes[i%len(nodes)]
					}
					var event tea.Msg = tea.MouseMotionMsg{X: hit.X, Y: hit.Y}
					if mode == "reconcile" {
						event = reconciledProxyHoverMsg{event.(tea.MouseMotionMsg)}
					}
					next, _ := m.Update(event)
					m = next.(Model)
					_ = m.View()
				}
			})
		}
	}
}

func TestProxyHoverMatchesFullLayoutWithoutChangingSelection(t *testing.T) {
	m, backend := proxiesModel(t, 200, 45)
	// Enter and leave ordinary cards, delay/reference actions, the sidebar and
	// noninteractive whitespace. Rendering must match a full fresh layout.
	ids := []string{"node.0.1", "proxies.delay.0.1", "node.0.2", "proxies.reference.0.0", "node.0.0", "nav.profiles", ""}
	for _, id := range ids {
		event := tea.MouseMotionMsg{X: 199, Y: 44}
		if id != "" {
			hit := findTarget(t, m, id)
			event.X, event.Y = hit.X, hit.Y
		}
		focus, scroll, selected := m.focus, m.scroll, m.snapshot.Groups[0].Now
		want := m
		want.mouse(event)
		want.layout()
		var cmd tea.Cmd
		m, cmd = update(m, event)
		if m.screen != want.screen || !reflect.DeepEqual(m.targets, want.targets) {
			t.Fatalf("hover %q diverged from a full layout", id)
		}
		wantDelay := id == "proxies.reference.0.0"
		if (cmd != nil) != wantDelay || wantDelay && m.tooltip.pointer.ID != id || m.focus != focus || m.scroll != scroll || m.snapshot.Groups[0].Now != selected || backend.selections != 0 {
			t.Fatalf("hover %q changed selection, focus, scrolling or scheduled unexpected work", id)
		}
		// Motion inside the same hit remains a no-op.
		screen := m.screen
		m, cmd = update(m, event)
		if m.screen != screen || cmd != nil {
			t.Fatalf("repeated hover %q changed the view or started work", id)
		}
	}
}

func TestProxyHoverShowsFullNameOnlyForTruncatedCard(t *testing.T) {
	for _, size := range []struct{ width, height int }{{160, 40}, {80, 24}} {
		t.Run(fmt.Sprintf("%dx%d", size.width, size.height), func(t *testing.T) {
			m, backend := proxiesModel(t, size.width, size.height)
			name := strings.Repeat("香港Ab", 11) + "尾"
			fits := strings.Repeat("e\u0301", 16)
			m.snapshot.Groups[0].All[1] = name
			m.snapshot.Groups[0].All[2] = fits
			m.snapshot.Proxies[name] = controller.Proxy{Name: name, Type: "Shadowsocks"}
			m.snapshot.Proxies[fits] = controller.Proxy{Name: fits, Type: "Shadowsocks"}
			prepareProxyTestDirectory(&m)
			m.focus = "node.0.0"
			m.colorProfile, m.noColor = colorprofile.TrueColor, false
			m.layout()

			m, _ = update(m, special(tea.KeyRight))
			if m.focus != "node.0.1" || m.tooltip.open != "" {
				t.Fatalf("ordinary keyboard focus opened the name tooltip: focus=%q tooltip=%q", m.focus, m.tooltip.open)
			}
			card := findTarget(t, m, "node.0.1")
			nameAt := tea.MouseMotionMsg{X: card.X + 2, Y: card.Y + m.proxyFrame().CardPadding()}
			row := ansi.Strip(strings.Split(m.screen, "\n")[nameAt.Y])
			if shown := ansi.Cut(row, nameAt.X, card.X+card.W); !strings.Contains(shown, "…") || strings.Contains(shown, name) {
				t.Fatalf("fixture name did not truncate in the card: %q", shown)
			}
			focus, selection := m.focus, m.snapshot.Groups[0].Now
			metaAt := tea.MouseMotionMsg{X: nameAt.X, Y: nameAt.Y + 1}
			m, cmd := update(m, metaAt)
			if cmd != nil || m.tooltip.pointer.ID != "" || m.hover != card.ID {
				t.Fatal("hovering the same card's protocol row should highlight the card without opening a name tooltip")
			}
			m, cmd = update(m, nameAt)
			if cmd == nil || m.tooltip.open != "" || m.focus != focus || m.snapshot.Groups[0].Now != selection || backend.selections != 0 {
				t.Fatal("hover did not arm a delayed tooltip without changing focus or selection")
			}
			generation, before := m.tooltip.generation, m.screen
			m, cmd = update(m, tea.MouseMotionMsg{X: nameAt.X + 2, Y: nameAt.Y})
			if cmd != nil || m.tooltip.generation != generation || m.screen != before {
				t.Fatal("motion within the same name changed the view or restarted the hover timer")
			}
			m, _ = update(m, generation)
			bounds := m.tooltip.bounds
			if bounds.W == 0 || bounds.H < 2 {
				t.Fatalf("the long name did not open a wrapped tooltip: %+v", bounds)
			}
			// Two tooltip lines above the first card would cover the heading.
			wantY := nameAt.Y + 1
			if bounds.X != min(nameAt.X-1, m.width-bounds.W) || bounds.Y != wantY {
				t.Fatalf("tooltip %+v should be aligned to name at x=%d with y=%d", bounds, nameAt.X, wantY)
			}
			var shown strings.Builder
			rows := strings.Split(ansi.Strip(m.screen), "\n")
			for _, row := range rows[bounds.Y : bounds.Y+bounds.H] {
				shown.WriteString(strings.TrimSpace(ansi.Cut(row, bounds.X, bounds.X+bounds.W)))
			}
			if shown.String() != name {
				t.Fatalf("tooltip displayed %q, want full name %q", shown.String(), name)
			}

			m, cmd = update(m, metaAt)
			if m.hover == "" && metaAt.Y == bounds.Y {
				// The old overlay intercepted this motion. With it dismissed,
				// the same cell should now highlight the card normally.
				m, cmd = update(m, metaAt)
			}
			if cmd != nil || m.tooltip.open != "" || m.tooltip.bounds.W != 0 || m.hover != card.ID {
				t.Fatal("leaving the name for the same card's protocol row did not close the hover tooltip")
			}
			m, _ = update(m, special(tea.KeyF1))
			if !m.tooltip.keyboard || m.tooltip.bounds != bounds || m.focus != card.ID {
				t.Fatal("F1 should open the same anchored tooltip without changing focus")
			}
			m, _ = update(m, special(tea.KeyEscape))

			delay := findTarget(t, m, "proxies.delay.0.1")
			m, cmd = update(m, tea.MouseMotionMsg{X: delay.X, Y: delay.Y})
			if cmd == nil || m.tooltip.open != "" || m.tooltip.pointer.ID != delay.ID || m.hover != delay.ID {
				t.Fatal("hovering the delay icon should schedule its action description")
			}
			short := findTarget(t, m, "node.0.2")
			shortAt := tea.MouseMotionMsg{X: short.X + 2, Y: short.Y + m.proxyFrame().CardPadding()}
			if row := ansi.Strip(strings.Split(m.screen, "\n")[shortAt.Y]); !strings.Contains(row, fits) {
				t.Fatalf("fixture name should fit without truncation: %q", row)
			}
			m, cmd = update(m, shortAt)
			if cmd != nil || m.tooltip.pointer.ID != "" || m.tooltip.open != "" {
				t.Fatal("a name that fits in its card created a tooltip")
			}
		})
	}
}

func TestProxyNameTooltipUsesSpaceBetweenCardTextRows(t *testing.T) {
	for _, tc := range []struct {
		label                  string
		width, height, repeats int
		profile                colorprofile.Profile
		firstRow, above        bool
		boxRows                int
	}{
		{"one line under group header", 160, 40, 5, colorprofile.TrueColor, true, true, 1},
		{"two lines between padded cards", 160, 40, 11, colorprofile.TrueColor, false, true, 2},
		{"three lines exceed padded spacing", 160, 40, 17, colorprofile.TrueColor, false, false, 3},
		{"border exceeds low-color spacing", 160, 40, 5, colorprofile.ANSI, false, false, 3},
		{"no space between compact cards", 80, 16, 11, colorprofile.TrueColor, false, false, 2},
	} {
		t.Run(tc.label, func(t *testing.T) {
			m, _ := proxiesModel(t, tc.width, tc.height)
			m.colorProfile, m.noColor = tc.profile, false
			index, previousID := 1, "group.0"
			if !tc.firstRow {
				index += m.proxyFrame().Grid(dashboardBodyWidth(m.dashboardOptions())).Columns
				previousID = "node.0.1"
			}
			name := strings.Repeat("香港Ab", tc.repeats) + "尾"
			m.snapshot.Groups[0].All[index] = name
			m.snapshot.Proxies[name] = controller.Proxy{Name: name, Type: "Shadowsocks"}
			m.focus = fmt.Sprintf("node.0.%d", index)
			m.layout()

			previous := findTarget(t, m, previousID)
			previousTextY := previous.Y
			if !tc.firstRow {
				previousTextY = previous.Y + m.proxyFrame().CardPadding() + 1
			}
			previousText := strings.Split(m.screen, "\n")[previousTextY]
			card := findTarget(t, m, m.focus)
			nameY := card.Y + m.proxyFrame().CardPadding()
			m, _ = update(m, special(tea.KeyF1))
			bounds := m.tooltip.bounds
			wantY := nameY + 1
			if tc.above {
				wantY = nameY - tc.boxRows
			}
			if bounds.Y != wantY || bounds.H != tc.boxRows {
				t.Fatalf("tooltip bounds %+v, want y=%d and height=%d", bounds, wantY, tc.boxRows)
			}
			if got := strings.Split(m.screen, "\n")[previousTextY]; got != previousText {
				t.Fatal("the tooltip covered the preceding row's text")
			}
		})
	}
}

func TestProxyNameTooltipRevealsNameClippedByPinnedHeader(t *testing.T) {
	m := proxyHoverModel(t, 48)
	m.colorProfile, m.noColor = colorprofile.TrueColor, false
	name := strings.Repeat("香港Ab", 11) + "尾"
	m.snapshot.Groups[0].All[13] = name
	m.snapshot.Proxies[name] = controller.Proxy{Name: name, Type: "Shadowsocks"}
	m.focus = "node.0.13"

	g := dashboardGeometry(m.dashboardOptions())
	card := listSearchTarget(t, m.proxyFrame().Targets(g.Width, true), m.focus)
	const headerHeight = 1
	m.scroll = card.Y + m.proxyFrame().CardPadding() + 1 - headerHeight
	m.renderLayout()

	visibleCard := findTarget(t, m, m.focus)
	if visibleCard.Y != g.Y+headerHeight || visibleCard.Tooltip.Text != "" || m.tooltip.offscreen.ID != m.focus {
		t.Fatalf("expected only the lower rows of the card to remain visible under the pinned header: %+v", visibleCard)
	}
	m, cmd := update(m, tea.MouseMotionMsg{X: visibleCard.X + 2, Y: visibleCard.Y})
	if cmd != nil || m.tooltip.pointer.ID != "" {
		t.Fatal("hovering a visible card with its name clipped triggered a tooltip")
	}
	m, _ = update(m, special(tea.KeyF1))
	revealed := findTarget(t, m, m.focus)
	tooltip := m.tooltip.bounds
	if !m.tooltip.keyboard || revealed.Tooltip.Text != name || tooltip.W == 0 || tooltip.Y != revealed.Y+m.proxyFrame().CardPadding()+1 {
		t.Fatalf("F1 should reveal the name and put the tooltip below it, clear of the pinned header: card=%+v, tip=%+v", revealed, tooltip)
	}
}

func TestProxyResizeKeepsFocusedExpandedGroup(t *testing.T) {
	m, _ := proxiesModel(t, 200, 40)
	moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup("AUTO") })
	moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup("PROXY") })
	// Tab can reach another expanded group's action without changing the last
	// active group. Narrow browsing must follow the actual keyboard location.
	m.focus = "proxies.test.1"
	m.layout()
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if m.proxies.ActiveGroup != "AUTO" || m.focus != "proxies.test.1" || !hasAction(m.targets, "node.1.0") {
		t.Fatal("narrow resize lost the focused expanded group")
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 200, Height: 40})
	if !m.proxyFrame().ExpandedGroup("PROXY") || !m.proxyFrame().ExpandedGroup("AUTO") {
		t.Fatal("returning to wide layout lost the original expansion state")
	}
}
