package tui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func setProxyTestGroup(m *Model, name string) {
	m.proxies.Expanded = make(map[string]bool)
	m.proxies.ActiveGroup = name
	if name != "" {
		m.proxies.Expanded[name] = true
	}
}

func proxiesModel(t *testing.T, width, height int) (Model, *proxiesPTYBackend) {
	t.Helper()
	b := newProxiesPTYBackend()
	m := newTestModel(t.Context(), b, "en")
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	m.width, m.height = width, height
	m.navigate("proxies")
	setProxyTestGroup(&m, "PROXY")
	m.focus = "group.0"
	m.syncProxies()
	m.layout()
	return m, b
}

// Paint just the first group's cards using the same layout and clipping as a scroll.
func proxyTestGrid(t *testing.T, m *Model, width int) layout.Block {
	t.Helper()
	frame := m.proxyFrame()
	body := frame.LayoutBody(width)
	for i, part := range body.Parts {
		if part.Group == 0 && len(part.Members) > 0 {
			end := body.Total
			if i+1 < len(body.Parts) {
				end = body.Parts[i+1].Y
			}
			grid := frame.PaintBody(body, part.Y, end)
			// PaintBody keeps logical body coordinates. The assertions below
			// inspect just this grid, starting at its first line.
			for j := range grid.Targets {
				grid.Targets[j].Y -= part.Y
			}
			return grid
		}
	}
	t.Fatal("first group has no expanded grid")
	return layout.Block{}
}

func proxyTestTarget(t *testing.T, m *Model, group, node string) app.ProxyDelayTarget {
	t.Helper()
	target, ok := m.proxyFrame().DelayTarget(group, node)
	if !ok {
		t.Fatalf("unresolved delay target %s/%s", group, node)
	}
	return target
}

func setProxyTestMeasurement(t *testing.T, m *Model, group, node string, result controller.ProxyDelay) {
	t.Helper()
	target := proxyTestTarget(t, m, group, node)
	if m.proxies.Latency.Samples == nil {
		m.proxies.Latency.Samples = make(map[app.ProxyDelayKey]proxies.Measurement)
	}
	sample := proxies.Measurement{Result: result}
	if result.State == "success" {
		sample.Last = result
	}
	m.proxies.Latency.Samples[target.Key()] = sample
}

func setProxyTestProgress(m *Model, group string, completed, total int, testing, canceled bool) {
	if m.proxies.Latency.Groups == nil {
		m.proxies.Latency.Groups = make(map[string]proxies.LatencyGroup)
	}
	m.proxies.Latency.Groups[group] = proxies.LatencyGroup{Completed: completed, Total: total, Testing: testing, Canceled: canceled}
}

func setProxyTestPending(t *testing.T, m *Model, group, node string, state app.ProxyDelayState) {
	t.Helper()
	if m.proxies.Latency.Pending == nil {
		m.proxies.Latency.Pending = make(map[app.ProxyDelayKey]proxies.DelayPending)
	}
	moveProxyFrame(m, func(frame *proxies.Frame) {
		frame.ApplyDelayTarget(1, app.ProxyDelayTargetUpdate{Target: proxyTestTarget(t, m, group, node), State: state})
	})
}

func prepareProxyTestDirectory(m *Model) {
	m.proxies.Latency.Directory = nil
	m.syncProxies()
}

func proxyTestResult(t *testing.T, m *Model, group, node string, id app.ProxyDelayRunID, delay int) app.ProxyDelayRunUpdate {
	t.Helper()
	target := proxyTestTarget(t, m, group, node)
	return app.ProxyDelayRunUpdate{
		ID: id, Targets: []app.ProxyDelayTargetUpdate{{
			Target: target, State: app.ProxyDelaySuccess,
			Result: controller.ProxyDelay{State: "success", Delay: delay, Time: time.Now(), URL: controller.DefaultProxyDelayURL},
		}},
	}
}

func TestProxiesFocusAndObservedSelectionRemainIndependent(t *testing.T) {
	m, b := proxiesModel(t, 160, 40)
	m.focus = "node.0.1"
	m.layout()
	if _, g, node, ok := m.proxyFrame().AtFocus(); !ok || node != "HK 01" || g.Now != "AUTO" {
		t.Fatal("moving focus changed the core's selection")
	}
	current := ansi.Strip(strings.Join(m.proxyFrame().Node(0, 0, 50).Lines, "\n"))
	focused := ansi.Strip(strings.Join(m.proxyFrame().Node(0, 1, 50).Lines, "\n"))
	currentLines, focusedLines := strings.Split(current, "\n"), strings.Split(focused, "\n")
	if len(currentLines) != 4 || len(focusedLines) != 4 ||
		!strings.HasPrefix(currentLines[1], "▌ AUTO") || !strings.HasPrefix(focusedLines[1], " ›HK 01") ||
		strings.Contains(current, "✓") || strings.Contains(focused, "✓") {
		t.Fatalf("focus/selection markers confused: current=%q focused=%q", current, focused)
	}
	for _, line := range currentLines[1:3] {
		if !strings.HasPrefix(line, "▌ ") || strings.Contains(focused, "▌") {
			t.Fatalf("selection rail did not span only the selected card: current=%q focused=%q", current, focused)
		}
	}
	m, cmd := update(m, special(tea.KeyEnter))
	if !m.busy || m.snapshot.Groups[0].Now != "AUTO" || m.proxies.PendingNode != "HK 01" {
		t.Fatal("selection was shown optimistically before the core confirmed it")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if m.busy || m.snapshot.Groups[0].Now != "HK 01" || m.proxies.PendingNode != "" || b.selections != 1 {
		t.Fatalf("selection confirmation failed: group=%+v count=%d", m.snapshot.Groups[0], b.selections)
	}
	selected := ansi.Strip(m.proxyFrame().Node(0, 1, 50).Lines[1])
	if !strings.HasPrefix(selected, "▌›HK 01") || strings.Contains(selected, "✓") {
		t.Fatalf("focus erased current selection: %q", selected)
	}
}

func TestProxiesAutomaticMemberActivationStaysInList(t *testing.T) {
	for _, width := range []int{80, 160} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, backend := proxiesModel(t, width, 40)
			setProxyTestGroup(&m, "AUTO")
			m.focus = "group.1"
			m.rememberPageView()
			m.layout()
			node := findTarget(t, m, "node.1.0")
			scrollBeforeClick := m.scroll
			var cmd tea.Cmd
			m, cmd = click(m, node)
			if cmd != nil || m.focus != node.ID {
				t.Fatalf("clicking an automatic member did not only focus its card: focus=%s", m.focus)
			}
			for _, press := range []tea.KeyPressMsg{special(tea.KeyEnter), key("i")} {
				m, cmd = update(m, press)
				if cmd != nil || m.busy || m.wizard.Open || m.page != "proxies" || m.focus != node.ID ||
					m.scroll != scrollBeforeClick || backend.selections != 0 || m.snapshot.Groups[1].Now != "HK 02" {
					t.Fatalf("automatic member activation changed the list or selected a node: focus=%s scroll=%d", m.focus, m.scroll)
				}
			}
			findTarget(t, m, "node.1.1")
			findTarget(t, m, "proxies.delay.1.0")
		})
	}
}

func TestProxiesReferenceArrowSharesKeyboardFocusWithCard(t *testing.T) {
	for _, width := range []int{80, 160} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, backend := proxiesModel(t, width, 40)
			m.snapshot.Groups[0].Now = "HK 01"
			m.focus = "node.0.1"
			m.layout()
			m, cmd := clickTarget(t, m, "proxies.reference.0.0")
			if cmd != nil || m.proxies.ActiveGroup != "AUTO" || backend.selections != 0 {
				t.Fatal("clicking the arrow did not browse the referenced group")
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.focus != "node.0.0" || m.proxies.ActiveGroup != "PROXY" {
				t.Fatalf("return did not focus the source card: %s", m.focus)
			}
			for _, target := range m.focusTargets() {
				if strings.HasPrefix(target.ID, "proxies.reference.") {
					t.Fatalf("mouse arrow acquired its own Tab stop: %s", target.ID)
				}
			}
			tabbed, _ := update(m, special(tea.KeyTab))
			if tabbed.focus == "node.0.0" || strings.HasPrefix(tabbed.focus, "proxies.reference.") {
				t.Fatalf("Tab did not leave the card: %s", tabbed.focus)
			}
			m, cmd = update(m, key(" "))
			if cmd == nil || m.proxies.PendingGroup != "PROXY" || m.proxies.PendingNode != "AUTO" || len(m.proxies.History) != 0 {
				t.Fatal("Space on the returned card did not select its parent group's member")
			}
		})
	}
}

