package tui

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestProxiesWideGroupsExpandAndCollapseIndependently(t *testing.T) {
	m, _ := proxiesModel(t, 160, 70)
	m.proxyActivate("group.1")
	m.layout()
	if !m.proxyFrame().ExpandedGroup("PROXY") || !m.proxyFrame().ExpandedGroup("AUTO") || !hasAction(m.targets, "node.0.0") || !hasAction(m.targets, "node.1.0") {
		t.Fatalf("opening another group hid earlier members: expanded=%+v", m.proxies.Expanded)
	}
	m.proxyActivate("group.0")
	m.layout()
	if m.proxyFrame().ExpandedGroup("PROXY") || !m.proxyFrame().ExpandedGroup("AUTO") || hasAction(m.targets, "node.0.0") || !hasAction(m.targets, "node.1.0") {
		t.Fatalf("collapsing one group changed another: expanded=%+v", m.proxies.Expanded)
	}
	m, _ = clickTarget(t, m, "proxies.collapse_all")
	_, hits := bodyText(m.proxyBlock(dashboardBodyWidth(m.dashboardOptions())))
	if m.proxyFrame().HasExpandedGroups() || m.proxies.ActiveGroup != "" {
		t.Fatalf("collapse all retained an open group: expanded=%+v active=%s", m.proxies.Expanded, m.proxies.ActiveGroup)
	}
	for _, hit := range hits {
		if strings.HasPrefix(hit.ID, "node.") || strings.HasPrefix(hit.ID, "proxies.reference.") {
			t.Fatalf("collapse all retained a member action: %+v", hit)
		}
	}
}

func TestProxiesLocateUsesLatestCurrentMemberInSortedGroup(t *testing.T) {
	m, backend := proxiesModel(t, 160, 40)
	m.focus = "group.1"
	moveProxyFrame(&m, func(frame *proxies.Frame) { frame.Sort("name") })
	backend.snapshot.Groups[1].Now = "SG 01"
	backend.snapshot.Groups[1].All = []string{"SG 01", "HK 01", "HK 02", "JP 01"}
	m.rememberPageView()
	m, _ = update(m, m.snapshotCmd(m.id, t.Context(), false)())

	m, cmd := update(m, key("f"))
	if cmd != nil || m.focus != "node.1.0" || !m.proxyFrame().ExpandedGroup("AUTO") || !m.proxyFrame().ExpandedGroup("PROXY") ||
		m.proxyFrame().SortOrder("AUTO") != "name" || backend.selections != 0 {
		t.Fatalf("locating the updated automatic choice changed browsing or selected a node: focus=%s sort=%s selections=%d", m.focus, m.proxyFrame().SortOrder("AUTO"), backend.selections)
	}
	findTarget(t, m, "node.1.0")

	backend.snapshot.Groups[1].Now = "removed member"
	m, _ = update(m, m.snapshotCmd(m.id, t.Context(), false)())
	before := m.proxyFrame().Location()
	m, cmd = update(m, key("f"))
	if cmd != nil || !reflect.DeepEqual(m.proxyFrame().Location(), before) || hasAction(m.contentTargets(), "proxies.locate.1") {
		t.Fatal("locating a current choice absent from the group should keep the current location")
	}

	m.proxies.ActiveGroup = "PROXY"
	m.focus = "mode.rule"
	m.rememberPageView()
	m, cmd = update(m, key("f"))
	if cmd != nil || m.focus != "mode.rule" {
		t.Fatalf("locate shortcut left an unrelated control: focus=%s", m.focus)
	}
}

func TestProxiesWideGroupClickKeepsItsHeadingInPlace(t *testing.T) {
	for _, height := range []int{20, 40} {
		t.Run(fmt.Sprint(height), func(t *testing.T) {
			m, backend := proxiesModel(t, 160, height)
			setProxyTestGroup(&m, "")
			m.layout()
			group := findTarget(t, m, "group.1")
			preceding := findTarget(t, m, "group.0")
			following := findTarget(t, m, "group.2")

			nameClick := tea.MouseClickMsg{X: group.X + 2, Y: group.Y, Button: tea.MouseLeft}
			m, _ = update(m, nameClick)
			opened := findTarget(t, m, group.ID)
			firstNode := findTarget(t, m, "node.1.0")
			wantNodeY := opened.Y + opened.H + 1 // Spacer or bottom padding.
			if opened.Y != group.Y || firstNode.Y != wantNodeY ||
				findTarget(t, m, preceding.ID).Y != preceding.Y || findTarget(t, m, following.ID).Y <= following.Y {
				t.Fatalf("expanded nodes did not push down only later groups: heading=%+v want row=%d node=%+v", opened, group.Y, firstNode)
			}
			if m.focus != group.ID || backend.selections != 0 {
				t.Fatalf("expansion lost heading focus or selected a node: focus=%s selections=%d", m.focus, backend.selections)
			}

			m, _ = update(m, nameClick)
			if m.proxyFrame().ExpandedGroup("AUTO") || findTarget(t, m, group.ID).Y != group.Y ||
				findTarget(t, m, following.ID).Y != following.Y || hasAction(m.targets, firstNode.ID) {
				t.Fatal("clicking the same heading position did not restore the collapsed list")
			}
		})
	}
}

func TestProxiesGroupCountStaysAlignedAcrossStates(t *testing.T) {
	for _, terminalWidth := range []int{32, 40, 80, 96, frame.SidebarMinWidth, 120, 160} {
		t.Run(fmt.Sprint(terminalWidth), func(t *testing.T) {
			m, _ := proxiesModel(t, terminalWidth, 40)
			setProxyTestGroup(&m, "")
			m.layout()
			width := dashboardBodyWidth(m.dashboardOptions())
			columns := m.proxyFrame().HeaderColumns()
			count := fmt.Sprint(len(m.snapshot.Groups[0].All))
			disclosureX, countX := width-2, width-4-len(count)
			if width < 32 {
				disclosureX, countX = width-1, width-2-len(count)
			}
			assertHeader := func(icon string) {
				t.Helper()
				header := m.proxyFrame().GroupHeader(0, width, columns)
				line := ansi.Strip(header.Lines[0])
				iconX := disclosureX
				if icon == proxies.IconExpanded && terminalWidth >= 40 && terminalWidth < frame.SidebarMinWidth {
					if strings.Contains(line, proxies.IconExpanded) {
						t.Fatalf("redundant collapse arrow: %q", line)
					}
					icon, iconX = proxies.IconBack, 2
				}
				if ansi.StringWidth(line) != width || ansi.Cut(line, iconX, iconX+ansi.StringWidth(icon)) != icon ||
					ansi.Cut(line, countX, countX+len(count)) != count {
					t.Fatalf("group count and %s must stay at columns %d and %d: %q", icon, countX, iconX, line)
				}
				if !slices.ContainsFunc(header.Targets, func(hit layout.Region) bool {
					anchor := hit.Tooltip.TextAnchor
					return hit.ID == "group.0" && hit.X+anchor.Min.X == iconX &&
						hit.Y+anchor.Min.Y == 0 && anchor.Dx() == ansi.StringWidth(icon)
				}) {
					t.Fatalf("group tooltip missed %q at column %d", icon, iconX)
				}
			}
			assertHeader(proxies.IconCollapsed)
			m, _ = clickTarget(t, m, "group.0")
			assertHeader(proxies.IconExpanded)
			m, _ = clickTarget(t, m, "group.0")
			assertHeader(proxies.IconCollapsed)
		})
	}
}

