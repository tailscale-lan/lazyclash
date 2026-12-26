package tui

import (
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
)

func TestProxiesSearchFiltersNamesAndTypesWithoutChangingExpansion(t *testing.T) {
	m, backend := proxiesModel(t, 160, 40)
	setProxyTestGroup(&m, "")
	before := maps.Clone(m.proxies.Expanded)
	m, _ = update(m, key("/"))
	if !m.proxies.Editing || m.focus != "proxies.search" || !hasAction(m.targets, "proxies.search") {
		t.Fatal("search shortcut did not focus the shared input")
	}
	m, _ = update(m, paste("hk 02"))
	if m.proxies.Search.Value() != "hk 02" || !hasAction(m.contentTargets(), "node.0.2") ||
		hasAction(m.contentTargets(), "node.0.1") || hasAction(m.contentTargets(), "node.0.0") {
		t.Fatalf("case-insensitive search did not filter members: query=%q targets=%+v", m.proxies.Search.Value(), m.contentTargets())
	}
	if !reflect.DeepEqual(before, m.proxies.Expanded) || backend.selections != 0 {
		t.Fatal("filtering changed saved expansion or selected a node")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.proxies.Editing || !hasAction(m.targets, "proxies.search") {
		t.Fatal("nonempty search should remain visible after leaving editing")
	}
	m.proxyActivate("proxies.clear")
	m, _ = update(m, special(tea.KeyEscape))
	if m.proxies.Editing || m.proxyFrame().Query() != "" || !reflect.DeepEqual(before, m.proxies.Expanded) {
		t.Fatal("clearing search did not restore the collapsed directory")
	}
	m.proxies.Search.SetValue("selector")
	if got := m.proxyFrame().Members(m.snapshot.Groups[0]); len(got) != len(m.snapshot.Groups[0].All) {
		t.Fatalf("matching group type did not retain its members: %v", got)
	}
	m.proxies.Search.SetValue("vless")
	if got := m.proxyFrame().Members(m.snapshot.Groups[0]); !reflect.DeepEqual(got, []int{3}) {
		t.Fatalf("protocol type filter returned unrelated members: %v", got)
	}
}

func TestProxiesSearchOwnsTypingAndShowsNoMatches(t *testing.T) {
	m, backend := proxiesModel(t, 80, 24)
	m, _ = update(m, key("/"), key("?"))
	if m.proxyFrame().Query() != "?" || m.tooltip.open != "" {
		t.Fatal("the search editor must own the typed question mark")
	}
	for _, value := range []string{"q", "1", "s", "t", "T", "i"} {
		m, _ = update(m, key(value))
	}
	if m.page != "proxies" || m.quitting || m.menu.IsOpen() || m.wizard.Open || m.probeSpinnerVisible() || backend.selections != 0 {
		t.Fatal("search input leaked through to page or service shortcuts")
	}
	if m.proxies.Search.Value() != "?q1stTi" || !strings.Contains(ansi.Strip(m.screen), m.tr("proxies.search_no_members_match")) {
		t.Fatalf("search text or no-match state missing: query=%q screen=%s", m.proxies.Search.Value(), ansi.Strip(m.screen))
	}
	if cursor := m.inputCursor(); cursor == nil {
		t.Fatal("visible search input lost its terminal cursor")
	}
	m.browsePage("rules")
	if m.proxies.Editing || m.proxies.Search.Focused() {
		t.Fatal("switching pages left the proxy search editor active")
	}
}

func TestProxiesSearchPreservesOriginalMemberIDsAndUnicode(t *testing.T) {
	m, _ := proxiesModel(t, 80, 24)
	m.snapshot.Groups[0].All = []string{"东京 01", "香港 02", "香港 03"}
	m.snapshot.Groups[0].Now = "香港 03"
	m.proxies.Search.SetValue("香港")
	if got := m.proxyFrame().Members(m.snapshot.Groups[0]); !reflect.DeepEqual(got, []int{1, 2}) {
		t.Fatalf("filtered member IDs were renumbered: %v", got)
	}
	moveProxyFrame(&m, func(frame *proxies.Frame) { frame.FocusGroupMember(0) })
	assertFocus(t, m, "node.0.2")
	m.proxies.Search.SetValue("东京")
	moveProxyFrame(&m, func(frame *proxies.Frame) { frame.FocusGroupMember(0) })
	assertFocus(t, m, "node.0.0")
}

func TestProxiesEnteringGroupRevealsCurrentNodeWithoutSelecting(t *testing.T) {
	for _, width := range []int{80, 160} {
		for _, entry := range []string{"activate", "open", "reference"} {
			t.Run(fmt.Sprintf("%d/%s", width, entry), func(t *testing.T) {
				m, backend := proxiesModel(t, width, 24)
				group := &m.snapshot.Groups[0]
				group.All = nil
				for i := range 40 {
					group.All = append(group.All, fmt.Sprintf("node-%02d", i))
				}
				group.Now = group.All[38]
				setProxyTestGroup(&m, "")
				m.focus = "group.0"
				m.layout()
				heading := findTarget(t, m, "group.0")
				switch entry {
				case "activate":
					m, _ = update(m, special(tea.KeyEnter))
				case "open":
					m, _ = update(m, key("o"))
				case "reference":
					moveProxyFrame(&m, func(frame *proxies.Frame) { frame.BrowseReference(group.Name) })
				}
				m.layout()
				if width == 160 && entry != "reference" {
					if m.focus != heading.ID || m.scroll != 0 || findTarget(t, m, heading.ID).Y != heading.Y ||
						!hasAction(m.targets, "node.0.0") || backend.selections != 0 {
						t.Fatalf("opening moved the inline group to its selected node: focus=%s scroll=%d selections=%d", m.focus, m.scroll, backend.selections)
					}
					return
				}
				if m.focus != "node.0.38" || m.scroll == 0 || !hasAction(m.targets, m.focus) || backend.selections != 0 || m.busy {
					t.Fatalf("group entry did not reveal current node without selecting: focus=%s scroll=%d selections=%d", m.focus, m.scroll, backend.selections)
				}
			})
		}
	}
}

func TestProxiesStickyGroupKeepsHeadingAndControlsWhileScrolling(t *testing.T) {
	for _, height := range []int{24, 36} {
		t.Run(fmt.Sprint(height), func(t *testing.T) {
			m, _ := proxiesModel(t, 160, height)
			for gi := range 2 {
				group := &m.snapshot.Groups[gi]
				for i := range 80 {
					group.All = append(group.All, fmt.Sprintf("member-%d-%02d", gi, i))
				}
				moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup(group.Name) })
			}
			m.focus = "node.0.1"
			setProxyTestProgress(&m, "PROXY", 3, 6, true, false)
			g := dashboardGeometry(m.dashboardOptions())
			hits := m.contentTargets()
			headingRow := func(y int) string {
				return ansi.Cut(strings.Split(m.screen, "\n")[y], g.X, g.X+g.Width)
			}
			headingEqual := func(got, want string) bool {
				return got == want || ansi.Strip(got) == ansi.Strip(want)
			}
			for _, gi := range []int{0, 1, 0} {
				id := fmt.Sprintf("group.%d", gi)
				sortID := fmt.Sprintf("proxies.sort.%d", gi)
				testID := fmt.Sprintf("proxies.test.%d", gi)
				heading := listSearchTarget(t, hits, id)
				m.scroll = heading.Y
				m.layout()
				sort := findTarget(t, m, sortID)
				test := findTarget(t, m, testID)
				inline := findTarget(t, m, id)
				want := headingRow(sort.Y)
				m.scroll = heading.Y + 1
				m.layout()
				if got := findTarget(t, m, sortID); got.Y != sort.Y || !headingEqual(headingRow(got.Y), want) {
					t.Fatalf("group %d did not stick as soon as its top scrolled away", gi)
				}
				offset := listSearchTarget(t, hits, fmt.Sprintf("node.%d.16", gi)).Y
				m.scroll = offset
				m.layout()
				if m.scroll != offset || m.focus != "node.0.1" {
					t.Fatalf("scroll to group %d moved the viewport or focus: offset=%d focus=%s", gi, m.scroll, m.focus)
				}
				pinned := findTarget(t, m, sortID)
				if got := headingRow(pinned.Y); !headingEqual(got, want) {
					t.Fatalf("pinned group %d header differs from its inline row:\n got %s\nwant %s", gi, got, want)
				}
				group := findTarget(t, m, id)
				delay := findTarget(t, m, testID)
				if gi == 1 && tooltipAnchor(m.tooltip.anchors, testID) != delay {
					t.Fatalf("idle tooltip lost its pinned anchor: %+v", delay)
				}
				// Only the icon row sticks. Inline padding must not cover the grid.
				sort.H, sort.TitleRow = 1, 0
				test.H, test.TitleRow = 1, 0
				if pinned != sort || delay != test || group != inline {
					t.Fatalf("pinned group controls lost their columns: group=%+v sort=%+v test=%+v", group, pinned, delay)
				}
				for _, hit := range m.targets {
					if strings.HasPrefix(hit.ID, "node.") && hit.Y < group.Y+group.H {
						t.Fatalf("node target overlaps the pinned heading: %+v above %+v", hit, pinned)
					}
				}
				if gi == 1 && hasAction(m.targets, "group.0") {
					t.Fatal("scrolling into the second group left the first header pinned")
				}
			}
			second := listSearchTarget(t, hits, "group.1")
			m.scroll = second.Y - 1
			m.layout()
			if hasAction(m.targets, "proxies.sort.0") || findTarget(t, m, "group.1").Y != g.Y+1 {
				t.Fatal("first group controls remained over the incoming second heading")
			}
			focusControl(&m, "group.0")
			if got := findTarget(t, m, m.focus); got.H != listSearchTarget(t, hits, m.focus).H {
				t.Fatal("keyboard focus stayed on the outgoing heading's padding")
			}
		})
	}
}