func TestProxiesReturnRestoresNamesAfterGroupAndMemberReordering(t *testing.T) {
	for _, origin := range []string{"node", "reference"} {
		t.Run(origin, func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 40)
			m.focus = "node.0.0"
			m.rememberPageView()
			if origin == "reference" {
				m.proxyActivate("proxies.reference.0.0")
			} else {
				moveProxyFrame(&m, func(frame *proxies.Frame) { frame.BrowseReference("AUTO") })
			}
			m.snapshot.Groups[0], m.snapshot.Groups[2] = m.snapshot.Groups[2], m.snapshot.Groups[0]
			g := &m.snapshot.Groups[2]
			g.All[0], g.All[2] = g.All[2], g.All[0]
			if !updateProxyFrame(&m, func(frame *proxies.Frame) bool { return frame.Back() }) || m.proxies.ActiveGroup != "PROXY" || m.focus != "node.2.2" {
				t.Fatalf("return followed stale row indexes: group=%s focus=%s", m.proxies.ActiveGroup, m.focus)
			}
		})
	}
}

func TestProxiesReferenceCardFocusSurvivesLiveReordering(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	m.focus = "node.0.0"
	m.layout()
	m.snapshot.Groups[0], m.snapshot.Groups[2] = m.snapshot.Groups[2], m.snapshot.Groups[0]
	g := &m.snapshot.Groups[2]
	g.All[0], g.All[2] = g.All[2], g.All[0]
	m.layout()
	if m.focus != "node.2.2" || m.pageViews["proxies"].group != "PROXY" || m.pageViews["proxies"].node != "AUTO" {
		t.Fatalf("live refresh reassigned reference card focus: focus=%s state=%+v", m.focus, m.pageViews["proxies"])
	}
	g.All = append(g.All[:2], g.All[3:]...)
	m.layout()
	assertFocus(t, m, "group.2")
}

func TestProxiesModeChangeResetsNarrowAndReferencedLocations(t *testing.T) {
	for _, width := range []int{80, 160} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, _ := proxiesModel(t, width, 40)
			m.focus = "node.0.0"
			moveProxyFrame(&m, func(frame *proxies.Frame) { frame.BrowseReference("AUTO") })
			m, _ = update(m, key("/"), paste("HK 01"))
			if m.proxies.ActiveGroup != "AUTO" || !m.proxyFrame().SearchVisible() || m.proxyFrame().Query() != "hk 01" {
				t.Fatal("fixture did not start searching the reference group")
			}
			m.snapshot.Mode.Actual = "global"
			m.syncProxies()
			m.layout()
			groups := m.proxyFrame().VisibleGroups()
			if len(groups) != 1 || m.snapshot.Groups[groups[0]].Name != "GLOBAL" || len(m.proxies.History) != 0 {
				t.Fatalf("global mode retained an earlier directory: %+v history=%+v", groups, m.proxies.History)
			}
			if m.proxies.Editing || m.proxyFrame().Query() != "" || m.proxyFrame().SearchVisible() || hasAction(m.targets, "proxies.search") {
				t.Fatal("mode change left the old group's filter or editor active")
			}
			setProxyTestGroup(&m, "GLOBAL")
			m.focus = "node.8.0"
			moveProxyFrame(&m, func(frame *proxies.Frame) { frame.BrowseReference("PROXY") })
			groups = m.proxyFrame().VisibleGroups()
			want := []string{"PROXY"}
			var names []string
			for _, gi := range groups {
				names = append(names, m.snapshot.Groups[gi].Name)
			}
			if !reflect.DeepEqual(names, want) {
				t.Fatalf("global mode prevented explicit reference browsing: got %v, want %v", names, want)
			}
			updateProxyFrame(&m, func(frame *proxies.Frame) bool { return frame.Back() })
			if m.proxies.ActiveGroup != "GLOBAL" || m.focus != "node.8.0" {
				t.Fatalf("global reference back failed: group=%s focus=%s", m.proxies.ActiveGroup, m.focus)
			}
		})
	}
}

