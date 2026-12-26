package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestOverviewRuleGroupMenuOnlyChangesTheDisplayedGroup(t *testing.T) {
	for _, entry := range []string{"keyboard", "mouse"} {
		t.Run(entry, func(t *testing.T) {
			m, backend := proxiesModel(t, 160, 45)
			defer m.stopRuntime()
			m.navigate("overview")
			m.focus = overview.RouteGroupID
			m.revealContentFocus()
			m.layout()
			if entry == "mouse" {
				m, _ = clickTarget(t, m, overview.RouteGroupID)
			} else {
				m, _ = update(m, special(tea.KeyEnter))
			}
			if !m.menu.SelectOpen(overview.RouteGroupID) || m.menu.Items()[m.menu.SelectedIndex()].ID != "PROXY" {
				t.Fatal("the group menu did not open on the displayed group")
			}
			for _, item := range m.menu.Items() {
				if item.ID == "GLOBAL" {
					t.Fatal("the rule group menu included GLOBAL")
				}
			}
			m, _ = update(m, special(tea.KeyDown))
			if m.menu.Items()[m.menu.SelectedIndex()].ID != "AUTO" || m.overview.Group != "" {
				t.Fatal("browsing the menu committed a group prematurely")
			}
			if entry == "mouse" {
				m, _ = update(m, menuMouse(m.menu, m.menu.SelectedIndex(), tea.MouseLeft))
			} else {
				m, _ = update(m, special(tea.KeyEnter))
			}
			if m.menu.IsOpen() || m.focus != overview.RouteGroupID || m.overview.Group != "AUTO" ||
				m.navigationOptions().SelectedGroup != "AUTO" || !strings.Contains(m.screen, "HK 02") {
				t.Fatal("choosing a group did not update the overview and restore focus")
			}
			if m.busy || m.proxies.ActiveGroup != "PROXY" || backend.selections != 0 || backend.modes != 0 {
				t.Fatal("inspecting a group changed proxy browsing or wrote to the core")
			}
			m, _ = update(m, special(tea.KeyEnter), special(tea.KeyDown), special(tea.KeyEscape))
			if m.menu.IsOpen() || m.focus != overview.RouteGroupID || m.overview.Group != "AUTO" {
				t.Fatal("cancelling the menu changed the displayed group or lost focus")
			}
		})
	}
}

func TestOverviewRuleGroupMenuReconcilesSnapshots(t *testing.T) {
	m, _ := proxiesModel(t, 160, 45)
	defer m.stopRuntime()
	m.navigate("overview")
	m.focus, m.overview.Group = overview.RouteGroupID, "AUTO"
	m.revealContentFocus()
	m.layout()
	m, _ = update(m, special(tea.KeyEnter), special(tea.KeyDown))
	if !m.menu.IsOpen() || m.menu.Items()[m.menu.SelectedIndex()].ID != "ChatGPT" {
		t.Fatal("missing pending group")
	}
	refresh := func() {
		m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: m.snapshot})
	}
	// Reorder existing groups with another snapshot while the menu is open.
	m.snapshot.Groups = slices.Clone(m.snapshot.Groups)
	slices.Reverse(m.snapshot.Groups)
	refresh()
	if !m.menu.IsOpen() || m.menu.Items()[m.menu.SelectedIndex()].ID != "ChatGPT" || m.overview.Group != "AUTO" {
		t.Fatal("refresh moved or committed the pending choice")
	}
	m.snapshot.Mode.Actual = "global"
	refresh()
	if m.menu.IsOpen() || m.focus != "overview.card.dashboard.control.routingMode" || hasAction(m.contentTargets(), overview.RouteGroupID) {
		t.Fatal("a mode change retained the rule group's control")
	}
	m.snapshot.Mode.Actual = "rule"
	refresh()
	if m.navigationOptions().SelectedGroup != "AUTO" || !hasAction(m.contentTargets(), overview.RouteGroupID) {
		t.Fatal("returning to rule mode lost the chosen group")
	}
	m.focus = overview.RouteGroupID
	m.revealContentFocus()
	m.layout()
	m, _ = update(m, special(tea.KeyEnter))
	m.snapshot.Applied = "other-profile"
	refresh()
	if m.menu.IsOpen() || m.overview.Group != "" || m.overviewFrame().RuleGroupSelect().Value != "CHAIN" {
		t.Fatal("switching profile retained the previous profile's group or open menu")
	}
	m.overview.Group = "AUTO"
	m.snapshot.Groups = []controller.Group{{Name: "PROXY", Type: "Selector", Now: "DIRECT"}}
	refresh()
	if m.overview.Group != "" || hasAction(m.contentTargets(), overview.RouteGroupID) {
		t.Fatal("a removed group or a single-option selector survived the refresh")
	}
}