func TestProxiesStickyGroupActionsUsePinnedPosition(t *testing.T) {
	m := proxyHoverModel(t, 100)
	m.focus = "node.0.1"
	m.scroll = listSearchTarget(t, m.contentTargets(), "node.0.36").Y
	m.layout()
	sort := findTarget(t, m, "proxies.sort.0")
	offset := m.scroll
	m, _ = click(m, sort)
	current := findTarget(t, m, sort.ID)
	if m.menu.IsOpen() || m.proxyFrame().SortOrder("PROXY") != "name" || m.focus != sort.ID || m.scroll != offset ||
		current.X != sort.X || current.Y != sort.Y || current.W != sort.W {
		t.Fatalf("sorting changed the pinned position: button=%+v want=%+v offset=%d want=%d", current, sort, m.scroll, offset)
	}
	m, _ = clickTarget(t, m, "group.0")
	if m.proxyFrame().ExpandedGroup("PROXY") || hasAction(m.targets, "node.0.0") || !hasAction(m.targets, "group.0") {
		t.Fatal("clicking the pinned heading did not fold the group and restore its inline heading")
	}
}

func TestProxiesUpRevealsWholeCardBelowStickyGroup(t *testing.T) {
	m := proxyHoverModel(t, 100)
	want := listSearchTarget(t, m.contentTargets(), "node.0.36")
	m.focus, m.scroll = "node.0.40", want.Y
	m.layout()
	m, _ = update(m, special(tea.KeyUp))
	hit := findTarget(t, m, want.ID)
	heading := findTarget(t, m, "group.0")
	if m.focus != want.ID || hit.Y < heading.Y+heading.H || hit.H != want.H {
		t.Fatalf("up did not reveal the focused card below the pinned heading: focus=%s card=%+v heading=%+v", m.focus, hit, heading)
	}
}