func TestProxiesClickingModeUsesSharedAction(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	m, cmd := clickTarget(t, m, "mode.global")
	if !m.busy || cmd == nil {
		t.Fatal("mode click did not begin its action")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if m.busy || m.snapshot.Mode.Actual != "global" {
		t.Fatalf("mode click did not adopt the confirmed mode: busy=%t mode=%s", m.busy, m.snapshot.Mode.Actual)
	}
}

func TestProxiesGridVerticalAndHorizontalTraversal(t *testing.T) {
	for _, test := range []struct{ width, columns int }{{140, 3}, {150, 4}} {
		t.Run(fmt.Sprint(test.columns, "columns"), func(t *testing.T) {
			m, _ := proxiesModel(t, test.width, 40)
			m.snapshot.Groups[0].All = nil
			for i := 0; i < 11; i++ {
				m.snapshot.Groups[0].All = append(m.snapshot.Groups[0].All, fmt.Sprintf("leaf-%02d", i))
			}
			m.layout()
			if columns := m.proxyFrame().Grid(dashboardBodyWidth(m.dashboardOptions())).Columns; columns != test.columns {
				t.Fatalf("width %d produced %d columns, want %d", test.width, columns, test.columns)
			}
			m, _ = update(m, special(tea.KeyDown))
			assertFocus(t, m, "node.0.0")
			m.focus = "node.0.1"
			m.rememberPageView()
			m, _ = update(m, special(tea.KeyRight))
			assertFocus(t, m, "node.0.2")
			m, _ = update(m, special(tea.KeyLeft))
			assertFocus(t, m, "node.0.1")
			m, _ = update(m, special(tea.KeyDown))
			if want := fmt.Sprintf("node.0.%d", 1+test.columns); m.focus != want {
				t.Fatalf("Down changed the active column: got %s, want %s", m.focus, want)
			}
			m, _ = update(m, special(tea.KeyUp))
			assertFocus(t, m, "node.0.1")
			lastIndex := len(m.snapshot.Groups[0].All) - 1
			lastRowStart := lastIndex / test.columns * test.columns
			m.focus = fmt.Sprintf("node.0.%d", lastRowStart-1)
			m.rememberPageView()
			m, _ = update(m, special(tea.KeyDown))
			if want := fmt.Sprintf("node.0.%d", lastIndex); m.focus != want {
				t.Fatalf("Down into a partial row missed its nearest card: got %s, want %s", m.focus, want)
			}
			m, _ = update(m, special(tea.KeyRight))
			if want := fmt.Sprintf("node.0.%d", lastIndex); m.focus != want {
				t.Fatalf("Right crossed the row boundary: got %s, want %s", m.focus, want)
			}
			m, _ = update(m, special(tea.KeyUp))
			if want := fmt.Sprintf("node.0.%d", lastIndex-test.columns); m.focus != want {
				t.Fatalf("Up from a partial row changed its column: got %s, want %s", m.focus, want)
			}
		})
	}
}

func TestProxiesVerticalTraversalStopsAtBoundaryRows(t *testing.T) {
	for _, test := range []struct{ width, columns int }{{140, 3}, {150, 4}} {
		for _, partial := range []bool{false, true} {
			t.Run(fmt.Sprint(test.columns, "columns/partial=", partial), func(t *testing.T) {
				m, _ := proxiesModel(t, test.width, 40)
				m.snapshot.Groups = m.snapshot.Groups[:1]
				group := &m.snapshot.Groups[0]
				group.All = nil
				count := 2 * test.columns
				if partial {
					count--
				}
				for i := 0; i < count; i++ {
					group.All = append(group.All, fmt.Sprintf("leaf-%02d", i))
				}
				group.Now = group.All[0]
				m.layout()
				for index := test.columns; index < count; index++ {
					for _, down := range []tea.KeyPressMsg{special(tea.KeyDown), key("j")} {
						want := fmt.Sprintf("node.0.%d", index)
						m.focus = want
						m.rememberPageView()
						m, _ = update(m, down)
						assertFocus(t, m, want)
					}
				}
				for column := 0; column < test.columns; column++ {
					m.focus = fmt.Sprintf("node.0.%d", column)
					m.rememberPageView()
					m, _ = update(m, special(tea.KeyUp))
					assertFocus(t, m, "group.0")
					m, _ = update(m, special(tea.KeyUp))
					assertFocus(t, m, "group.0")
				}
			})
		}
	}
}

func TestProxiesPendingSelectionKeepsVerticalGridNavigation(t *testing.T) {
	for _, test := range []struct{ width, columns int }{{140, 3}, {150, 4}} {
		t.Run(fmt.Sprint(test.columns, "columns"), func(t *testing.T) {
			m, backend := proxiesModel(t, test.width, 40)
			m.snapshot.Groups = m.snapshot.Groups[:1]
			m.focus = "node.0.1"
			m.layout()
			m, pending := update(m, special(tea.KeyEnter))
			if !m.busy || pending == nil || m.proxies.PendingNode != "HK 01" || backend.selections != 0 {
				t.Fatal("selection did not enter the pending backend operation")
			}
			// Keep the selection command pending while driving normal Update keys.
			m, _ = update(m, special(tea.KeyDown))
			if want := fmt.Sprintf("node.0.%d", 1+test.columns); m.focus != want {
				t.Fatalf("pending selection changed the column on Down: got %s, want %s", m.focus, want)
			}
			m, _ = update(m, special(tea.KeyUp))
			assertFocus(t, m, "node.0.1")
			lastRow := (len(m.snapshot.Groups[0].All) - 1) / test.columns * test.columns
			for index := lastRow; index < len(m.snapshot.Groups[0].All); index++ {
				m.focus = fmt.Sprintf("node.0.%d", index)
				m.rememberPageView()
				want := m.focus
				m, _ = update(m, special(tea.KeyDown))
				assertFocus(t, m, want)
			}
			if !m.busy || backend.selections != 0 || m.snapshot.Groups[0].Now != "AUTO" {
				t.Fatal("grid navigation completed or changed the pending selection")
			}
		})
	}
}

func TestProxiesShortGroupsKeepTheAvailableColumnWidth(t *testing.T) {
	for _, size := range []struct{ width, columns int }{{80, 2}, {120, 3}, {150, 4}} {
		for _, test := range []struct {
			name  string
			count int
		}{{"one member", 1}, {"two members", 2}} {
			t.Run(fmt.Sprint(size.width, "/", test.name), func(t *testing.T) {
				m, _ := proxiesModel(t, size.width, 40)
				width := dashboardBodyWidth(m.dashboardOptions())
				full := proxyTestGrid(t, &m, width)
				left, right := width, 0
				for _, hit := range full.Targets {
					if proxies.CardFocus(hit.ID) == "node.0.0" {
						left, right = min(left, hit.X), max(right, hit.X+hit.W)
					}
				}
				cardWidth := right - left
				m.snapshot.Groups[0].All = m.snapshot.Groups[0].All[:test.count]
				body := proxyTestGrid(t, &m, width)
				type bounds struct{ left, right int }
				cards := make(map[string]bounds)
				for _, hit := range body.Targets {
					id := proxies.CardFocus(hit.ID)
					if !strings.HasPrefix(id, "node.") {
						continue
					}
					card, found := cards[id]
					if !found {
						card.left = hit.X
					}
					card.left, card.right = min(card.left, hit.X), max(card.right, hit.X+hit.W)
					cards[id] = card
				}
				wantCount := test.count
				if len(cards) != wantCount || m.proxyFrame().Grid(width).Columns != size.columns {
					t.Fatalf("short group lost cards or changed its available slots: cards=%d columns=%d", len(cards), m.proxyFrame().Grid(width).Columns)
				}
				positions := make(map[int]bool)
				for _, card := range cards {
					if card.right-card.left != cardWidth {
						t.Fatalf("short group stretched its card: bounds=%+v want width=%d", card, cardWidth)
					}
					positions[card.left] = true
				}
				for column := 0; column < wantCount; column++ {
					if !positions[m.proxyFrame().Grid(width).Indent+column*(cardWidth+1)] {
						t.Fatalf("short group did not retain left-aligned column slots: %+v", positions)
					}
				}
			})
		}
	}
}

func TestProxiesColumnsStopAtFourOnWideScreens(t *testing.T) {
	for _, test := range []struct{ width, columns int }{{60, 1}, {62, 1}, {63, 2}, {80, 2}, {92, 2}, {93, 3}, {115, 2}, {116, 3}, {120, 3}, {145, 3}, {146, 4}, {150, 4}, {200, 4}, {240, 4}, {400, 4}} {
		t.Run(fmt.Sprint(test.width), func(t *testing.T) {
			m, _ := proxiesModel(t, test.width, 40)
			if got := m.proxyFrame().Grid(dashboardBodyWidth(m.dashboardOptions())).Columns; got != test.columns {
				t.Fatalf("terminal width %d produced %d columns, want %d", test.width, got, test.columns)
			}
		})
	}
}

func TestProxiesCardKeepsItsReferenceActionIndependent(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	m.focus = "node.0.0"
	const summary = "Hong Kong 02 · Dedicated route"
	m.snapshot.Groups[1].Now = summary
	m.snapshot.Groups[1].All = []string{summary}
	m.snapshot.Proxies[summary] = controller.Proxy{Name: summary, Type: "Trojan"}
	const width = 50
	card := m.proxyFrame().Node(0, 0, width)
	if len(card.Lines) != 4 {
		t.Fatalf("card has %d rows, want two content rows with edges", len(card.Lines))
	}
	for y, line := range card.Lines[1:3] {
		line = ansi.Strip(line)
		if ansi.StringWidth(line) != width || !strings.HasPrefix(line, "▌") || !strings.HasSuffix(line, "  ") {
			t.Fatalf("card row %d lost its rail or padding: %q", y, line)
		}
	}

	nameRow, metaRow := ansi.Strip(card.Lines[1]), ansi.Strip(card.Lines[2])
	if !strings.HasPrefix(nameRow, "▌›AUTO") || !strings.HasSuffix(nameRow, " "+widget.IconTest+"  ") {
		t.Fatalf("name and delay lost their left and right alignment: %q", nameRow)
	}
	if !strings.HasPrefix(metaRow, "▌ URLTest · "+summary) || !strings.HasSuffix(metaRow, " "+proxies.IconEnterGroup+"  ") {
		t.Fatalf("reference summary should use the space up to the arrow: %q", metaRow)
	}

	assertRegions(t, card.Targets, width, 4)
	var hits [4][width]string
	for _, hit := range card.Targets {
		for y := hit.Y; y < hit.Y+hit.H; y++ {
			for x := hit.X; x < hit.X+hit.W; x++ {
				if hits[y][x] != "" {
					t.Fatalf("card actions overlap at (%d,%d): %q and %q", x, y, hits[y][x], hit.ID)
				}
				hits[y][x] = hit.ID
			}
		}
	}
	for y, row := range hits {
		for x, id := range row {
			want := "node.0.0"
			switch {
			case y < 2 && x >= width-5:
				want = "proxies.delay.0.0"
			case y >= 2 && x >= width-5:
				want = "proxies.reference.0.0"
			}
			if id != want {
				t.Fatalf("card cell (%d,%d) routes to %q, want %q", x, y, id, want)
			}
		}
	}
	for scroll := range card.Lines {
		if got := proxies.VisibleRange(m.locale, card.Targets, scroll, 1, width); got != "" {
			t.Fatalf("a single visible member showed a redundant range: row=%d got=%q", scroll, got)
		}
	}
}

func TestProxiesReferenceArrowKeepsItsCellWhenFocusedOrHovered(t *testing.T) {
	for _, test := range []struct {
		name, current, focus, hover, color string
	}{
		{name: "ordinary", current: "HK 01", color: theme.Muted},
		{name: "selected", current: "AUTO", color: theme.Muted},
		{name: "hovered card", current: "HK 01", hover: "node.0.0", color: theme.Muted},
		{name: "focused card", current: "HK 01", focus: "node.0.0", color: theme.Foreground},
		{name: "focused selected card", current: "AUTO", focus: "node.0.0", color: theme.Foreground},
		{name: "focused delay", current: "HK 01", focus: "proxies.delay.0.0", color: theme.Muted},
		{name: "hovered reference", current: "HK 01", hover: "proxies.reference.0.0", color: theme.Accent},
		{name: "hovered selected reference", current: "AUTO", hover: "proxies.reference.0.0", color: theme.Accent},
		{name: "hovered delay", current: "AUTO", hover: "proxies.delay.0.0", color: theme.Muted},
	} {
		t.Run(test.name, func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 40)
			m.snapshot.Groups[0].Now, m.focus, m.hover = test.current, test.focus, test.hover
			const width = 50
			const right = width - 2
			for _, status := range []string{"idle", "testing", "result"} {
				t.Run(status, func(t *testing.T) {
					expected := widget.IconTest
					switch status {
					case "testing":
						setProxyTestPending(t, &m, "PROXY", "AUTO", app.ProxyDelayRunning)
						t.Cleanup(m.proxies.StopTests)
						expected = m.probeSpinner.View()
					case "result":
						setProxyTestMeasurement(t, &m, "PROXY", "AUTO", controller.ProxyDelay{State: "success", Delay: 127})
						expected = "7"
					}
					card := m.proxyFrame().Node(0, 0, width)
					screen := uv.NewScreenBuffer(width, len(card.Lines))
					uv.NewStyledString(strings.Join(card.Lines, "\n")).Draw(screen, screen.Bounds())
					arrow := screen.CellAt(right-1, 2)
					if arrow.Content != proxies.IconEnterGroup || arrow.Width != 1 || screen.CellAt(right, 2).Content != " " {
						t.Fatalf("reference arrow moved or occupied more than one terminal cell: %+v", arrow)
					}
					if delay := screen.CellAt(right-ansi.StringWidth(expected), 1); delay.Content != expected {
						t.Fatalf("delay indicator is not aligned with the arrow: %q, want %q", delay.Content, expected)
					}
					expectThemeColor(t, "reference arrow color", arrow.Style.Fg, test.color)
					focusCell := screen.CellAt(1, 1)
					if got := focusCell.Content == widget.IconFocus; got != (test.focus != "") {
						t.Fatalf("keyboard focus marker did not stay at the left edge: focus=%q marked=%t", test.focus, got)
					}
					if test.focus != "" {
						expectThemeColor(t, "focus marker color", focusCell.Style.Fg, theme.Focus)
					}
				})
			}
		})
	}
}

