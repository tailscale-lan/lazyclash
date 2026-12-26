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
)

func overviewMemberFixture(t *testing.T, width, height int) (Model, *proxiesPTYBackend) {
	t.Helper()
	m, b := proxiesModel(t, width, height)
	m.navigate("overview")
	m.focus = overview.RouteMemberID
	m.revealContentFocus()
	m.layout()
	return m, b
}

func TestOverviewMemberSwitch(t *testing.T) {
	for _, size := range [][2]int{{40, 16}, {80, 24}, {120, 32}, {160, 45}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m, b := overviewMemberFixture(t, size[0], size[1])
			defer m.stopRuntime()
			trigger := findTarget(t, m, overview.RouteMemberID)
			text := ansi.Strip(ansi.Cut(strings.Split(m.screen, "\n")[trigger.Y], trigger.X, trigger.X+trigger.W))
			if text != "AUTO ▾" || !strings.Contains(ansi.Strip(m.screen), "HK 02") {
				t.Fatalf("trigger should contain only the direct member, got %q:\n%s", text, ansi.Strip(m.screen))
			}
			mouse := size[0] == 80 || size[0] == 160
			if mouse {
				m, _ = click(m, trigger)
			} else {
				m, _ = update(m, special(tea.KeyEnter))
			}
			if !m.menu.SelectOpen(overview.RouteMemberID) || m.menu.SelectedItem().ID != "AUTO" || !m.menu.SelectedItem().Checked ||
				m.inputCursor() == nil || !slices.Contains(strings.Fields(ansi.Strip(m.screen)), "42") {
				t.Fatalf("missing checked member, search field or latency:\n%s", ansi.Strip(m.screen))
			}
			for _, letter := range []string{"j", "p"} {
				m, _ = update(m, key(letter))
			}
			if len(m.menu.Items()) != 1 || m.menu.SelectedItem().ID != "JP 01" || m.menu.SelectedItem().Suffix != "81" ||
				m.busy || b.selections != 0 || b.tests != 0 || b.modes != 0 {
				t.Fatalf("filter started an operation or lost the matching member: %+v", m.menu.Items())
			}
			var cmd tea.Cmd
			if mouse {
				m, cmd = update(m, menuMouse(m.menu, 0, tea.MouseLeft))
			} else {
				m, cmd = update(m, special(tea.KeyEnter))
			}
			if !m.busy || cmd == nil || m.menu.IsOpen() || m.proxies.PendingGroup != "PROXY" || m.proxies.PendingNode != "JP 01" ||
				m.snapshot.Groups[0].Now != "AUTO" || m.snapshot.Groups[1].Now != "HK 02" {
				t.Fatalf("wrong or optimistic selection: %s / %s\n%s", m.proxies.PendingGroup, m.proxies.PendingNode, ansi.Strip(m.screen))
			}
			m, _ = update(m, actionCmd(t, cmd)())
			if b.selections != 1 || b.tests != 0 || b.modes != 0 || m.snapshot.Groups[0].Now != "JP 01" ||
				m.snapshot.Groups[1].Now != "HK 02" || m.busy || m.page != "overview" ||
				m.focus != overview.RouteMemberID || !strings.Contains(ansi.Strip(m.screen), "JP 01 ▾") {
				t.Fatalf("selection did not return to the overview member: focus=%s calls=%d\n%s", m.focus, b.selections, ansi.Strip(m.screen))
			}
		})
	}
}