func TestProxiesWideGroupClickAtViewportBottomKeepsHeadingVisible(t *testing.T) {
	for _, height := range []int{20, 40} {
		t.Run(fmt.Sprint(height), func(t *testing.T) {
			m, backend := proxiesModel(t, 160, height)
			setProxyTestGroup(&m, "")
			for i := range height {
				m.snapshot.Groups = append(m.snapshot.Groups, controller.Group{
					Name: fmt.Sprintf("Extra strategy %02d", i),
					Type: "Selector",
					All:  []string{"DIRECT"},
					Now:  "DIRECT",
				})
			}
			index := len(m.snapshot.Groups) - 3
			id, name := fmt.Sprintf("group.%d", index), m.snapshot.Groups[index].Name
			g := dashboardGeometry(m.dashboardOptions())
			logical := listSearchTarget(t, m.contentTargets(), id)
			m.scroll = logical.Y - g.Height + 1
			m.layout()
			lastRow := g.Y + g.Height - 1
			if !strings.Contains(ansi.Strip(strings.Split(m.screen, "\n")[lastRow]), name) {
				t.Fatal("fixture did not put the group name on the final body row")
			}
			before := m.scroll
			heading := findTarget(t, m, id)
			m, _ = update(m, tea.MouseClickMsg{X: heading.X + 2, Y: lastRow, Button: tea.MouseLeft})
			nameStillVisible := strings.Contains(ansi.Strip(strings.Split(m.screen, "\n")[lastRow-1]), name)
			if m.focus != id || m.scroll != before+1 || backend.selections != 0 || !nameStillVisible {
				t.Fatalf("range footer hid the clicked group name or scrolled further than needed: focus=%s scroll=%d before=%d name visible=%t",
					m.focus, m.scroll, before, nameStillVisible)
			}
		})
	}
}

func TestProxiesSortButtonOnlyChangesItsOwnGroup(t *testing.T) {
	m, _ := proxiesModel(t, 160, 70)
	moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup("AUTO") })
	m.focus = "group.1"
	moveProxyFrame(&m, func(frame *proxies.Frame) { frame.Sort("name") })
	m.focus = "group.0"
	m.rememberPageView()
	m.layout()
	before := maps.Clone(m.proxies.Expanded)
	m, _ = clickTarget(t, m, "proxies.sort.1")
	if m.menu.IsOpen() || m.proxyFrame().SortOrder("AUTO") != "delay" || m.proxyFrame().SortOrder("PROXY") != "default" || !reflect.DeepEqual(m.proxies.Expanded, before) {
		t.Fatalf("sorting changed another group's order or expansion: sorts=%+v expanded=%+v", m.proxies.Sorts, m.proxies.Expanded)
	}
	if m.focus != "proxies.sort.1" || !hasAction(m.targets, m.focus) {
		t.Fatalf("sort result lost its owning group: focus=%s", m.focus)
	}
}

func TestProxiesGroupActionsFollowVisualOrder(t *testing.T) {
	for _, width := range []int{80, 160} {
		for _, expanded := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/expanded=%t", width, expanded), func(t *testing.T) {
				m, _ := proxiesModel(t, width, 40)
				if !expanded {
					setProxyTestGroup(&m, "")
					m.layout()
				}
				actions := []struct{ id, icon string }{
					{"proxies.test.0", widget.IconTest},
					{proxies.LocatePrefix + "0", proxies.IconLocate},
					{"proxies.sort.0", proxies.IconSortDefault},
				}
				var preceding layout.Region
				for _, action := range actions {
					hit := findTarget(t, m, action.id)
					row := strings.Split(m.screen, "\n")[hit.Anchor().Y]
					face := ansi.Strip(ansi.Cut(row, hit.X, hit.X+hit.W))
					if !strings.Contains(face, action.icon) || preceding.W > 0 && (hit.Y != preceding.Y || hit.X < preceding.X+preceding.W) {
						t.Fatalf("%s is out of order or does not match its face: hit=%+v previous=%+v face=%q", action.id, hit, preceding, face)
					}
					preceding = hit
					m, _ = update(m, special(tea.KeyTab))
					if m.focus != action.id {
						t.Fatalf("Tab focused %s, want %s", m.focus, action.id)
					}
				}
				for _, id := range []string{actions[1].id, actions[0].id, "group.0"} {
					m, _ = update(m, shiftTab())
					assertFocus(t, m, id)
				}
			})
		}
	}
}

func TestProxyHeaderIconSpacing(t *testing.T) {
	for _, width := range []int{32, 35, 36, 40, 80, frame.SidebarMinWidth, 160} {
		m, _ := proxiesModel(t, width, 40)
		for _, group := range []string{"", "PROXY"} {
			setProxyTestGroup(&m, group)
			m.layout()
			row := findTarget(t, m, "proxies.test.0").Anchor().Y
			line := ansi.Strip(strings.Split(m.screen, "\n")[row])
			testX := proxyLabelColumn(t, line, widget.IconTest)
			locateX := proxyLabelColumn(t, line, proxies.IconLocate)
			sortX := proxyLabelColumn(t, line, proxies.IconSortDefault)
			if locateX-testX != sortX-locateX {
				t.Errorf("width %d group %q: uneven icon positions %d, %d, %d: %q", width, group, testX, locateX, sortX, line)
			}
		}
	}
}