func TestProxiesNodeActionCornersDoNotSelectReference(t *testing.T) {
	for _, height := range []int{16, 24, 45} {
		for _, enter := range []bool{false, true} {
			t.Run(fmt.Sprintf("height=%d/enter=%t", height, enter), func(t *testing.T) {
				m, backend := proxiesModel(t, 160, height)
				m.snapshot.Groups[0].Now = "HK 01"
				m.layout()
				card := findTarget(t, m, "node.0.0")
				grid := m.proxyFrame().Grid(dashboardBodyWidth(m.dashboardOptions()))
				x, y := card.X+grid.CardWidth-1, card.Y
				want := "proxies.delay.0.0"
				if enter {
					y += card.H - 1
					want = "proxies.reference.0.0"
				}
				for _, target := range m.targets {
					if x >= target.X && x < target.X+target.W && y >= target.Y && y < target.Y+target.H && target.ID != want {
						t.Fatalf("corner overlaps %s, want only %s", target.ID, want)
					}
				}
				m, _ = update(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
				defer m.proxies.StopTests()
				if backend.selections != 0 || m.proxies.PendingNode != "" || m.snapshot.Groups[0].Now != "HK 01" {
					t.Fatal("clicking the action corner selected the reference")
				}
				if enter {
					if m.proxies.ActiveGroup != "AUTO" || len(m.proxies.Latency.Runs) != 0 {
						t.Fatalf("arrow did not enter AUTO independently: %q", m.proxies.ActiveGroup)
					}
				} else if len(m.proxies.Latency.Runs) != 1 || m.proxies.ActiveGroup != "PROXY" {
					t.Fatalf("delay did not start independently: %q", m.proxies.ActiveGroup)
				}
			})
		}
	}
}

func TestProxiesCardEdgesSelectItsNode(t *testing.T) {
	for _, position := range []struct {
		label string
		row   int
		right bool
	}{
		{"top left", 0, false}, {"top right", 0, true},
		{"name right", 1, true}, {"metadata right", 2, true},
		{"bottom left", 3, false}, {"bottom right", 3, true},
	} {
		t.Run(position.label, func(t *testing.T) {
			m, backend := proxiesModel(t, 160, 40)
			m.snapshot.Groups[0].Now = "HK 01"
			m.layout()
			left, right, top := m.width, 0, m.height
			for _, hit := range m.targets {
				if hit.ID == "node.0.0" {
					left, right = min(left, hit.X), max(right, hit.X+hit.W)
					top = min(top, hit.Y)
				}
			}
			x, y := left, top+position.row
			if position.right {
				x = right - 1
			}
			m, cmd := update(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			if cmd == nil || !m.busy || m.proxies.PendingNode != "AUTO" || m.proxies.ActiveGroup != "PROXY" {
				t.Fatalf("padding click did not select its reference card: position=%s focus=%s pending=%s expanded=%s", position.label, m.focus, m.proxies.PendingNode, m.proxies.ActiveGroup)
			}
			m, _ = update(m, actionCmd(t, cmd)())
			if backend.selections != 1 || m.snapshot.Groups[0].Now != "AUTO" {
				t.Fatal("padding selection was not confirmed by the backend")
			}
		})
	}
}

func TestProxiesReferenceTraversalIsolatesMembersAndRestoresLocation(t *testing.T) {
	for _, tc := range []struct {
		width int
		style string
	}{
		{80, prefs.IconsBasic}, {160, prefs.IconsBasic},
		{80, prefs.IconsNerd}, {160, prefs.IconsNerd},
	} {
		t.Run(fmt.Sprintf("%s/%d", tc.style, tc.width), func(t *testing.T) {
			m, _ := proxiesModel(t, tc.width, 20)
			m.iconStyle = tc.style
			back := "← "
			if tc.style == prefs.IconsNerd {
				back = m.icons().Glyph(widget.IconBack) + "  "
			}
			m.focus = "node.0.0"
			m.scroll = 4
			m.rememberPageView()
			location := m.proxyFrame().Location()
			moveProxyFrame(&m, func(frame *proxies.Frame) { frame.BrowseReference("AUTO") })
			m.layout()
			groups := m.proxyFrame().VisibleGroups()
			if len(groups) != 1 || m.snapshot.Groups[groups[0]].Name != "AUTO" {
				t.Fatalf("reference view mixed in the directory: %v", groups)
			}
			if m.proxies.ActiveGroup != "AUTO" || !hasAction(m.targets, "group.1") {
				t.Fatalf("reference target was not expanded and revealed: expanded=%s focus=%s scroll=%d", m.proxies.ActiveGroup, m.focus, m.scroll)
			}
			if tc.width == 80 {
				hit := findTarget(t, m, "group.1")
				if hasAction(m.targets, "proxies.back") || hit.Tooltip.Text != m.tr("proxies.back") ||
					!strings.Contains(ansi.Strip(m.screen), back+"AUTO") {
					t.Fatalf("narrow reference return: %+v", hit)
				}
			} else {
				hit := findTarget(t, m, "proxies.back")
				line := strings.Split(ansi.Strip(m.screen), "\n")[hit.Y]
				if face := strings.TrimSpace(ansi.Cut(line, hit.X, hit.X+hit.W)); face != back+m.tr("proxies.back") {
					t.Fatalf("wide reference return lost its label: %q", face)
				}
			}
			if !updateProxyFrame(&m, func(frame *proxies.Frame) bool { return frame.Back() }) || m.proxies.ActiveGroup != location.Group || m.focus != location.Focus || m.scroll != location.Scroll {
				t.Fatalf("reference return lost parent location: got %+v, want %+v", m.proxyFrame().Location(), location)
			}
		})
	}
}

func TestProxiesDistantReferenceRevealsMembersAndRestoresParent(t *testing.T) {
	for _, width := range []int{80, 160} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, _ := proxiesModel(t, width, 20)
			parent := m.snapshot.Groups[0]
			parent.All = []string{"HK 01", "HK 02", "JP 01", "SG 01", "US 01", "DIRECT", "REJECT"}
			for i := 7; i < 16; i++ {
				parent.All = append(parent.All, fmt.Sprintf("parent-leaf-%d", i))
			}
			parent.All = append(parent.All, "REMOTE")
			parent.Now = "HK 01"
			m.snapshot.Groups = []controller.Group{parent}
			for i := 0; i < 24; i++ {
				m.snapshot.Groups = append(m.snapshot.Groups, controller.Group{Name: fmt.Sprintf("spacer-%02d", i), Type: "Selector", Now: "HK 01", All: []string{"HK 01"}})
			}
			target := len(m.snapshot.Groups)
			m.snapshot.Groups = append(m.snapshot.Groups, controller.Group{Name: "REMOTE", Type: "Selector", Now: "JP 01", All: []string{"HK 01", "HK 02", "JP 01", "SG 01", "US 01"}})
			reference := fmt.Sprintf("proxies.reference.0.%d", len(parent.All)-1)
			m.focus, m.scroll = proxies.CardFocus(reference), 4
			m.rememberPageView()
			m.layout()
			location := m.proxyFrame().Location()
			if location.Scroll <= 0 {
				t.Fatal("fixture did not retain a valid scrolled parent position")
			}
			m.proxyActivate(reference)
			m.layout()
			if m.proxies.ActiveGroup != "REMOTE" || !hasAction(m.targets, fmt.Sprintf("node.%d.0", target)) {
				t.Fatalf("distant reference revealed only its heading: expanded=%s scroll=%d targets=%+v", m.proxies.ActiveGroup, m.scroll, m.targets)
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.proxies.ActiveGroup != location.Group || m.focus != location.Focus || m.scroll != location.Scroll {
				t.Fatalf("return from distant reference lost the parent location: got %+v, want %+v", m.proxyFrame().Location(), location)
			}
		})
	}
}