func TestProxiesStickyGroupClampsAfterContentShrinks(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	m.snapshot.Groups = []controller.Group{
		{Name: "first", Type: "Selector", All: []string{"one"}, Now: "one"},
		{Name: "second", Type: "Selector", All: []string{"two"}, Now: "two"},
	}
	setProxyTestGroup(&m, "first")
	moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup("second") })
	m.scroll = 100000
	o := m.dashboardOptions()
	m.populatePageBody(&o)
	if len(o.Body.Lines) > dashboardGeometry(o).Height {
		t.Fatal("fixture should fit after the group contents shrink")
	}
	m.layout()
	plain := ansi.Strip(m.screen)
	if m.scroll != 0 || strings.Count(plain, "first") != 1 || strings.Count(plain, "second") != 1 {
		t.Fatal("a stale offset hid or duplicated a header after the shortened body fit")
	}
}

func TestProxiesNarrowMemberHeadingStaysClickableWhileScrolling(t *testing.T) {
	for _, width := range []int{40, 80, 96} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m := proxyHoverModel(t, 48)
			m.width, m.height = width, 16
			setProxyTestGroup(&m, "")
			m.layout()
			m, _ = clickTarget(t, m, "group.0")
			title := findTarget(t, m, "group.0")
			for _, start := range []int{0, 1, 2, 7, 12} {
				m.scroll = start
				m.layout()
				plain := ansi.Strip(m.screen)
				hit := findTarget(t, m, "group.0")
				if hit.Y != title.Y || strings.Count(plain, "PROXY") != 1 ||
					!strings.Contains(strings.Split(plain, "\n")[hit.Y], "← PROXY") ||
					hasAction(m.targets, "proxies.directory") || hasAction(m.targets, "group.1") {
					t.Fatalf("scroll %d lost or duplicated the member heading:\n%s", start, plain)
				}
				if hit.Tooltip.Text != m.tr("proxies.back") || hit.Tooltip.TextAnchor.Min.X != 2 ||
					hasAction(m.targets, "proxies.sort.0") != (start == 0) ||
					hasAction(m.targets, "proxies.test.0") != (start == 0) ||
					hasAction(m.targets, proxies.LocatePrefix+"0") != (start == 0) {
					t.Fatalf("scroll %d exposed incorrect heading controls: %+v", start, hit)
				}
			}
			m, _ = update(m, tea.MouseMotionMsg{X: title.X + 2, Y: title.Y})
			m, _ = update(m, m.tooltip.generation)
			if m.tooltip.open != title.ID || m.tooltip.bounds.H == 0 || m.tooltip.bounds.Y <= title.Y {
				t.Fatalf("pinned back arrow tooltip is not visible: %+v", m.tooltip.bounds)
			}
			m, _ = update(m, tea.MouseClickMsg{X: title.X + 2, Y: title.Y, Button: tea.MouseLeft})
			if m.proxies.ActiveGroup != "" || m.focus != "group.0" || !hasAction(m.targets, "group.1") {
				t.Fatal("pinned arrow did not return to the directory")
			}
		})
	}
}