func TestProxiesGroupActionsUseEquallySpacedCenteredFaces(t *testing.T) {
	for _, width := range []int{80, 160} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, _ := proxiesModel(t, width, 40)
			bodyWidth := dashboardBodyWidth(m.dashboardOptions())
			columns := m.proxyFrame().HeaderColumns()
			for _, sort := range []struct{ order, face string }{
				{"default", "  " + proxies.IconSortDefault + "  "},
				{"name", " " + proxies.IconSortName + " "},
				{"delay", "  " + proxies.IconSortDelay + " "},
			} {
				moveProxyFrame(&m, func(frame *proxies.Frame) { frame.Sort(sort.order) })
				header := m.proxyFrame().GroupHeader(0, bodyWidth, columns)
				var previous layout.Region
				for _, action := range []struct{ id, face string }{
					{"proxies.test.0", "  " + widget.IconTest + " "},
					{proxies.LocatePrefix + "0", "  " + proxies.IconLocate + "  "},
					{"proxies.sort.0", sort.face},
				} {
					hit := listSearchTarget(t, header.Targets, action.id)
					face := ansi.Strip(ansi.Cut(header.Lines[hit.Y], hit.X, hit.X+hit.W))
					if hit.W != 5 || hit.H != 1 || face != action.face ||
						previous.W > 0 && (hit.X != previous.X+previous.W || hit.Y != previous.Y) {
						t.Fatalf("%s sort: %s at %+v showed %q, want %q in the next five-cell slot after %+v", sort.order, action.id, hit, face, action.face, previous)
					}
					previous = hit
				}
			}

			idle := m.proxyFrame().GroupHeader(0, bodyWidth, columns)
			setProxyTestProgress(&m, "PROXY", 123, 964, true, false)
			running := m.proxyFrame().GroupHeader(0, bodyWidth, m.proxyFrame().HeaderColumns())
			for _, id := range []string{proxies.LocatePrefix + "0", "proxies.sort.0"} {
				want := listSearchTarget(t, idle.Targets, id)
				if hit := listSearchTarget(t, running.Targets, id); hit != want {
					t.Fatalf("progress moved %s: got %+v, want %+v", id, hit, want)
				}
			}
			idleTest := listSearchTarget(t, idle.Targets, "proxies.test.0")
			test := listSearchTarget(t, running.Targets, idleTest.ID)
			progress := ansi.Strip(ansi.Cut(running.Lines[test.Y], test.X, test.X+test.W))
			if test.X >= idleTest.X || test.X+test.W != idleTest.X+idleTest.W || test.Y != idleTest.Y || !strings.Contains(progress, "123/964") {
				t.Fatalf("progress did not grow left from the idle control: idle=%+v running=%+v label=%q", idleTest, test, progress)
			}
		})
	}
}

func TestProxiesFoldedSortButtonCyclesInPlace(t *testing.T) {
	for _, width := range []int{80, 160} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, _ := proxiesModel(t, width, 40)
			setProxyTestGroup(&m, "")
			m.focus = "group.0"
			m.layout()
			const id = "proxies.sort.0"
			before := findTarget(t, m, id)
			m, _ = click(m, before)
			for _, state := range []struct{ order, icon string }{
				{"name", proxies.IconSortName},
				{"delay", proxies.IconSortDelay},
				{"default", proxies.IconSortDefault},
			} {
				hit := findTarget(t, m, id)
				row := strings.Split(m.screen, "\n")[hit.Anchor().Y]
				if m.menu.IsOpen() || m.proxyFrame().SortOrder("PROXY") != state.order || m.proxyFrame().ExpandedGroup("PROXY") || m.focus != id ||
					hit.X != before.X || hit.Y != before.Y || hit.W != before.W ||
					!strings.Contains(ansi.Strip(ansi.Cut(row, hit.X, hit.X+hit.W)), state.icon) {
					t.Fatalf("folded group did not apply %s in its sort slot: sort=%s focus=%s hit=%+v row=%q", state.order, m.proxyFrame().SortOrder("PROXY"), m.focus, hit, ansi.Strip(row))
				}
				if state.order != "default" {
					m, _ = update(m, special(tea.KeyEnter))
				}
			}
			moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup("PROXY") })
			m.layout()
			if hit := findTarget(t, m, id); hit.X != before.X || hit.W != before.W {
				t.Fatalf("expanding the group shifted its sorting button: before=%+v after=%+v", before, hit)
			}
		})
	}
}

func TestProxiesStartingGroupTestExpandsUntilManuallyCollapsed(t *testing.T) {
	for _, width := range []int{160, 80} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, backend := proxiesModel(t, width, 40)
			setProxyTestGroup(&m, "")
			m.layout()
			heading := findTarget(t, m, "group.1")
			test := findTarget(t, m, "proxies.test.1")
			if test.Tooltip.Text != m.tr("proxies.test_group") || test.Tooltip.Owner != test.ID || !test.Tooltip.OnFocus {
				t.Fatalf("collapsed test button lost its tooltip: %+v", test)
			}
			row := strings.Split(m.screen, "\n")[test.Anchor().Y]
			if face := strings.TrimSpace(ansi.Strip(ansi.Cut(row, test.X, test.X+test.W))); face != widget.IconTest {
				t.Fatalf("collapsed test action displays %q, want %q", face, widget.IconTest)
			}
			m, cmd := click(m, test)
			defer m.proxies.StopTests()
			if cmd == nil || !m.proxyFrame().GroupTesting("AUTO") ||
				!m.proxyFrame().ExpandedGroup("AUTO") || !hasAction(m.targets, "node.1.0") || backend.selections != 0 {
				t.Fatalf("starting the test did not open the owning group: focus=%s", m.focus)
			}
			if m.proxyFrame().Narrow() {
				if m.focus != "node.1.1" || hasAction(m.targets, "group.0") || !strings.Contains(ansi.Strip(m.screen), "← AUTO") {
					t.Fatalf("narrow test did not enter the member page at its current node: focus=%s", m.focus)
				}
			} else if findTarget(t, m, heading.ID).Y != heading.Y || m.focus != heading.ID {
				t.Fatalf("wide test moved the heading or focus: focus=%s", m.focus)
			}

			m, _ = clickTarget(t, m, heading.ID)
			group := m.proxies.Latency.Groups["AUTO"]
			result := proxyTestResult(t, &m, "AUTO", "HK 01", group.ID, 44)
			result.Total, result.Completed = 4, 1
			commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.ApplyDelayUpdates([]app.ProxyDelayRunUpdate{result}) })
			m.layout()
			if !m.proxyFrame().GroupTesting("AUTO") || m.proxyFrame().HasExpandedGroups() || hasAction(m.targets, "node.1.0") {
				t.Fatal("a result interrupted testing or reopened the manually collapsed group")
			}
			cancel := findTarget(t, m, test.ID)
			row = strings.Split(m.screen, "\n")[cancel.Anchor().Y]
			if !strings.Contains(ansi.Strip(ansi.Cut(row, cancel.X, cancel.X+cancel.W)), "1/4") {
				t.Fatal("collapsed test button did not show the updated progress")
			}
			m, _ = click(m, cancel)
			if m.proxyFrame().GroupTesting("AUTO") || !m.proxies.Latency.Groups["AUTO"].Canceled || m.proxyFrame().HasExpandedGroups() {
				t.Fatal("clicking cancel did not stop the test in the collapsed directory")
			}
		})
	}
}