func TestProxiesArrowKeysStayInTheCurrentGroupContext(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	m.focus = "node.0.0"
	m.rememberPageView()
	m, _ = update(m, special(tea.KeyRight))
	if m.focus != "node.0.1" || m.proxies.ActiveGroup != "PROXY" || len(m.proxies.History) != 0 {
		t.Fatalf("Right entered a reference before moving to its adjacent node: focus=%s expanded=%s", m.focus, m.proxies.ActiveGroup)
	}
	columns := m.proxyFrame().Grid(dashboardBodyWidth(m.dashboardOptions())).Columns
	m.snapshot.Groups[0].All[0], m.snapshot.Groups[0].All[columns-1] = m.snapshot.Groups[0].All[columns-1], m.snapshot.Groups[0].All[0]
	reference := fmt.Sprintf("node.0.%d", columns-1)
	m.focus = reference
	m.rememberPageView()
	m, _ = update(m, special(tea.KeyRight))
	if m.focus != reference || m.proxies.ActiveGroup != "PROXY" || len(m.proxies.History) != 0 {
		t.Fatalf("Right at the row edge changed the current context: focus=%s group=%s history=%d", m.focus, m.proxies.ActiveGroup, len(m.proxies.History))
	}
	m, _ = update(m, key("o"))
	if m.proxies.ActiveGroup != "AUTO" || len(m.proxies.History) != 1 {
		t.Fatalf("o did not enter the focused reference: group=%s history=%d", m.proxies.ActiveGroup, len(m.proxies.History))
	}
	m.focus = "node.1.1"
	m.rememberPageView()
	m, _ = update(m, special(tea.KeyLeft))
	if m.focus != "node.1.0" || m.proxies.ActiveGroup != "AUTO" || len(m.proxies.History) != 1 {
		t.Fatalf("Left returned before moving to its adjacent node: focus=%s expanded=%s", m.focus, m.proxies.ActiveGroup)
	}
	m, _ = update(m, special(tea.KeyLeft))
	if m.focus != "node.1.0" || m.proxies.ActiveGroup != "AUTO" || len(m.proxies.History) != 1 {
		t.Fatalf("Left at the row edge changed the current context: focus=%s group=%s history=%d", m.focus, m.proxies.ActiveGroup, len(m.proxies.History))
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.proxies.ActiveGroup != "PROXY" || m.focus != reference || len(m.proxies.History) != 0 {
		t.Fatalf("Escape did not restore the source reference: focus=%s group=%s history=%d", m.focus, m.proxies.ActiveGroup, len(m.proxies.History))
	}
}

func TestProxiesReferenceActionDoesNotSelectItsNode(t *testing.T) {
	for _, width := range []int{80, 160} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, backend := proxiesModel(t, width, 40)
			m, cmd := clickTarget(t, m, "proxies.reference.0.0")
			if cmd != nil || m.busy || backend.selections != 0 || m.proxies.ActiveGroup != "AUTO" {
				t.Fatalf("reference action selected its parent node: expanded=%s selections=%d busy=%t", m.proxies.ActiveGroup, backend.selections, m.busy)
			}
			updateProxyFrame(&m, func(frame *proxies.Frame) bool { return frame.Back() })
			m.snapshot.Groups[0].Now = "HK 01"
			m.layout()
			m, cmd = clickTarget(t, m, "node.0.0")
			if cmd == nil || !m.busy || m.proxies.ActiveGroup != "PROXY" || m.proxies.PendingNode != "AUTO" {
				t.Fatal("reference card body lost its normal selector action")
			}
			m, _ = update(m, actionCmd(t, cmd)())
			if backend.selections != 1 || m.snapshot.Groups[0].Now != "AUTO" {
				t.Fatal("reference card selection was not confirmed through the backend")
			}
		})
	}
	// An automatic strategy may contain references, which remain inspectable.
	m, backend := proxiesModel(t, 160, 40)
	m.snapshot.Groups[1].All = append(m.snapshot.Groups[1].All, "Japan")
	setProxyTestGroup(&m, "AUTO")
	m.focus = "group.1"
	m.layout()
	m, cmd := clickTarget(t, m, "proxies.reference.1.4")
	if cmd != nil || backend.selections != 0 || m.proxies.ActiveGroup != "Japan" {
		t.Fatalf("automatic reference action was unavailable or selected a node: expanded=%s selections=%d", m.proxies.ActiveGroup, backend.selections)
	}
}

func TestProxiesModesAndCollapseActionRemainReachableAcrossWidths(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{160, 80, 40} {
			t.Run(fmt.Sprint(language, "/", width), func(t *testing.T) {
				m, _ := proxiesModel(t, width, 40)
				m.locale = i18n.New(language)
				m.layout()
				for _, mode := range []string{"rule", "global", "direct"} {
					findTarget(t, m, "mode."+mode)
				}
				if width >= frame.SidebarMinWidth {
					findTarget(t, m, "proxies.collapse_all")
				}
				assertScreen(t, m, width, 40)
			})
		}
	}
}

func TestProxiesExpandedWideGroupHeaderAlignsNameSummaryAndType(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		rightOffset := 0
		for _, terminalWidth := range []int{frame.SidebarMinWidth, 160} {
			t.Run(fmt.Sprint(language, "/", terminalWidth), func(t *testing.T) {
				m, _ := proxiesModel(t, terminalWidth, 40)
				m.locale = i18n.New(language)
				m.snapshot.Groups[1].All = make([]string, 100)
				m.snapshot.Groups[1].All[0] = m.snapshot.Groups[1].Now
				width := dashboardBodyWidth(m.dashboardOptions())
				columns := m.proxyFrame().HeaderColumns()
				firstNodeX, firstTypeX := -1, -1
				for gi, g := range m.snapshot.Groups {
					setProxyTestGroup(&m, g.Name)
					header := m.proxyFrame().GroupHeader(gi, width, columns)
					line := ansi.Strip(header.Lines[0])
					typeX := proxyLabelColumn(t, line, g.Type)
					if rightOffset == 0 {
						rightOffset = width - typeX
					}
					if width-typeX != rightOffset {
						t.Fatalf("group type should stay %d cells from the right: %q", rightOffset, line)
					}
					firstTypeX = typeX
					// Align the observed choices, even when one resolves through a group.
					if gi < 2 {
						nodeX := proxyLabelColumn(t, line, g.Now)
						if nodeX >= typeX || nodeX < 2+ansi.StringWidth(g.Name) || gi == 1 && nodeX != firstNodeX {
							t.Fatalf("summary column changed with group tools or type length: %q", line)
						}
						firstNodeX = nodeX
					}
					count := fmt.Sprint(len(g.All))
					index := strings.LastIndex(line, count)
					if index < 0 || ansi.StringWidth(line[:index+len(count)]) != width-4 {
						t.Fatalf("group %s lost the fixed right-aligned count: %q", g.Name, line)
					}
				}
				m.layout()
				group, test := findTarget(t, m, "group.0"), findTarget(t, m, "proxies.test.0")
				if test.Anchor().Y != group.Y || test.X <= group.X+firstTypeX+columns.Type {
					t.Fatalf("test action should follow the group type: group=%+v test=%+v", group, test)
				}
				m, _ = click(m, test)
				defer m.proxies.StopTests()
				if !m.proxyFrame().GroupTesting("PROXY") || m.proxies.ActiveGroup != "PROXY" {
					t.Fatal("clicking the group test action did not test its group")
				}
			})
		}
	}
}

func TestProxiesExpandedNarrowGroupHeaderKeepsTypeBelowName(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, terminalWidth := range []int{32, 80, frame.SidebarMinWidth - 1} {
			t.Run(fmt.Sprint(language, "/", terminalWidth), func(t *testing.T) {
				m, _ := proxiesModel(t, terminalWidth, 24)
				m.locale = i18n.New(language)
				m.snapshot.Groups = append(m.snapshot.Groups, controller.Group{Name: "New", Type: strings.Repeat("X", 100)})
				columns := m.proxyFrame().HeaderColumns()
				width := dashboardBodyWidth(m.dashboardOptions())
				for gi, g := range m.snapshot.Groups {
					setProxyTestGroup(&m, g.Name)
					header := m.proxyFrame().GroupHeader(gi, width, columns)
					if len(header.Lines) != 2 {
						t.Fatalf("%s rendered %d rows, want two", g.Name, len(header.Lines))
					}
					assertRegions(t, header.Targets, width, len(header.Lines))
					second := ansi.Strip(header.Lines[1])
					if g.Name == "New" {
						if !strings.Contains(ansi.Strip(header.Lines[0]), g.Name) || !strings.HasPrefix(strings.TrimSpace(second), "XXX") {
							t.Fatalf("long unknown type obscured its group or lost its label: %q", header.Lines)
						}
						continue
					}
					if !strings.HasPrefix(strings.TrimSpace(second), g.Type+" ") {
						t.Fatalf("%s lost its complete English type in the second row: %q", g.Name, second)
					}
					first := ansi.Strip(header.Lines[0])
					if gi < 2 && (strings.Contains(first, g.Now) || !strings.Contains(second, g.Now) || strings.Contains(second, "✓")) {
						t.Fatalf("%s should show its current member only on the second row: %q / %q", g.Name, first, second)
					}
					count := fmt.Sprint(len(g.All))
					if terminalWidth >= 80 && len(g.All) > 0 {
						if !strings.Contains(first, "← "+g.Name) || !strings.HasSuffix(strings.TrimSpace(first), count) {
							t.Fatalf("back arrow, group and count should share the top row: %q", first)
						}
					} else if !strings.Contains(first, count) || !strings.HasSuffix(strings.TrimSpace(first), proxies.IconExpanded) {
						t.Fatalf("fallback heading lost its count or disclosure: %q", first)
					}
				}
			})
		}
	}
}

