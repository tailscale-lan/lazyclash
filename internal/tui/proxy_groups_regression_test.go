package tui

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestProxiesSourceAndModeChangesResetCycleSort(t *testing.T) {
	for _, change := range []string{"source", "mode"} {
		t.Run(change, func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 70)
			moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup("AUTO") })
			m.focus = "group.1"
			m, _ = update(m, key("s"))
			if m.proxyFrame().SortOrder("AUTO") != "name" || len(m.proxies.Expanded) != 2 {
				t.Fatal("fixture did not cycle the second expanded group to name order")
			}
			if change == "source" {
				m.snapshot.Service.PID++
			} else {
				m.snapshot.Mode.Actual = "global"
			}
			m.syncProxies()
			if m.proxyFrame().HasExpandedGroups() || m.proxies.ActiveGroup != "" || m.proxyFrame().SortOrder("AUTO") != "default" {
				t.Fatalf("proxy context change retained the previous context: expanded=%v active=%s sorts=%v", m.proxies.Expanded, m.proxies.ActiveGroup, m.proxies.Sorts)
			}
		})
	}
}

func TestProxiesContextResetPreservesOtherActionMenus(t *testing.T) {
	for _, change := range []string{"source", "mode"} {
		t.Run(change, func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 70)
			m.menu.Show([]widget.MenuItem{{ID: "ordinary", Label: "Ordinary action"}}, 0, 0)
			if change == "source" {
				m.snapshot.Service.PID++
			} else {
				m.snapshot.Mode.Actual = "global"
			}
			m.syncProxies()
			if !m.menu.IsOpen() {
				t.Fatal("proxy state cleanup dismissed an unrelated action menu")
			}
		})
	}
}

func TestProxiesScopedHeaderActionsNavigateFromTheirOwnGroup(t *testing.T) {
	for _, kind := range []string{"test", "sort"} {
		for _, direction := range []string{"up", "down"} {
			t.Run(kind+"/"+direction, func(t *testing.T) {
				m, _ := proxiesModel(t, 160, 70)
				moveProxyFrame(&m, func(frame *proxies.Frame) { frame.ExpandGroup("AUTO") })
				m.focus = "group.1"
				if kind == "sort" {
					moveProxyFrame(&m, func(frame *proxies.Frame) { frame.Sort("name") })
				}
				m.focus = fmt.Sprintf("proxies.%s.1", kind)
				m.layout()
				want := "node.1.0"
				key := tea.KeyDown
				if direction == "up" {
					columns := m.proxyFrame().Grid(dashboardBodyWidth(m.dashboardOptions())).Columns
					lastRow := (len(m.snapshot.Groups[0].All) - 1) / columns * columns
					want = fmt.Sprintf("node.0.%d", lastRow)
					key = tea.KeyUp
				}
				m, _ = update(m, special(key))
				assertFocus(t, m, want)
			})
		}
	}
}