func TestProxiesTestShortcutOpensCollapsedSearchResult(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	m, _ = update(m, key("/"), paste("AUTO"), special(tea.KeyEnter))
	heading := findTarget(t, m, "group.1")
	m, _ = click(m, heading)
	if m.proxyFrame().ExpandedGroup("AUTO") {
		t.Fatal("fixture did not collapse the matching group")
	}
	m, _ = update(m, key("T"))
	defer m.proxies.StopTests()
	if !m.proxyFrame().GroupTesting("AUTO") || !m.proxyFrame().ExpandedGroup("AUTO") || !hasAction(m.targets, "node.1.0") {
		t.Fatal("test shortcut did not reveal the collapsed search result")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.proxyFrame().Query() != "" || m.proxyFrame().ExpandedGroup("AUTO") || !m.proxyFrame().ExpandedGroup("PROXY") {
		t.Fatal("testing a search result changed the original directory's expansion")
	}
}

func TestProxiesTestButtonsBindTheOwnerAndKeepOtherGroupsRunning(t *testing.T) {
	m, _ := proxiesModel(t, 160, 70)
	moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup("AUTO") })
	m.focus = "group.0"
	m.layout()
	before := maps.Clone(m.proxies.Expanded)
	m, cmd := clickTarget(t, m, "proxies.test.1")
	if cmd == nil || !m.proxyFrame().GroupTesting("AUTO") || m.proxyFrame().GroupTesting("PROXY") || !reflect.DeepEqual(m.proxies.Expanded, before) {
		t.Fatal("test button used the previously active group")
	}
	defer m.proxies.StopTests()
	oldID := m.proxies.Latency.Groups["AUTO"].ID
	m, _ = clickTarget(t, m, "proxies.test.0")
	if !m.proxyFrame().GroupTesting("AUTO") || !m.proxyFrame().GroupTesting("PROXY") || !reflect.DeepEqual(m.proxies.Expanded, before) {
		t.Fatal("starting another test replaced existing work or changed browsing")
	}
	for _, gi := range []int{0, 1} {
		header := ansi.Strip(strings.Join(m.proxyFrame().GroupHeader(gi, dashboardBodyWidth(m.dashboardOptions()), m.proxyFrame().HeaderColumns()).Lines, "\n"))
		if !strings.Contains(header, m.tr("proxies.cancel_test")) {
			t.Fatalf("group %d lost its cancellation action: %q", gi, header)
		}
	}
	m, _ = clickTarget(t, m, "proxies.test.1")
	if m.proxyFrame().GroupTesting("AUTO") || !m.proxyFrame().GroupTesting("PROXY") {
		t.Fatal("canceling one group affected another")
	}
	late := proxyTestResult(t, &m, "AUTO", "HK 01", oldID, 777)
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.ApplyDelayUpdates([]app.ProxyDelayRunUpdate{late}) })
	if len(m.proxies.Latency.Samples) != 0 {
		t.Fatal("a canceled group's late measurement reached the new run")
	}
}

func TestProxiesTestProgressUsesOnlyTheGroupHeader(t *testing.T) {
	for _, width := range []int{160, frame.SidebarMinWidth, 80, 52, 40, 32} {
		for _, lang := range []string{i18n.Chinese, i18n.English} {
			t.Run(fmt.Sprint(width, "/", lang), func(t *testing.T) {
				m, _ := proxiesModel(t, width, 40)
				m.locale = i18n.New(lang)
				moveProxyFrame(&m, func(frame *proxies.Frame) { frame.Sort("delay") })
				bodyWidth := dashboardBodyWidth(m.dashboardOptions())
				initial, initialHits := bodyText(m.proxyBlock(bodyWidth))
				rows := strings.Count(initial, "\n")
				first := listSearchTarget(t, initialHits, "node.0.0")
				var fixedActions []layout.Region
				for _, hit := range initialHits {
					if hit.ID == proxies.LocatePrefix+"0" || hit.ID == "proxies.sort.0" {
						fixedActions = append(fixedActions, hit)
					}
				}
				for _, state := range []struct {
					status      string
					done, total int
				}{
					{"testing", 9, 47},
					{"testing", 10, 47},
					{"testing", 123, 964},
					{"canceled", 10, 47},
					{"canceled", 123, 964},
					{"done", 964, 964},
				} {
					setProxyTestProgress(&m, "PROXY", state.done, state.total, state.status == "testing", state.status == "canceled")
					body, hits := bodyText(m.proxyBlock(bodyWidth))
					assertRegions(t, hits, bodyWidth, rows+1)
					firstNow := listSearchTarget(t, hits, first.ID)
					test := listSearchTarget(t, hits, "proxies.test.0")
					if firstNow != first || strings.Count(body, "\n") != rows || test.Y >= first.Y {
						t.Fatalf("%s %d/%d moved grid or progress outside header", state.status, state.done, state.total)
					}
					for _, want := range fixedActions {
						if got := listSearchTarget(t, hits, want.ID); got != want || test.X+test.W > got.X {
							t.Fatalf("%s %d/%d moved or covered %s: got %+v, want %+v; test=%+v", state.status, state.done, state.total, want.ID, got, want, test)
						}
					}
					count := fmt.Sprintf("%d/%d", state.done, state.total)
					line := strings.Split(body, "\n")[test.Anchor().Y]
					action := ansi.Strip(ansi.Cut(line, test.X, test.X+test.W))
					if !m.proxyFrame().Narrow() {
						x := proxyLabelColumn(t, ansi.Strip(line), " Selector ")
						idle := ansi.Strip(strings.Split(initial, "\n")[test.Anchor().Y])
						if x != proxyLabelColumn(t, idle, " Selector ") {
							t.Fatalf("%s moved the type: %q / %q", state.status, idle, ansi.Strip(line))
						}
						other := listSearchTarget(t, hits, "group.1")
						otherLine := ansi.Strip(strings.Split(body, "\n")[other.Anchor().Y])
						if x != proxyLabelColumn(t, otherLine, " URLTest ") || x+len(" Selector ") >= test.X {
							t.Fatalf("progress misaligned or covered the type: %q / %q", ansi.Strip(line), otherLine)
						}
					}
					if state.status == "done" {
						if test.Tooltip.Text != m.tr("proxies.test_group") || test.Tooltip.Owner != test.ID || !test.Tooltip.OnFocus {
							t.Fatalf("idle lightning button lost its tooltip: %+v", test)
						}
						if !strings.Contains(action, widget.IconTest) || body != initial || !reflect.DeepEqual(hits, initialHits) {
							t.Fatalf("completed group did not restore idle controls: %s", ansi.Strip(line))
						}
						continue
					}
					if test.Tooltip.Text != "" {
						t.Fatalf("%s label offered the idle lightning tooltip", state.status)
					}
					if !strings.Contains(action, count) || strings.Count(ansi.Strip(body), count) != 1 {
						t.Fatalf("%s did not place %s once in its action: %s", state.status, count, ansi.Strip(line))
					}
				}
			})
		}
	}
}