func TestProxiesWideDirectorySpacing(t *testing.T) {
	for _, tc := range []struct{ height, count, pitch int }{
		{16, 3, 1}, {16, 45, 1}, {17, 3, 2}, {17, 45, 2}, {24, 45, 2}, {35, 3, 2}, {35, 45, 2}, {36, 3, 3}, {36, 45, 3}, {45, 45, 3}, {160, 45, 3},
	} {
		t.Run(fmt.Sprintf("%d/%d", tc.height, tc.count), func(t *testing.T) {
			m, _ := proxiesModel(t, 177, tc.height)
			setProxyTestGroup(&m, "")
			m.snapshot.Groups = m.snapshot.Groups[:3]
			for i := 3; i < tc.count; i++ {
				m.snapshot.Groups = append(m.snapshot.Groups, controller.Group{Name: fmt.Sprintf("Extra %02d", i), Type: "Selector"})
			}
			m.layout()
			first, second := findTarget(t, m, "group.0"), findTarget(t, m, "group.1")
			if got := second.Y - first.Y; got != tc.pitch {
				t.Fatalf("group pitch = %d, want %d", got, tc.pitch)
			}
			x, y := second.X+2, second.Y
			m, _ = update(m, tea.MouseMotionMsg{X: x, Y: y})
			cells := themeViewCells(m)
			if tc.pitch == 3 {
				for _, edge := range []int{y - 1, y + 1} {
					if cell := cells.CellAt(x, edge); cell.Content != " " || cell.Style.Bg != cells.CellAt(x, y).Style.Bg {
						t.Fatalf("row %d did not share the heading background", edge)
					}
				}
			} else if tc.pitch == 2 {
				if cells.CellAt(x, y-1).Content != "▄" || cells.CellAt(x, y+1).Content != "▀" {
					t.Fatal("hover did not use the half rows around the second heading")
				}
			} else if cells.CellAt(x, y-1).Content != "P" || cells.CellAt(x, y+1).Content != "C" {
				t.Fatal("dense hover obscured a neighboring heading")
			}
			if got := findTarget(t, m, "group.1"); got.Y != y || got.H != 1 {
				t.Fatalf("hover changed the group hit area: %+v", got)
			}
		})
	}
}

func TestProxiesGroupSpacingPreservesCompactWhitespace(t *testing.T) {
	for _, test := range []struct {
		width, height, gap int
		expanded           string
	}{{200, 40, 0, ""}, {160, 40, 0, "PROXY"}, {100, 24, 0, ""}, {160, 23, 1, ""}, {120, 18, 1, "PROXY"}, {80, 40, 1, ""}, {40, 16, 0, ""}} {
		t.Run(fmt.Sprint(test.width, "/", test.height, "/", test.expanded), func(t *testing.T) {
			m, _ := proxiesModel(t, test.width, test.height)
			setProxyTestGroup(&m, test.expanded)
			body, hits := bodyText(m.proxyBlock(dashboardBodyWidth(m.dashboardOptions())))
			lines := strings.Split(ansi.Strip(body), "\n")
			groups := m.proxyFrame().VisibleGroups()
			for index := 1; index < len(groups); index++ {
				previous, next := groups[index-1], groups[index]
				end, start := 0, len(lines)
				for _, hit := range hits {
					if hit.ID == fmt.Sprintf("group.%d", previous) || strings.HasPrefix(hit.ID, fmt.Sprintf("node.%d.", previous)) || strings.HasPrefix(hit.ID, fmt.Sprintf("proxies.reference.%d.", previous)) {
						end = max(end, hit.Y+hit.H)
					}
					if hit.ID == fmt.Sprintf("group.%d", next) {
						start = min(start, hit.Y)
					}
				}
				gap := test.gap
				if start-end != gap {
					t.Fatalf("groups %d/%d have the wrong external gap: end=%d start=%d want=%d", previous, next, end, start, gap)
				}
				for y := end; y < start; y++ {
					if strings.TrimSpace(lines[y]) != "" {
						t.Fatalf("group whitespace contains content at row %d", y)
					}
					for _, hit := range hits {
						if hit.Y <= y && hit.Y+hit.H > y && proxies.GroupActionPrefix(hit.ID) == "" {
							t.Fatalf("group whitespace activates a control: %+v", hit)
						}
					}
				}
			}
		})
	}
}

func TestProxiesExpandedGroupKeepsSortingInHeader(t *testing.T) {
	for _, test := range []struct{ width, height int }{{200, 40}, {160, 24}, {100, 24}, {160, 23}, {120, 18}, {80, 40}, {40, 16}} {
		t.Run(fmt.Sprint(test.width, "/", test.height), func(t *testing.T) {
			m, _ := proxiesModel(t, test.width, test.height)
			bodyWidth := dashboardBodyWidth(m.dashboardOptions())
			body := proxyTestGrid(t, &m, bodyWidth)
			if len(body.Targets) == 0 || body.Targets[0].Y != 0 || hasAction(body.Targets, "proxies.sort.0") {
				t.Fatalf("expanded group retained rows before its cards: %+v", body.Targets)
			}
			full, hits := bodyText(m.proxyBlock(bodyWidth))
			lines := strings.Split(ansi.Strip(full), "\n")
			groupY, firstNodeY := len(lines), len(lines)
			for _, hit := range hits {
				if hit.ID == "group.0" {
					groupY = min(groupY, hit.Y)
				}
				if strings.HasPrefix(hit.ID, "node.0.") {
					firstNodeY = min(firstNodeY, hit.Y)
				}
			}
			headerEnd := groupY + len(m.proxyFrame().GroupHeader(0, bodyWidth, m.proxyFrame().HeaderColumns()).Lines)
			if test.height >= 36 && test.width >= frame.SidebarMinWidth {
				headerEnd += 2 // Both padding rows belong to the group.
			} else if test.height >= 17 && test.height <= 35 {
				headerEnd++ // One empty row before the grid.
			}
			if firstNodeY != headerEnd {
				t.Fatalf("first card starts at row %d, want %d", firstNodeY, headerEnd)
			}
			if !hasAction(m.proxyFrame().GroupHeader(0, bodyWidth, m.proxyFrame().HeaderColumns()).Targets, "proxies.sort.0") {
				t.Fatal("expanded group did not offer sorting in default order")
			}
			moveProxyFrame(&m, func(frame *proxies.Frame) { frame.Sort("delay") })
			header := m.proxyFrame().GroupHeader(0, bodyWidth, m.proxyFrame().HeaderColumns())
			if !hasAction(header.Targets, "proxies.sort.0") || !hasAction(header.Targets, "proxies.test.0") {
				t.Fatalf("nondefault sorting lost its header control: %+v", header.Targets)
			}
			assertRegions(t, header.Targets, bodyWidth, len(header.Lines))
			for i, hit := range header.Targets {
				for _, other := range header.Targets[i+1:] {
					if layout.Overlap(hit, other) {
						t.Fatalf("header controls overlap: %+v / %+v", hit, other)
					}
				}
			}
			m.layout()
			m, _ = clickTarget(t, m, "proxies.sort.0")
			if m.menu.IsOpen() || m.proxyFrame().SortOrder("PROXY") != "default" || m.proxies.ActiveGroup != "PROXY" {
				t.Fatal("header sorting control did not cycle directly to default order in the expanded group")
			}
		})
	}
}

func TestProxiesReferenceSummaryShowsFinalNode(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	setProxyTestGroup(&m, "YouTube")
	frame := m.proxyFrame()
	title := func() string { return ansi.Strip(frame.GroupHeader(3, 120, frame.HeaderColumns()).Lines[0]) }
	if line := title(); !strings.Contains(line, "PROXY") || strings.Contains(line, "→") {
		t.Fatalf("idle header must show the direct choice only: %q", line)
	}
	frame.Hover = "group.3"
	if line := title(); !strings.Contains(line, "PROXY → AUTO → HK 02") {
		t.Fatalf("hover lost part of the route: %q", line)
	}
	card := ansi.Strip(strings.Join(m.proxyFrame().Node(3, 0, 60).Lines, "\n"))
	if !strings.Contains(card, "Selector · HK 02") {
		t.Fatalf("reference card lost its group type or selected leaf: %q", card)
	}
}

func TestProxiesCanceledStatusExpiresWithoutAffectingNewWork(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestGroup() })
	expiry := commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestGroup() })
	progress := m.proxies.Latency.Groups["PROXY"]
	if expiry == nil || !progress.Canceled || progress.Testing {
		t.Fatalf("finished test did not expose a transient result: %+v", progress)
	}
	fraction := fmt.Sprintf("%d/%d", progress.Completed, progress.Total)
	body, _ := bodyText(m.proxyBlock(dashboardBodyWidth(m.dashboardOptions())))
	if !strings.Contains(ansi.Strip(body), fraction) {
		t.Fatal("transient test result was not visible in its group")
	}
	m, _ = update(m, proxies.TestCanceledExpired{Group: "PROXY", ID: progress.ID - 1})
	if !m.proxies.Latency.Groups["PROXY"].Canceled {
		t.Fatal("stale expiry cleared a newer result")
	}
	m, _ = update(m, proxies.TestCanceledExpired{Group: "PROXY", ID: progress.ID})
	body, _ = bodyText(m.proxyBlock(dashboardBodyWidth(m.dashboardOptions())))
	if m.proxies.Latency.Groups["PROXY"].Canceled || strings.Contains(ansi.Strip(body), fraction) {
		t.Fatal("expired test status remained visible")
	}
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestGroup() })
	m, _ = update(m, proxies.TestCanceledExpired{Group: "PROXY", ID: progress.ID})
	if !m.proxyFrame().GroupTesting("PROXY") {
		t.Fatal("old expiry canceled a newly started test")
	}
	m.proxies.StopTests()
	if m.proxies.Latency.Groups["PROXY"].Canceled {
		t.Fatal("system cancellation exposed a stale result")
	}
}