func TestProxiesCompactHeadingRevealsHiddenActionsBeforeActivation(t *testing.T) {
	m, _ := proxiesModel(t, 40, 16)
	const id = "proxies.sort.0"
	m, _ = clickTarget(t, m, id)
	before := m.proxyFrame().SortOrder("PROXY")
	card := findTarget(t, m, "node.0.0")
	m, _ = update(m, tea.MouseWheelMsg{X: card.X, Y: card.Y, Button: tea.MouseWheelDown})
	if m.focus != id || m.targetVisible(id) {
		t.Fatal("wheel should scroll the focused sort control out of view")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if !m.targetVisible(id) || m.proxyFrame().SortOrder("PROXY") != before {
		t.Fatal("Enter should reveal the control below the pinned title without sorting")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.proxyFrame().SortOrder("PROXY") == before {
		t.Fatal("the revealed control should sort on the next Enter")
	}
}

func TestProxiesScrolledMetadataCannotSelectHiddenName(t *testing.T) {
	m, _ := proxiesModel(t, 40, 16)
	m.snapshot.Groups[0].Now = "DIRECT"
	m.layout()
	for range 3 {
		m, _ = update(m, special(tea.KeyDown))
	}
	const id = "node.0.2"
	card := findTarget(t, m, id)
	for range 2 {
		m, _ = update(m, tea.MouseWheelMsg{X: card.X, Y: card.Y, Button: tea.MouseWheelDown})
	}
	if m.focus != id || m.targetVisible(id) || !strings.Contains(ansi.Strip(m.screen), "Trojan") {
		t.Fatalf("expected only the non-interactive protocol row:\n%s", ansi.Strip(m.screen))
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.busy || !m.targetVisible(id) || !strings.Contains(ansi.Strip(m.screen), "HK 02") {
		t.Fatal("Enter should reveal the name before switching nodes")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if !m.busy || m.proxies.PendingNode != "HK 02" {
		t.Fatal("a second Enter should select the revealed node")
	}
}

func TestProxiesShortViewportKeepsFocusedNodeName(t *testing.T) {
	for _, size := range [][2]int{{40, 7}, {40, 8}, {40, 9}, {80, 7}, {96, 7}} {
		m, _ := proxiesModel(t, size[0], size[1])
		m, _ = update(m, special(tea.KeyEnd))
		_, _, node, ok := m.proxyFrame().AtFocus()
		card := findTarget(t, m, m.focus)
		row := strings.Split(ansi.Strip(m.screen), "\n")[card.Y]
		if !ok || node == "" || !strings.Contains(row, node) || !strings.Contains(row, "›") {
			t.Fatalf("%dx%d obscured focused node %q: %q", m.width, m.height, node, row)
		}
	}
}

func TestProxiesCompactMemberHeadingFitsFourFullCards(t *testing.T) {
	m, _ := proxiesModel(t, 40, 16)
	header := findTarget(t, m, "group.0")
	rows := strings.Split(ansi.Strip(m.screen), "\n")
	if strings.Contains(rows[header.Y], "AUTO") || !strings.Contains(rows[header.Y+1], "AUTO") {
		t.Fatalf("expected the direct selection on the second row:\n%s", ansi.Strip(m.screen))
	}
	for i := range 4 {
		if hit := findTarget(t, m, fmt.Sprintf("node.0.%d", i)); hit.H != 2 {
			t.Fatalf("expected four full cards: %+v", hit)
		}
	}
	m, _ = update(m, special(tea.KeyEnd))
	for i := 7; i >= 0; i-- {
		hit := findTarget(t, m, fmt.Sprintf("node.0.%d", i))
		if hit.ID != m.focus || hit.H != 2 || hit.Y <= findTarget(t, m, "group.0").Y {
			t.Fatalf("focused node %d is clipped by the heading:\n%s", i, ansi.Strip(m.screen))
		}
		m, _ = update(m, special(tea.KeyUp))
	}
}

func TestProxiesNarrowMemberHeadingPreservesFallback(t *testing.T) {
	for _, tc := range []struct {
		width int
		name  string
		empty bool
	}{
		{32, "PROXY", false}, {40, strings.Repeat("长", 13), false}, {80, "Vacant", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := proxiesModel(t, tc.width, 24)
			m.snapshot.Groups[0].Name = tc.name
			if tc.empty {
				m.snapshot.Groups[0].All = nil
			}
			setProxyTestGroup(&m, tc.name)
			m.layout()
			if !hasAction(m.targets, "proxies.directory") || !strings.Contains(ansi.Strip(m.screen), m.tr("proxies.search_group", tc.name)) {
				t.Fatalf("missing separate title or return action:\n%s", ansi.Strip(m.screen))
			}
		})
	}
}

func TestProxiesMemberRetryKeepsSeparateReturn(t *testing.T) {
	m, _ := proxiesModel(t, 40, 16)
	m.snapshot.ProxyMembersDiagnostic = fmt.Errorf("member data unavailable")
	m.layout()
	if !hasAction(m.targets, "proxies.retry") || !hasAction(m.targets, "proxies.directory") || !strings.Contains(ansi.Strip(m.screen), m.tr("proxies.search_group", "PROXY")) {
		t.Fatalf("retry obscured member context:\n%s", ansi.Strip(m.screen))
	}
}

func TestProxiesFixedTargetsMatchSearchControls(t *testing.T) {
	for _, width := range []int{80, 160} {
		for _, query := range []string{"", "HK"} {
			m, _ := proxiesModel(t, width, 24)
			m.focusProxySearch()
			m.proxies.Search.SetValue(query)
			o := m.dashboardOptions()
			m.populatePageBody(&o)
			g := dashboardGeometry(o)
			want := append([]layout.Region(nil), o.Body.Top.Targets...)
			if !hasAction(want, "proxies.search") || hasAction(want, "proxies.clear") != (query != "") {
				t.Fatalf("%d columns query %q: fixed toolbar lacks the expected search controls: %+v", width, query, want)
			}
			for i := range want {
				want[i].X += g.X
				want[i].Y += g.Y - o.BodyTopRows
			}
			if got := m.fixedContentTargets(); !reflect.DeepEqual(got, want) {
				t.Fatalf("%d columns query %q: logical search targets differ from painted controls: got=%+v want=%+v", width, query, got, want)
			}
		}
	}
}