func TestWideProxyHeaderFitsLocalizedProgressForLargeGroups(t *testing.T) {
	for _, width := range []int{frame.SidebarMinWidth, 160} {
		for _, lang := range []string{i18n.Chinese, i18n.English} {
			t.Run(fmt.Sprintf("%d/%s", width, lang), func(t *testing.T) {
				m, _ := proxiesModel(t, width, 40)
				m.locale = i18n.New(lang)
				group := &m.snapshot.Groups[0]
				const total = 12345
				group.All = append(group.All, make([]string, total-len(group.All))...)
				bodyWidth := dashboardBodyWidth(m.dashboardOptions())
				headerLine := func() string {
					header := m.proxyFrame().GroupHeader(0, bodyWidth, m.proxyFrame().HeaderColumns())
					return ansi.Strip(header.Lines[0])
				}
				typeX := proxyLabelColumn(t, headerLine(), " Selector ")
				for _, completed := range []int{99, 100, 10000} {
					for _, canceled := range []bool{false, true} {
						setProxyTestProgress(&m, group.Name, completed, total, !canceled, canceled)
						want := fmt.Sprintf("%s %d/%d", m.tr("proxies.cancel_test"), completed, total)
						if canceled {
							want = m.tr("proxies.test.canceled", completed, total)
						}
						line := headerLine()
						if !strings.Contains(line, want) || proxyLabelColumn(t, line, " Selector ") != typeX {
							t.Fatalf("expected %q after the fixed type column %d: %q", want, typeX, line)
						}
					}
				}
			})
		}
	}
}

func TestProxiesGroupIssuesCountOnlyAcceptedResultsFromThisRun(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestGroup() })
	defer m.proxies.StopTests()
	group := m.proxies.Latency.Groups["PROXY"]
	stale := proxyTestResult(t, &m, "PROXY", "HK 01", group.ID-1, 0)
	stale.Targets[0].State = app.ProxyDelayTimeout
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.ApplyDelayUpdates([]app.ProxyDelayRunUpdate{stale}) })
	nodes := m.proxies.Latency.Directory.Group("PROXY")
	for i, target := range nodes {
		result := proxyTestResult(t, &m, "PROXY", target.Name, group.ID, 55)
		switch target.Name {
		case "HK 01":
			result.Targets[0].State = app.ProxyDelayTimeout
		case "HK 02":
			result.Targets[0].State = app.ProxyDelayFailed
		case "JP 01":
			result.Targets[0].State = app.ProxyDelayError
		case "SG 01":
			result.Targets[0].State = app.ProxyDelayCancelled
		}
		result.Total, result.Completed, result.Done = group.Total, i+1, i == len(nodes)-1
		commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.ApplyDelayUpdates([]app.ProxyDelayRunUpdate{result}) })
	}
	group = m.proxies.Latency.Groups["PROXY"]
	if group.Timeouts != 1 || group.Failures != 1 || len(m.notification.Items) != 0 {
		t.Fatalf("unexpected issue counts or mixed-result notification: %+v", m.notification.Items)
	}
}

func TestProxyGroupToastRequiresAnIssueForEveryTestedNode(t *testing.T) {
	for _, tc := range []struct {
		nodes []string
		want  string
	}{
		{[]string{"timeout", "failed"}, "1 timed out · 1 failed"},
		{[]string{"timeout", "timeout"}, "2 timed out"},
		{[]string{"failed", "failed"}, "2 failed"},
		{[]string{"success", "failed"}, ""},
		{[]string{"success", "success"}, ""},
		{[]string{"canceled", "failed"}, ""},
	} {
		t.Run(strings.Join(tc.nodes, "-"), func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 40)
			group := &m.snapshot.Groups[0]
			group.All = []string{"HK 01", "HK 02", "REJECT"}
			prepareProxyTestDirectory(&m)
			commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestGroup() })
			defer m.proxies.StopTests()
			id := m.proxies.Latency.Groups[group.Name].ID
			for i, state := range tc.nodes {
				event := proxyTestResult(t, &m, group.Name, group.All[i], id, 42)
				switch state {
				case "canceled":
					event.Targets[0].State = app.ProxyDelayCancelled
				default:
					event.Targets[0].State = app.ProxyDelayState(state)
				}
				event.Total, event.Completed, event.Done = len(tc.nodes), i+1, i == len(tc.nodes)-1
				commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.ApplyDelayUpdates([]app.ProxyDelayRunUpdate{event}) })
			}
			if tc.want == "" {
				if len(m.notification.Items) != 0 {
					t.Fatalf("unwanted summary: %+v", m.notification.Items)
				}
				return
			}
			want := m.tr("proxies.test.no_latency", group.Name) + "\n" + tc.want
			if len(m.notification.Items) != 1 || m.notification.Items[0].Message != want {
				t.Fatalf("want %q, got %+v", want, m.notification.Items)
			}
			m.layout()
			m.syncNotificationTimers(time.Now())
			item := m.notification.Items[0]
			m.expireNotification(notice.Expired{ID: item.ID, Generation: item.Generation})
			if len(m.notification.Items) != 0 {
				t.Fatal("expired group test persisted")
			}
		})
	}
}