func TestOverviewMemberMenuFilteringAndCancel(t *testing.T) {
	m, b := overviewMemberFixture(t, 120, 32)
	defer m.stopRuntime()
	m, _ = update(m, special(tea.KeyDown), paste("not present"), special(tea.KeyEnter))
	if m.menu.SelectedIndex() != -1 || !m.menu.IsOpen() || !strings.Contains(ansi.Strip(m.screen), m.tr("proxies.search_no_members_match")) {
		t.Fatalf("empty search became actionable:\n%s", ansi.Strip(m.screen))
	}
	m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m, _ = update(m, paste("hk"), special(tea.KeyDown))
	if m.menu.SelectedItem().ID != "HK 02" || len(m.menu.Items()) != 2 {
		t.Fatalf("paste or arrow navigation did not filter: %+v", m.menu.Items())
	}
	for _, size := range [][2]int{{40, 16}, {160, 45}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		anchor := findTarget(t, m, overview.RouteMemberID)
		popup := m.menu.Bounds()
		if m.menu.SelectedItem().ID != "HK 02" || !m.menu.IsOpen() || m.inputCursor() == nil ||
			popup.X < 0 || popup.X+popup.W > m.width || popup.Y < 0 || popup.Y+popup.H > dashboardContentBottom(m.dashboardOptions()) ||
			m.menu.Anchor() != anchor {
			t.Fatalf("resizing lost or misplaced the filtered menu: %+v\n%s", popup, ansi.Strip(m.screen))
		}
	}
	m, _ = update(m, special(tea.KeyEscape), special(tea.KeyEnter))
	if len(m.menu.Items()) != 8 || !m.menu.SelectedItem().Checked {
		t.Fatalf("reopening retained stale filter: %+v", m.menu.Items())
	}
	m, _ = update(m, special(tea.KeyEnter))
	if b.selections != 0 || b.tests != 0 || m.menu.IsOpen() || m.busy || m.focus != overview.RouteMemberID {
		t.Fatal("cancel or selecting the current member caused a write")
	}
}

func TestOverviewMemberMenuRejectsStaleDirectory(t *testing.T) {
	for _, kind := range []string{"removed", "mode", "profile", "generation", "source", "selection", "automatic", "stopped", "stale", "provider"} {
		t.Run(kind, func(t *testing.T) {
			m, b := overviewMemberFixture(t, 120, 32)
			defer m.stopRuntime()
			m, _ = update(m, special(tea.KeyEnter), special(tea.KeyDown))
			if m.menu.SelectedItem().ID != "HK 01" {
				t.Fatal("missing pending option")
			}
			m.snapshot.Groups = slices.Clone(m.snapshot.Groups)
			g := &m.snapshot.Groups[0]
			switch kind {
			case "removed":
				g.All = slices.Delete(slices.Clone(g.All), 1, 2)
			case "mode":
				m.snapshot.Mode.Actual = "global"
			case "profile":
				m.snapshot.Applied = "other"
			case "generation":
				m.snapshot.Generation = "other"
			case "source":
				m.snapshot.Source.Installation = "other"
			case "selection":
				g.Now = "DIRECT"
			case "automatic":
				g.Type = "URLTest"
			case "stopped":
				m.snapshot.Service.Active = false
			case "stale":
				m.snapshotStale = true
			case "provider":
				m.snapshot.ProxyMembers = controller.ProxyMembers{"PROXY": {"HK 01": {Provider: "replacement", Proxy: controller.Proxy{Type: "Shadowsocks"}}}}
			}
			m.reconcileMenu()
			if kind == "provider" {
				m, _ = update(m, special(tea.KeyEnter))
			}
			if m.menu.IsOpen() || m.busy || b.selections != 0 || m.proxies.PendingNode != "" {
				t.Fatal("menu accepted or retained a choice from a previous directory")
			}
		})
	}
}

