package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Keep the directory that supplied the visible options until the user decides.
// A subsequent snapshot may reuse the same names for a different provider.
type routeMemberMenu struct {
	group     controller.Group
	directory app.Snapshot
}

func isRoutePicker(id string) bool {
	return id == overview.RouteGroupID || id == overview.RouteMemberID
}

func (m *Model) routeMenuOpen() bool {
	return m.menu.IsOpen() && isRoutePicker(m.menu.Anchor().ID)
}

func (m *Model) openRouteMembers() {
	if m.menu.IsOpen() || !m.pageSelectionMenuAvailable("overview") {
		return
	}
	group, ok := m.overviewFrame().MemberGroup()
	proxies := m.proxyFrame()
	if !ok || !proxies.Ready() {
		return
	}
	control := widget.Select{
		Value: group.Now, Layout: widget.SelectInline,
		SearchPlaceholder: m.tr("proxies.search_group_placeholder"),
		NoMatches:         m.tr("proxies.search_no_members_match"),
	}
	seen := make(map[string]bool, len(group.All))
	for _, node := range group.All {
		if seen[node] || layout.Clean(node) == "" {
			continue
		}
		seen[node] = true
		control.Items = append(control.Items, widget.MenuItem{
			ID: node, Label: node, Suffix: proxies.CachedDelayLabel(group.Name, node),
		})
	}
	if len(control.Items) > 1 && m.openPageSelectionMenu("overview", overview.RouteMemberID, control) {
		m.routeMembers = &routeMemberMenu{group: group, directory: m.snapshot}
	}
}

func (m *Model) routeMembersCurrent() bool {
	saved := m.routeMembers
	if saved == nil || !m.pageSelectionMenuAvailable("overview") || !m.proxyFrame().Ready() {
		return false
	}
	group, ok := m.overviewFrame().MemberGroup()
	return ok && saved.directory.Source == m.snapshot.Source && saved.directory.Generation == m.snapshot.Generation &&
		saved.directory.Applied == m.snapshot.Applied && group.Name == saved.group.Name &&
		group.Now == saved.group.Now && slices.Equal(group.All, saved.group.All)
}

func (m *Model) applyRouteMember(result widget.MenuResult) tea.Cmd {
	if !result.Closed {
		return nil
	}
	m.hover = ""
	saved := m.routeMembers
	valid := m.routeMembersCurrent()
	m.routeMembers = nil
	if !valid {
		return nil
	}
	m.revealOverviewGroupSelection()
	if result.Action == "" || result.Action == saved.group.Now {
		return nil
	}
	if saved.directory.ProxySelection(saved.group.Name, result.Action) != m.snapshot.ProxySelection(saved.group.Name, result.Action) {
		m.failure = m.tr("diagnostic.runtime.selectionChanged")
		return nil
	}
	return m.submitProxyMember(saved.group, result.Action)
}