func TestProxiesGroupHidesInapplicableTools(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	g := &m.snapshot.Groups[0]
	for _, members := range [][]string{nil, {"REJECT"}, {"DIRECT"}, {"DIRECT", "REJECT"}} {
		g.All = members
		prepareProxyTestDirectory(&m)
		header := m.proxyFrame().GroupHeader(0, 130, m.proxyFrame().HeaderColumns())
		if hasAction(header.Targets, "proxies.test.0") != (slices.Index(members, "DIRECT") >= 0) || hasAction(header.Targets, "proxies.sort.0") != (len(members) > 1) {
			t.Fatalf("wrong group actions for %v: %+v", members, header.Targets)
		}
	}
	m.proxies.Search.SetValue("DIRECT")
	header := m.proxyFrame().GroupHeader(0, 130, m.proxyFrame().HeaderColumns())
	if hasAction(header.Targets, "proxies.sort.0") || !strings.Contains(ansi.Strip(strings.Join(header.Lines, "\n")), proxies.IconSortDefault) {
		t.Fatal("a single search match did not keep the inactive sort symbol")
	}
	m, _ = update(m, key("s"))
	if m.menu.IsOpen() || m.proxyFrame().SortOrder("PROXY") != "default" {
		t.Fatal("keyboard shortcut applied sorting for a single match")
	}
}

func TestProxiesUntestableGroupShortcutPreservesRunningTest(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	m.focus = "node.0.1"
	shiftT := tea.KeyPressMsg{Code: 't', Mod: tea.ModShift}
	m, cmd := update(m, shiftT)
	if cmd == nil || !m.proxyFrame().GroupTesting("PROXY") {
		t.Fatal("T did not start a group test from its focused member")
	}
	defer m.proxies.StopTests()
	id := m.proxies.Latency.Groups["PROXY"].ID
	shiftT.Text, shiftT.IsRepeat = "T", true
	m, _ = update(m, shiftT)
	if !m.proxyFrame().GroupTesting("PROXY") {
		t.Fatal("repeating T canceled the just-started group test")
	}
	m.snapshot.Groups[1].All = []string{"REJECT"}
	prepareProxyTestDirectory(&m)
	m.focus = "group.1"
	m, _ = update(m, key("T"))
	if !m.proxyFrame().GroupTesting("PROXY") || m.proxies.Latency.Groups["PROXY"].ID != id {
		t.Fatal("attempting to test an ineligible group canceled the active group")
	}
	if m.proxyFrame().ExpandedGroup("AUTO") {
		t.Fatal("the shortcut opened an ineligible group")
	}
	m.focus = "group.0"
	m, _ = update(m, key("T"))
	if m.proxyFrame().GroupTesting("PROXY") {
		t.Fatal("the running group could not cancel its own test")
	}
}

func TestProxiesReferenceReturnRestoresAllOpenGroups(t *testing.T) {
	m, _ := proxiesModel(t, 160, 80)
	moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup("ChatGPT") })
	m.focus = "node.0.0"
	m.layout()
	before := maps.Clone(m.proxies.Expanded)
	m.proxyActivate("proxies.reference.0.0")
	if !m.proxyFrame().ExpandedGroup("AUTO") || !m.proxyFrame().ExpandedGroup("PROXY") || !m.proxyFrame().ExpandedGroup("ChatGPT") {
		t.Fatalf("following a reference collapsed another group: %+v", m.proxies.Expanded)
	}
	moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup("YouTube") })
	if !updateProxyFrame(&m, func(frame *proxies.Frame) bool { return frame.Back() }) || !reflect.DeepEqual(m.proxies.Expanded, before) || m.proxies.ActiveGroup != "PROXY" {
		t.Fatalf("return lost the original expansion set: expanded=%+v want=%+v active=%s", m.proxies.Expanded, before, m.proxies.ActiveGroup)
	}
	assertFocus(t, m, "node.0.0")
}

func TestProxiesNarrowDirectoryPreservesWideExpansion(t *testing.T) {
	m, _ := proxiesModel(t, 160, 70)
	moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup("AUTO") })
	m.focus = "group.1"
	m.layout()
	before := maps.Clone(m.proxies.Expanded)
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	groups := m.proxyFrame().VisibleGroups()
	if len(groups) != 1 || m.snapshot.Groups[groups[0]].Name != "AUTO" {
		t.Fatalf("narrow members mixed multiple groups: %v", groups)
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.proxies.ActiveGroup != "" || !reflect.DeepEqual(m.proxies.Expanded, before) {
		t.Fatalf("narrow directory erased the wide expansion set: active=%s expanded=%+v", m.proxies.ActiveGroup, m.proxies.Expanded)
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 70})
	if !m.proxyFrame().ExpandedGroup("PROXY") || !m.proxyFrame().ExpandedGroup("AUTO") || !hasAction(m.targets, "node.0.0") || !hasAction(m.targets, "node.1.0") {
		t.Fatalf("returning to wide mode lost open groups: %+v", m.proxies.Expanded)
	}
}

func TestProxiesExpansionAndSortFollowGroupNamesUntilSourceChanges(t *testing.T) {
	for _, change := range []string{"source", "mode"} {
		t.Run(change, func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 70)
			moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup("AUTO") })
			m.focus = "group.1"
			moveProxyFrame(&m, func(frame *proxies.Frame) { frame.Sort("name") })
			m.snapshot.Groups[0], m.snapshot.Groups[1] = m.snapshot.Groups[1], m.snapshot.Groups[0]
			m.syncProxies()
			if !m.proxyFrame().ExpandedGroup("PROXY") || !m.proxyFrame().ExpandedGroup("AUTO") || m.proxyFrame().SortOrder("AUTO") != "name" {
				t.Fatal("reordering changed the expansion or sort owner")
			}
			m.snapshot.Groups = append(m.snapshot.Groups[:1], m.snapshot.Groups[2:]...)
			m.syncProxies()
			if m.proxies.Expanded["PROXY"] || !m.proxyFrame().ExpandedGroup("AUTO") {
				t.Fatalf("removed group retained expansion or erased another: %+v", m.proxies.Expanded)
			}
			if change == "source" {
				m.snapshot.Generation += "-new"
			} else {
				m.snapshot.Mode.Actual = "global"
			}
			m.syncProxies()
			if m.proxyFrame().HasExpandedGroups() || m.proxies.ActiveGroup != "" || m.proxyFrame().SortOrder("AUTO") != "default" {
				t.Fatalf("%s change retained the previous groups: expanded=%+v active=%s sorts=%+v", change, m.proxies.Expanded, m.proxies.ActiveGroup, m.proxies.Sorts)
			}
		})
	}
}