func TestProxiesVisibleRangeCountsSplitAndPartiallyVisibleCards(t *testing.T) {
	hits := []layout.Region{
		{ID: "group.0", Y: 0, W: 80, H: 1},
		{ID: "node.0.4", Y: 2, W: 36, H: 1},
		{ID: "proxies.reference.0.4", X: 26, Y: 3, W: 10, H: 1},
		{ID: "node.0.4", Y: 3, W: 26, H: 1},
		{ID: "node.0.7", X: 37, Y: 2, W: 36, H: 2},
		{ID: "node.0.9", Y: 5, W: 36, H: 2},
		{ID: "node.0.12", X: 37, Y: 5, W: 36, H: 2},
		{ID: "node.0.16", Y: 8, W: 36, H: 2},
	}
	for _, language := range []string{i18n.English, i18n.Chinese} {
		locale := i18n.New(language)
		for _, test := range []struct {
			name           string
			scroll, height int
			want           string
		}{
			{"first row", 2, 2, "1–2 / 5"},
			{"split second line", 3, 1, "1–2 / 5"},
			{"between cards", 4, 1, ""},
			{"partial first and last rows", 6, 3, "3–5 / 5"},
			{"last second line", 9, 1, "5–5 / 5"},
			{"after last card", 10, 2, ""},
		} {
			t.Run(language+"/"+test.name, func(t *testing.T) {
				want := test.want
				if want != "" {
					want = locale.T("proxies.range.group", want)
				}
				if got := proxies.VisibleRange(locale, hits, test.scroll, test.height, 80); got != want {
					t.Fatalf("visible card range: got %q, want %q", got, want)
				}
			})
		}
		filtered := []layout.Region{hits[0], hits[4], hits[7]}
		if got := proxies.VisibleRange(locale, filtered, 0, 10, 80); got != "" {
			t.Fatalf("all filtered members fit but range is visible: %q", got)
		}
		multi := append(filtered, layout.Region{ID: "node.1.0", Y: 12, W: 36, H: 2})
		if got := proxies.VisibleRange(locale, multi, 8, 5, 80); got != locale.T("proxies.range.expanded", 2, "2–3 / 3") {
			t.Fatalf("missing scope for multiple expanded groups: %q", got)
		}
		if got := proxies.VisibleRange(locale, multi, 8, 5, 10); got != "2–3 / 3" {
			t.Fatalf("short range lost the numbers: %q", got)
		}
	}
}

func TestProxiesVisibleRangeFooterStaysAboveKeyHints(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {80, 24}, {40, 16}, {24, 12}, {20, 7}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m, _ := proxiesModel(t, size[0], size[1])
			o := m.dashboardOptions()
			if !o.BodyRange {
				t.Fatal("ready expanded group omitted its range footer")
			}
			o.Body.Lines = strings.Split(strings.Repeat("candidate\n", 30), "\n")
			o.Body.Targets = nil
			for i := 0; i < 15; i++ {
				o.Body.Targets = append(o.Body.Targets, layout.Region{ID: fmt.Sprintf("node.0.%d", i), Y: 2 * i, W: 8, H: 2})
			}
			view, targets, _ := renderDashboard(o)
			assertCanvas(t, view, size[0], size[1])
			geometry := dashboardGeometry(o)
			footerY := geometry.Y + geometry.Height
			if footerY < dashboardContentBottom(o) {
				label := proxies.VisibleRange(o.Locale, o.Body.Targets, 0, geometry.Height, geometry.Width)
				if label != "" && !strings.Contains(ansi.Strip(strings.Split(view, "\n")[footerY]), label) {
					t.Fatalf("footer row %d did not show its visible range %q", footerY, label)
				}
				for _, hit := range targets {
					if strings.HasPrefix(hit.ID, "node.") && hit.Y+hit.H > footerY {
						t.Fatalf("node target overlaps the range footer: %+v", hit)
					}
				}
			}
			setProxyTestGroup(&m, "")
			if m.dashboardOptions().BodyRange {
				t.Fatal("collapsed directory retained the group range footer")
			}
			setProxyTestGroup(&m, "PROXY")
			m.snapshot.Service.Active = false
			if m.dashboardOptions().BodyRange {
				t.Fatal("unavailable group retained the range footer")
			}
		})
	}
}

func TestProxiesDelaySortSeparatesManualSamplesFromCoreHistory(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	setProxyTestMeasurement(t, &m, "PROXY", "US 01", controller.ProxyDelay{State: "success", Delay: 4000})
	moveProxyFrame(&m, func(frame *proxies.Frame) { frame.Sort("delay") })
	if names := m.proxies.Order["PROXY"]; len(names) == 0 || names[0] != "US 01" {
		t.Fatalf("manual sample mixed with unlike history: %v", names)
	}
}

func TestProxiesDelaySortFreezesUntilExplicitResort(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	moveProxyFrame(&m, func(frame *proxies.Frame) { frame.Sort("delay") })
	before := m.proxyFrame().Members(m.snapshot.Groups[0])
	setProxyTestMeasurement(t, &m, "PROXY", "US 01", controller.ProxyDelay{State: "success", Delay: 1})
	if after := m.proxyFrame().Members(m.snapshot.Groups[0]); !reflect.DeepEqual(after, before) {
		t.Fatal("incoming delay sample reordered the focused list")
	}
	moveProxyFrame(&m, func(frame *proxies.Frame) { frame.Sort("delay") })
	indices := m.proxyFrame().Members(m.snapshot.Groups[0])
	if m.snapshot.Groups[0].All[indices[0]] != "US 01" {
		t.Fatal("explicit resort did not use the new observation")
	}
}

func TestProxiesReferencedGroupHistoryDoesNotSurviveRouteChanges(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	observed := time.Now().Add(-time.Minute)
	auto := m.snapshot.Proxies["AUTO"]
	auto.DelayByURL = map[string]controller.ProxyURLHistory{controller.DefaultProxyDelayURL: {History: []controller.ProxyHistory{{Time: observed, Delay: 40}}}}
	m.snapshot.Proxies["AUTO"] = auto
	setProxyTestMeasurement(t, &m, "PROXY", "AUTO", controller.ProxyDelay{State: "success", Delay: 40, Time: observed, URL: controller.DefaultProxyDelayURL})
	if result := m.proxyFrame().Delay("PROXY", "AUTO").Result; result.State != "success" || result.Delay != 40 {
		t.Fatal("current path-bound group observation was unavailable")
	}
	m.snapshot.Groups[1].Now = "HK 01"
	auto.Now = "HK 01"
	m.snapshot.Proxies["AUTO"] = auto
	prepareProxyTestDirectory(&m)
	if result := m.proxyFrame().Delay("PROXY", "AUTO").Result; result.State != "" {
		t.Fatalf("old core group history described a newly selected route: %+v", result)
	}
	if label, _, _ := m.proxyFrame().DelayLabel("PROXY", "AUTO"); label != widget.IconTest {
		t.Fatalf("changed group route did not become untested: %q", label)
	}
	if leaf := m.proxyFrame().Delay("PROXY", "HK 01").Result; leaf.State != "success" || leaf.Delay != 42 {
		t.Fatalf("leaf history was lost along with unattributed group history: %+v", leaf)
	}
	// A newly opened session also lacks a path identity for core group history.
	if result := m.proxyFrame().Delay("GLOBAL", "AUTO").Result; result.State != "" {
		t.Fatalf("unbound core group history became a session measurement: %+v", result)
	}
}

func TestProxiesSortShortcutCyclesAndKeepsFocusedMember(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	m.focus = "node.0.1"
	m.rememberPageView()
	for _, order := range []string{"name", "delay", "default"} {
		m, _ = update(m, key("s"))
		_, _, node, ok := m.proxyFrame().AtFocus()
		if m.menu.IsOpen() || m.proxyFrame().SortOrder("PROXY") != order || !ok || node != "HK 01" || !hasAction(m.targets, m.focus) {
			t.Fatalf("shortcut did not apply %s and keep HK 01 focused: sort=%s focus=%s node=%s", order, m.proxyFrame().SortOrder("PROXY"), m.focus, node)
		}
	}
}

func TestProxiesSortShortcutKeepsFoldedGroupAcrossResize(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	setProxyTestGroup(&m, "")
	m.focus = "group.1"
	m.layout()
	m, _ = update(m, key("s"))
	for _, width := range []int{160, 80, 40, 160} {
		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 32})
		if m.menu.IsOpen() || m.proxyFrame().SortOrder("AUTO") != "name" || m.proxyFrame().SortOrder("PROXY") != "default" ||
			m.focus != "group.1" || m.proxyFrame().ExpandedGroup("AUTO") || !hasAction(m.targets, m.focus) {
			t.Fatalf("sorting a folded group at %d changed its context: sorts=%+v focus=%s", width, m.proxies.Sorts, m.focus)
		}
	}
}