func TestOverviewRuleGroupMenuRevealsTheEndOfTheRoute(t *testing.T) {
	m, _ := proxiesModel(t, 40, 16)
	defer m.stopRuntime()
	m.snapshot.Groups = []controller.Group{
		{Name: "PROXY", Type: "Selector", Now: "DIRECT"},
		{Name: "Video streaming", Type: "Selector", Now: "Automatic selection"},
		{Name: "Automatic selection", Type: "URLTest", Now: "Hong Kong main endpoint"},
	}
	m.navigate("overview")
	m.focus = overview.RouteGroupID
	m.scroll = 0
	m.revealContentFocus()
	m.layout()
	start := m.scroll
	m, _ = update(m, special(tea.KeyEnter), special(tea.KeyDown), special(tea.KeyEnter))
	if m.menu.IsOpen() || m.focus != overview.RouteGroupID || m.scroll <= start || !strings.Contains(m.screen, "Hong Kong main endpoint") {
		t.Fatalf("the selected route did not scroll into view: %s", m.screen)
	}
	findTarget(t, m, overview.RouteGroupID)
	start = m.scroll
	m, _ = update(m, special(tea.KeyEnter), special(tea.KeyUp), special(tea.KeyEnter))
	if m.overview.Group != "PROXY" || m.scroll != start {
		t.Fatal("selecting an already visible shorter route moved the viewport")
	}
}

func TestOverviewRuleGroupMenuKeepsItsTriggerAndEndpointOnVeryLongRoutes(t *testing.T) {
	m, _ := proxiesModel(t, 40, 16)
	defer m.stopRuntime()
	m.snapshot.Groups = []controller.Group{{Name: "PROXY", Type: "Selector", Now: "DIRECT"}}
	name := func(i int) string { return fmt.Sprintf("Long route group %02d", i) }
	for i := range 24 {
		m.snapshot.Groups = append(m.snapshot.Groups, controller.Group{Name: name(i), Type: "Selector", Now: name(i + 1)})
	}
	m.snapshot.Groups[len(m.snapshot.Groups)-1].Now = "Last endpoint"
	m.navigate("overview")
	m.focus = overview.RouteGroupID
	m.revealContentFocus()
	m.layout()
	m, _ = update(m, special(tea.KeyEnter), special(tea.KeyDown), special(tea.KeyEnter))
	if !strings.Contains(m.screen, "Last endpoint") || !strings.Contains(ansi.Strip(m.screen), "… →") || !hasAction(m.targets, overview.RouteGroupID) {
		t.Fatalf("long route pushed its endpoint or trigger out of view:\n%s", ansi.Strip(m.screen))
	}
	m, _ = update(m, special(tea.KeyEnter))
	if !m.menu.SelectOpen(overview.RouteGroupID) || m.menu.Items()[m.menu.SelectedIndex()].ID != name(0) {
		t.Fatal("Enter did not immediately reopen the visible group selector")
	}
	m, _ = update(m, special(tea.KeyDown), special(tea.KeyEscape))
	if m.menu.IsOpen() || m.overview.Group != name(0) || !strings.Contains(m.screen, "Last endpoint") {
		t.Fatal("Escape did not restore the previously chosen route summary")
	}
}