func TestProxyGroupButtonsOnPadding(t *testing.T) {
	for _, tc := range []struct{ height, dy int }{{36, -1}, {45, 1}, {17, 1}, {35, 1}} {
		for _, id := range []string{"proxies.test.0", proxies.LocatePrefix + "0", "proxies.sort.0"} {
			t.Run(fmt.Sprintf("%d/%d/%s", tc.height, tc.dy, id), func(t *testing.T) {
				m, backend := proxiesModel(t, 160, tc.height)
				defer m.proxies.StopTests()
				setProxyTestGroup(&m, "")
				m.layout()
				icon := findTarget(t, m, id)
				title := findTarget(t, m, "group.0")
				idle := themeViewCells(m)
				x, y := icon.X+2, icon.Anchor().Y+tc.dy
				m, _ = update(m, tea.MouseMotionMsg{X: x, Y: y})
				if m.hover != id || m.tooltip.pointer.ID != id {
					t.Fatalf("padding hover=%q tooltip=%q, want %s", m.hover, m.tooltip.pointer.ID, id)
				}
				hover := themeViewCells(m)
				for _, row := range []int{icon.Anchor().Y, y} {
					if !idle.CellAt(title.X, row).Equal(hover.CellAt(title.X, row)) {
						t.Fatal("action hover repainted the group title or its padding")
					}
				}
				m, _ = update(m, m.tooltip.generation)
				box := m.tooltip.bounds
				if m.tooltip.open != id || box.H == 0 || (box.Y+box.H != icon.Anchor().Y && box.Y != icon.Anchor().Y+1) {
					t.Fatalf("tooltip %+v is not next to icon row %d", box, icon.Anchor().Y)
				}
				m, _ = update(m, tea.MouseMotionMsg{X: x, Y: icon.Anchor().Y})
				m, _ = update(m, tea.MouseMotionMsg{X: x, Y: y})
				if m.hover != id || m.tooltip.open != id || m.tooltip.bounds != box {
					t.Fatal("moving across the button padding displaced or dismissed the hint")
				}
				m, _ = update(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
				switch id {
				case "proxies.test.0":
					if !m.proxyFrame().GroupTesting("PROXY") {
						t.Fatal("padding did not start the group test")
					}
				case "proxies.sort.0":
					if m.proxyFrame().ExpandedGroup("PROXY") || m.proxyFrame().SortOrder("PROXY") == "default" {
						t.Fatal("padding did not sort in place")
					}
				default:
					assertFocus(t, m, "node.0.0")
				}
				if backend.selections != 0 {
					t.Fatal("button selected a node")
				}
			})
		}
	}
}

func TestProxyActionHeightAndDisabledSlots(t *testing.T) {
	for _, tc := range []struct{ width, height, rows int }{
		{160, 16, 1}, {160, 17, 2}, {160, 35, 2}, {160, 36, 3}, {80, 45, 1},
	} {
		m, _ := proxiesModel(t, tc.width, tc.height)
		setProxyTestGroup(&m, "")
		m.layout()
		sort := findTarget(t, m, "proxies.sort.0")
		if sort.H != tc.rows {
			t.Fatalf("%dx%d: sort hits %d rows, want %d", tc.width, tc.height, sort.H, tc.rows)
		}
		m.snapshot.Groups[0].All = []string{"AUTO"}
		m.layout()
		for _, hit := range m.targets {
			if layout.Overlap(hit, sort) {
				t.Fatalf("%dx%d: disabled sort slot overlaps %s", tc.width, tc.height, hit.ID)
			}
		}
	}
}

func TestProxiesTallHeaderPaddingTogglesOnlyItsGroup(t *testing.T) {
	for _, height := range []int{36, 45} {
		m, backend := proxiesModel(t, 177, height)
		setProxyTestGroup(&m, "")
		m.layout()
		title := findTarget(t, m, "group.0")
		for _, dy := range []int{-1, 1} {
			x, y := title.X+2, title.Y+dy
			m, _ = update(m, tea.MouseMotionMsg{X: x, Y: y})
			if m.hover != title.ID {
				t.Fatalf("height %d: padding targets %q", height, m.hover)
			}
			m, _ = update(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			if m.proxyFrame().ExpandedGroup("PROXY") != (dy == -1) || m.proxyFrame().GroupTesting("PROXY") || backend.selections != 0 {
				t.Fatalf("height %d: padding click affected another control", height)
			}
			if findTarget(t, m, title.ID).Y != title.Y {
				t.Fatal("toggling the group moved its title")
			}
			if dy == -1 {
				node := findTarget(t, m, "node.0.0")
				if node.Y != title.Y+2 {
					t.Fatalf("first card starts at %d, want %d", node.Y, title.Y+2)
				}
			}
		}
	}
}

func TestProxiesExpandedHeaderEndsBeforeItsMembers(t *testing.T) {
	for _, edge := range []string{"text", "text without color", "plain padding", "card edge"} {
		t.Run(edge, func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 70)
			m.noColor = edge == "text without color" || edge == "plain padding"
			moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup("AUTO") })
			m.focus = "group.0"
			m.layout()
			width := dashboardBodyWidth(m.dashboardOptions())
			header := m.proxyFrame().GroupHeader(0, width, m.proxyFrame().HeaderColumns())
			if len(header.Lines) != 1 {
				t.Fatal("wide headers must only occupy the title row")
			}
			content := ansi.Strip(header.Lines[0])
			arrow := strings.LastIndex(content, proxies.IconExpanded)
			if !strings.HasPrefix(content, widget.IconFocus+" PROXY") || arrow < 0 || ansi.StringWidth(content[:arrow]) < width/2 {
				t.Fatalf("header kept a left disclosure arrow: %q", content)
			}
			assertRegions(t, header.Targets, width, len(header.Lines))
			for i, hit := range header.Targets {
				for _, other := range header.Targets[i+1:] {
					if layout.Overlap(hit, other) {
						t.Fatalf("header button overlaps its folding region: %+v / %+v", hit, other)
					}
				}
			}
			left, right, top, bottom := m.width, 0, m.height, 0
			for _, hit := range m.targets {
				if hit.ID == "group.0" {
					left, right = min(left, hit.X), max(right, hit.X+hit.W)
					top, bottom = min(top, hit.Y), max(bottom, hit.Y+hit.H)
				}
			}
			x, y := right-1, top+1
			if edge == "plain padding" {
				y = bottom - 1
			} else if edge == "card edge" {
				x = findTarget(t, m, "node.0.1").X
				y = bottom
			}
			m, _ = update(m, tea.MouseMotionMsg{X: x, Y: y})
			wantHover := "group.0"
			if edge == "card edge" {
				wantHover = "node.0.1"
			}
			if m.hover != wantHover {
				t.Fatalf("%s hover = %q, want %q", edge, m.hover, wantHover)
			}
			m, _ = update(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			if edge == "card edge" && m.proxies.PendingNode != "HK 01" || edge == "plain padding" && m.busy {
				t.Fatalf("clicking %s misrouted the selection: pending=%s busy=%t", edge, m.proxies.PendingNode, m.busy)
			}
			if m.proxyFrame().ExpandedGroup("PROXY") != (edge == "card edge") || !m.proxyFrame().ExpandedGroup("AUTO") {
				t.Fatalf("clicking %s changed the wrong group: expanded=%+v bounds=%v", edge, m.proxies.Expanded, []int{left, right, top, bottom})
			}
		})
	}
	m, _ := proxiesModel(t, 160, 20)
	if rows := len(m.proxyFrame().GroupHeader(0, dashboardBodyWidth(m.dashboardOptions()), m.proxyFrame().HeaderColumns()).Lines); rows != 1 {
		t.Fatalf("short window retained padded group headings: rows=%d", rows)
	}
}