func TestProxiesCyclingSortKeepsItsButtonAndScroll(t *testing.T) {
	for _, width := range []int{160, 80, 32} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, _ := proxiesModel(t, width, 24)
			// Keep this location scrollable when compact browsing fits two columns.
			for i := range 30 {
				m.snapshot.Groups[1].All = append(m.snapshot.Groups[1].All, fmt.Sprintf("sort-fixture-%02d", i))
			}
			setProxyTestGroup(&m, "AUTO")
			m.focus = "group.1"
			moveProxyFrame(&m, func(frame *proxies.Frame) { frame.Sort("delay") })
			// Put the whole group heading at the viewport top. A fixed group
			// label can change the maximum scroll, so a guessed offset can hide it.
			_, hits := bodyText(m.proxyBlock(dashboardBodyWidth(m.dashboardOptions())))
			for _, hit := range hits {
				if hit.ID == "group.1" {
					m.scroll = hit.Y
					break
				}
			}
			m.rememberPageView()
			m.layout()
			before := m.scroll
			if (before == 0) != (width == 80) {
				t.Fatal("only the merged heading should already start at the top")
			}
			m, _ = clickTarget(t, m, "proxies.sort.1")
			if m.menu.IsOpen() || m.proxyFrame().SortOrder("AUTO") != "default" || m.proxies.ActiveGroup != "AUTO" || m.focus != "proxies.sort.1" || m.scroll != before {
				t.Fatalf("default sorting lost its group control: sort=%s expanded=%s focus=%s scroll=%d want=%d", m.proxyFrame().SortOrder("AUTO"), m.proxies.ActiveGroup, m.focus, m.scroll, before)
			}
			m, _ = update(m, special(tea.KeyEnter))
			if m.menu.IsOpen() || m.proxyFrame().SortOrder("AUTO") != "name" || m.focus != "proxies.sort.1" || m.scroll != before ||
				!hasAction(m.targets, m.focus) || !hasAction(m.targets, "group.1") {
				t.Fatalf("Enter did not keep the sorting control in place: sort=%s focus=%s scroll=%d want=%d", m.proxyFrame().SortOrder("AUTO"), m.focus, m.scroll, before)
			}
		})
	}
}

func TestProxiesGroupDelayCompletionKeepsFocusAndSelection(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	m.focus = "node.0.1"
	if cmd := commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestGroup() }); cmd == nil || !m.proxyFrame().GroupTesting("PROXY") {
		t.Fatal("group did not start")
	}
	group := m.proxies.Latency.Groups["PROXY"]
	targets := m.proxies.Latency.Directory.Group("PROXY")
	if group.Total != 7 || len(targets) != 7 {
		t.Fatalf("unexpected group total: %+v", group)
	}
	for i, target := range targets {
		event := proxyTestResult(t, &m, target.Group, target.Name, group.ID, 44)
		event.Total, event.Completed, event.Done = group.Total, i+1, i == len(targets)-1
		commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.ApplyDelayUpdates([]app.ProxyDelayRunUpdate{event}) })
	}
	if m.proxyFrame().GroupTesting("PROXY") || m.focus != "node.0.1" || m.snapshot.Groups[0].Now != "AUTO" {
		t.Fatal("latency completion moved focus or changed selection")
	}
	if label, _, _ := m.proxyFrame().DelayLabel("PROXY", "DIRECT"); label != "44" {
		t.Fatalf("group test left DIRECT with delay %q", label)
	}
}

func TestProxiesCanceledOrChangedTestsCannotPublishLateResults(t *testing.T) {
	for _, action := range []string{"cancel", "page", "configuration", "core", "path", "member"} {
		t.Run(action, func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 40)
			commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestGroup() })
			id := m.proxies.Latency.Groups["PROXY"].ID
			event := proxyTestResult(t, &m, "PROXY", "AUTO", id, 777)
			switch action {
			case "cancel":
				commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestGroup() })
			case "page":
				m.navigate("profiles")
			case "configuration":
				m.snapshot.Generation = "new-generation"
			case "core":
				m.snapshot.Service.PID++
			case "path":
				m.snapshot.Groups[1].Now = "HK 01"
			case "member":
				m.snapshot.Groups[0].All = m.snapshot.Groups[0].All[1:]
			}
			prepareProxyTestDirectory(&m)
			commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.ApplyDelayUpdates([]app.ProxyDelayRunUpdate{event}) })
			if m.proxyFrame().Delay("PROXY", "AUTO").Result.Delay == 777 {
				t.Fatal("late test result reached an obsolete route")
			}
			m.proxies.StopTests()
		})
	}
}

func TestProxiesUntestableRoutesAndHistoricalFailuresStayHonest(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	for _, node := range []string{"REJECT", "BALANCE", "CHAIN", "EMPTY", "missing"} {
		if m.proxyFrame().Testable("PROXY", node) {
			t.Fatalf("untestable route %q was enabled", node)
		}
	}
	m.snapshot.Groups[1].All = append(m.snapshot.Groups[1].All, "DIRECT")
	m.snapshot.Groups[1].Now = "DIRECT"
	prepareProxyTestDirectory(&m)
	if !m.proxyFrame().Testable("PROXY", "AUTO") {
		t.Fatal("a group pointing to its DIRECT member was not testable")
	}
	m.snapshot.Groups[1].Now = "AUTO"
	prepareProxyTestDirectory(&m)
	if m.proxyFrame().Testable("PROXY", "AUTO") {
		t.Fatal("a cyclic route was testable")
	}
	m.snapshot.Groups[1].Now = "US 01"
	prepareProxyTestDirectory(&m)
	if m.proxyFrame().Testable("PROXY", "AUTO") {
		t.Fatal("a selector's nonmember current route was testable")
	}
	p := m.snapshot.Proxies["HK 01"]
	p.DelayByURL = map[string]controller.ProxyURLHistory{controller.DefaultProxyDelayURL: {History: []controller.ProxyHistory{{Time: time.Now(), Delay: 0}}}}
	m.snapshot.Proxies["HK 01"] = p
	if state := m.proxyFrame().Delay("PROXY", "HK 01").Result.State; state != "failed" {
		t.Fatalf("history without failure cause was classified as %s", state)
	}
	setProxyTestGroup(&m, "EMPTY")
	m.focus = "group.7"
	if cmd := commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestGroup() }); cmd != nil || len(m.proxies.Latency.Runs) != 0 {
		t.Fatal("an empty test group retained work or its cancellation context")
	}
	body, _ := bodyText(m.proxyBlock(dashboardBodyWidth(m.dashboardOptions())))
	if strings.Contains(ansi.Strip(body), "0/0") {
		t.Fatal("an untestable group retained an idle progress status")
	}
}

func TestProxiesGeometryAtDesktopAndNarrowSizes(t *testing.T) {
	for _, size := range [][2]int{{240, 45}, {200, 40}, {160, 40}, {120, 30}, {100, 24}, {80, 24}, {60, 20}, {40, 16}, {24, 12}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m, _ := proxiesModel(t, size[0], size[1])
			for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI, colorprofile.ASCII} {
				m.noColor, m.colorProfile = false, profile
				view := m.View().Content
				assertCanvas(t, view, size[0], size[1])
				if profile == colorprofile.ASCII && strings.Contains(view, "\x1b") {
					t.Fatal("uncolored terminal retained control sequences")
				}
			}
			width := dashboardBodyWidth(m.dashboardOptions())
			if size[0] >= 160 && width <= 112 {
				t.Fatalf("wide proxy content retained the 112-cell cap: terminal=%d body=%d", size[0], width)
			}
			body, hits := bodyText(m.proxyBlock(width))
			lines := strings.Split(body, "\n")
			columns := make(map[int]bool)
			seen := make(map[string]bool)
			for i, line := range lines {
				if got := ansi.StringWidth(line); got > width {
					t.Fatalf("body line %d exceeds %d cells: %d", i, width, got)
				}
			}
			for i, hit := range hits {
				if strings.HasPrefix(hit.ID, "node.0.") && !seen[hit.ID] {
					columns[hit.X] = true
					seen[hit.ID] = true
				}
				if hit.X < 0 || hit.Y < 0 || hit.W <= 0 || hit.H <= 0 || hit.X+hit.W > width || hit.Y+hit.H > len(lines) {
					t.Fatalf("invalid hit geometry: %+v width=%d rows=%d", hit, width, len(lines))
				}
				for _, other := range hits[i+1:] {
					if hit.X < other.X+other.W && other.X < hit.X+hit.W && hit.Y < other.Y+other.H && other.Y < hit.Y+hit.H {
						t.Fatalf("overlapping hit regions: %+v / %+v", hit, other)
					}
				}
			}
			if len(columns) != min(len(m.snapshot.Groups[0].All), m.proxyFrame().Grid(width).Columns) {
				t.Fatalf("rendered columns diverged from navigation: got %d, want %d", len(columns), m.proxyFrame().Grid(width).Columns)
			}
			if size[0] < frame.SidebarMinWidth {
				if groups := m.proxyFrame().VisibleGroups(); len(groups) != 1 || m.snapshot.Groups[groups[0]].Name != "PROXY" {
					t.Fatal("narrow member view mixed in the directory")
				}
			}
		})
	}
}