func TestOverviewMemberMenuUsesDisplayedGroupOnly(t *testing.T) {
	m, b := overviewMemberFixture(t, 120, 32)
	defer m.stopRuntime()
	for _, name := range []string{"AUTO", "BALANCE", "CHAIN", "EMPTY", "Hong Kong"} {
		m.overview.Group = name
		m.layout()
		m.activate(overview.RouteMemberID)
		if hasAction(m.contentTargets(), overview.RouteMemberID) || m.menu.IsOpen() || b.selections != 0 {
			t.Fatalf("%s unexpectedly allowed manual selection", name)
		}
	}
	m.overview.Group = "ChatGPT"
	m.focus = overview.RouteMemberID
	m.revealContentFocus()
	m.layout()
	m, _ = update(m, special(tea.KeyEnter))
	if m.menu.SelectedItem().ID != "Japan" {
		t.Fatal("did not target the shown group")
	}
	m, _ = update(m, paste("sg"))
	m, cmd := update(m, special(tea.KeyEnter))
	if m.proxies.PendingGroup != "ChatGPT" || m.proxies.PendingNode != "SG 01" {
		t.Fatal("edited a child group or the proxy page bookmark")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if m.overview.Group != "ChatGPT" || m.proxies.ActiveGroup != "PROXY" || b.selections != 1 || m.snapshot.Groups[2].Now != "SG 01" {
		t.Fatal("selection changed browsing context")
	}
	m.snapshot.Mode.Actual = "global"
	m.focus = overview.RouteMemberID
	m.layout()
	m, _ = update(m, special(tea.KeyEnter))
	if m.menu.SelectedItem().ID != "PROXY" || m.routeMembers.group.Name != "GLOBAL" || hasAction(m.contentTargets(), overview.RouteGroupID) {
		t.Fatal("global mode should expose only GLOBAL's member selector")
	}
}

func TestOverviewMemberUnconfirmedSwitchKeepsExistingChoice(t *testing.T) {
	for _, reject := range []bool{false, true} {
		t.Run(fmt.Sprint("reject=", reject), func(t *testing.T) {
			m, b := overviewMemberFixture(t, 120, 32)
			defer m.stopRuntime()
			if reject {
				// The provider removes HK 01 after the visible snapshot was delivered.
				b.snapshot.Groups[0].All = []string{"AUTO", "DIRECT"}
			} else {
				m.backend = &proxyUnconfirmedSelectionBackend{proxiesPTYBackend: b}
			}
			m, _ = update(m, special(tea.KeyEnter), special(tea.KeyDown))
			m, cmd := update(m, special(tea.KeyEnter))
			if !m.busy || m.proxies.PendingNode != "HK 01" {
				t.Fatal("no pending switch")
			}
			m, _ = update(m, actionCmd(t, cmd)())
			if m.busy || m.proxies.PendingNode != "" || m.menu.IsOpen() ||
				m.snapshot.Groups[0].Now != "AUTO" || b.selections != 0 ||
				m.failure == "" && !m.notification.warning || m.message == m.tr("model.node_selected") {
				t.Fatalf("unconfirmed selection reported success: failure=%s warning=%v message=%s", m.failure, m.notification.warning, m.message)
			}
		})
	}
}

func TestOverviewMemberTabAndStaleFocus(t *testing.T) {
	m, b := overviewMemberFixture(t, 80, 24)
	defer m.stopRuntime()
	m.focus = overview.RouteGroupID
	m.revealContentFocus()
	m.layout()
	m, _ = update(m, special(tea.KeyTab))
	if m.focus != overview.RouteMemberID {
		t.Fatalf("member is not the next tab stop: %s", m.focus)
	}
	m, _ = update(m, special(tea.KeyUp), key("q"))
	if m.quitting || !m.menu.IsOpen() {
		t.Fatal("search input ran a page command")
	}
	m, _ = update(m, shiftTab())
	if m.focus != overview.RouteGroupID || m.menu.IsOpen() || m.inputCursor() != nil || m.routeMembers != nil || b.selections != 0 {
		t.Fatalf("shift-tab did not return to the group: %s", m.focus)
	}
	m, _ = update(m, special(tea.KeyTab), special(tea.KeyEnter))
	m.snapshot.Groups = slices.Clone(m.snapshot.Groups)
	m.snapshot.Groups[0].Type = "URLTest"
	m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: m.snapshot})
	if m.menu.IsOpen() || m.focus != "overview.card.dashboard.control.routingMode" || hasAction(m.targets, overview.RouteMemberID) {
		t.Fatalf("a former selector kept its live action: %s", m.focus)
	}
}