func TestProxiesEachOpenGroupKeepsItsOwnHeaderActions(t *testing.T) {
	m, _ := proxiesModel(t, 160, 70)
	for _, gi := range []int{0, 1} {
		moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup(m.snapshot.Groups[gi].Name) })
		m.focus = fmt.Sprintf("group.%d", gi)
		moveProxyFrame(&m, func(frame *proxies.Frame) { frame.Sort("delay") })
	}
	_, hits := bodyText(m.proxyBlock(dashboardBodyWidth(m.dashboardOptions())))
	for _, gi := range []int{0, 1} {
		for _, kind := range []string{"test", "sort"} {
			id := fmt.Sprintf("proxies.%s.%d", kind, gi)
			if !hasAction(hits, id) {
				t.Fatalf("open group lost its independent action: %s", id)
			}
		}
	}
}

func TestProxiesGroupActionFocusSurvivesLiveReordering(t *testing.T) {
	for _, kind := range []string{"sort", "test"} {
		t.Run(kind, func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 70)
			moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup("AUTO") })
			m.focus = "group.1"
			if kind == "sort" {
				moveProxyFrame(&m, func(frame *proxies.Frame) { frame.Sort("delay") })
			}
			m.focus = fmt.Sprintf("proxies.%s.1", kind)
			m.layout()
			m.snapshot.Groups[1], m.snapshot.Groups[2] = m.snapshot.Groups[2], m.snapshot.Groups[1]
			m.layout()
			want := fmt.Sprintf("proxies.%s.2", kind)
			if m.focus != want || !hasAction(m.targets, want) || m.pageViews["proxies"].group != "AUTO" {
				t.Fatalf("group action followed a stale row index: focus=%s state=%+v", m.focus, m.pageViews["proxies"])
			}
		})
	}
}

func TestProxiesGlobalReferenceChainRestoresEachLevel(t *testing.T) {
	m, _ := proxiesModel(t, 160, 90)
	m.snapshot.Mode.Actual = "global"
	m.syncProxies()
	moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup("GLOBAL") })
	m.focus = "node.8.0"
	m.proxyActivate("proxies.reference.8.0")
	m.proxyActivate("proxies.reference.0.0")
	var visible []string
	for _, gi := range m.proxyFrame().VisibleGroups() {
		visible = append(visible, m.snapshot.Groups[gi].Name)
	}
	if !reflect.DeepEqual(visible, []string{"AUTO"}) {
		t.Fatalf("following another global reference mixed in earlier groups: %v", visible)
	}
	if !updateProxyFrame(&m, func(frame *proxies.Frame) bool { return frame.Back() }) || m.proxies.ActiveGroup != "PROXY" || !m.proxyFrame().ExpandedGroup("GLOBAL") || !m.proxyFrame().ExpandedGroup("PROXY") || m.proxyFrame().ExpandedGroup("AUTO") {
		t.Fatalf("return did not restore the previous global reference level: active=%s expanded=%+v", m.proxies.ActiveGroup, m.proxies.Expanded)
	}
	if !updateProxyFrame(&m, func(frame *proxies.Frame) bool { return frame.Back() }) || m.proxies.ActiveGroup != "GLOBAL" || !m.proxyFrame().ExpandedGroup("GLOBAL") || m.proxyFrame().ExpandedGroup("PROXY") {
		t.Fatalf("second return did not restore the global origin: active=%s expanded=%+v", m.proxies.ActiveGroup, m.proxies.Expanded)
	}
}

func TestHiddenGroupsLeaveDirectoriesButStayReachable(t *testing.T) {
	for _, width := range []int{160, 80} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, _ := proxiesModel(t, width, 45)
			defer m.stopRuntime()
			hide := func(name string) int {
				for i := range m.snapshot.Groups {
					if m.snapshot.Groups[i].Name == name {
						m.snapshot.Groups[i].Hidden = true
						return i
					}
				}
				t.Fatalf("missing fixture group %s", name)
				return -1
			}
			hidden := hide("AUTO")
			hide("GLOBAL")
			m.proxies.ActiveGroup = ""
			m.syncProxies()
			m.layout()
			for _, index := range m.proxyFrame().VisibleGroups() {
				if index == hidden {
					t.Fatal("the directory listed a hidden group")
				}
			}
			for _, item := range m.overviewFrame().RuleGroupSelect().Items {
				if item.ID == "AUTO" {
					t.Fatal("the overview picker listed a hidden group")
				}
			}
			// A selection made before the group was hidden falls back to a listed one.
			m.overview.Group = "AUTO"
			if index, _ := m.overviewFrame().RouteGroup(); index < 0 || index == hidden {
				t.Fatalf("overview displays hidden group %d", index)
			}
			// References and rule links still open the group, and Esc leaves it.
			frame := m.proxyFrame()
			frame.OpenLink(hidden, true)
			if visible := frame.VisibleGroups(); len(visible) != 1 || visible[0] != hidden {
				t.Fatalf("a rule link did not open the hidden group: %v", visible)
			}
			frame.Back()
			if visible := frame.VisibleGroups(); len(visible) == 0 || slices.Contains(visible, hidden) {
				t.Fatalf("leaving the hidden group kept it listed: %v", visible)
			}
			m.snapshot.Mode.Actual = "global"
			if len(m.proxyFrame().VisibleGroups()) != 1 {
				t.Fatal("global mode lost its only group")
			}
		})
	}
}