func TestOverviewRuleGroupPopupFollowsItsExpandedTrigger(t *testing.T) {
	for _, width := range []int{40, 120, 160} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, backend := proxiesModel(t, width, 24)
			defer m.stopRuntime()
			m.navigate("overview")
			m.focus = overview.RouteGroupID
			m.revealContentFocus()
			m.layout()
			for _, arrow := range []rune{tea.KeyDown, tea.KeyUp} {
				m, _ = update(m, special(arrow))
				for _, size := range [][2]int{{width, 24}, {40, 16}, {width, 24}} {
					m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					if !m.menu.SelectOpen(overview.RouteGroupID) || strings.Contains(m.screen, "HK 02") {
						t.Fatal("expanded picker should keep showing group names and hide the selected route")
					}
					anchor, popup := findTarget(t, m, overview.RouteGroupID), m.menu.Bounds()
					diff := 2*(popup.X-anchor.X) + popup.W - anchor.W
					if diff < -1 || diff > 1 ||
						popup.X < 0 || popup.X+popup.W > m.width || popup.Y < 0 || popup.Y+popup.H > dashboardContentBottom(m.dashboardOptions()) {
						t.Fatalf("misplaced popup %+v for trigger %+v after resize to %v", popup, anchor, size)
					}
					rowY := m.menu.OptionRegion(m.menu.SelectedIndex()).Y
					row := ansi.Cut(strings.Split(m.screen, "\n")[rowY], popup.X, popup.X+popup.W)
					if visible := ansi.Strip(row); !strings.Contains(visible, "› PROXY") || !strings.Contains(visible, "✓") {
						t.Fatalf("selected group is missing its cursor or check: %q", visible)
					}
					if !strings.Contains(row, theme.Render("›", theme.Focus, theme.SelectionBackground, false)) {
						t.Fatalf("selected group is missing its focus-colored cursor: %q", row)
					}
				}
				m, _ = update(m, special(tea.KeyEscape))
				if m.menu.IsOpen() || m.focus != overview.RouteGroupID || !strings.Contains(m.screen, "HK 02") || backend.selections != 0 {
					t.Fatal("Escape should restore the route without changing its selection")
				}
			}
		})
	}
}

func TestOverviewProxyLinkOpensTheDisplayedSourceGroup(t *testing.T) {
	for _, width := range []int{40, 160} {
		for _, tc := range []struct {
			name, mode, selected, group, member string
		}{
			{"nested selection", "rule", "ChatGPT", "ChatGPT", "Japan"},
			{"default directory group", "rule", "", "AUTO", "HK 02"},
			{"global selection", "global", "ChatGPT", "GLOBAL", "PROXY"},
		} {
			t.Run(fmt.Sprintf("%s/%d", tc.name, width), func(t *testing.T) {
				m, backend := proxiesModel(t, width, 32)
				defer m.stopRuntime()
				m.navigate("overview")
				m.snapshot.Mode.Actual, m.overview.Group = tc.mode, tc.selected
				m.syncProxies()
				// The first rule group in directory order is deliberately not PROXY.
				m.snapshot.Groups = slices.Clone(m.snapshot.Groups)
				m.snapshot.Groups[0], m.snapshot.Groups[1] = m.snapshot.Groups[1], m.snapshot.Groups[0]
				setProxyTestGroup(&m, "")
				focusControl(&m, "card.proxies")
				if width == 40 {
					m, _ = clickTarget(t, m, "card.proxies")
				} else {
					m, _ = update(m, special(tea.KeyEnter))
				}
				_, group, member, ok := m.proxyFrame().AtFocus()
				if m.page != "proxies" || !ok || group.Name != tc.group || member != tc.member || !m.proxyFrame().ExpandedGroup(tc.group) {
					t.Fatalf("link opened %q/%q at %q, want %q/%q", group.Name, member, m.focus, tc.group, tc.member)
				}
				findTarget(t, m, m.focus)
				if m.busy || backend.selections != 0 || backend.modes != 0 || group.Now != tc.member {
					t.Fatal("opening the group changed the observed selection or started a write")
				}
			})
		}
	}
}

func TestOverviewGroupContextOnlyAppliesToItsLinkWithAnObservedGroup(t *testing.T) {
	for _, tc := range []struct{ name, mode, entry string }{
		{"proxy page shortcut", "rule", "shortcut"},
		{"unobserved routing mode", "", "link"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, backend := proxiesModel(t, 160, 45)
			defer m.stopRuntime()
			m.snapshot.Mode.Actual = tc.mode
			m.syncProxies()
			// Remember a member distinct from both the displayed group and PROXY.Now.
			setProxyTestGroup(&m, "PROXY")
			m.focus = "node.0.1"
			m.layout()
			m.navigate("overview")
			m.overview.Group = "ChatGPT"
			if tc.entry == "shortcut" {
				m, _ = update(m, key("2"))
			} else {
				focusControl(&m, "card.proxies")
				m, _ = update(m, special(tea.KeyEnter))
			}
			_, group, member, ok := m.proxyFrame().AtFocus()
			if m.page != "proxies" || !ok || group.Name != "PROXY" || member != "HK 01" || m.busy || backend.selections != 0 || backend.modes != 0 {
				t.Fatalf("ordinary navigation lost the remembered member: group %q, member %q, focus %q", group.Name, member, m.focus)
			}
		})
	}
}
