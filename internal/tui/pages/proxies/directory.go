package proxies

import (
	"cmp"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/internal/proxyroute"
)

func (m *Frame) Ready() bool {
	state := m.CoreState
	return m.Model.DirectoryReturn == nil && state == "" && m.SnapshotReady && !m.SnapshotStale && m.Snapshot.Installed && m.Snapshot.Service.Active && m.Snapshot.ServiceError == "" && m.Snapshot.APIError == ""
}
func (m *Frame) MembersNeedRetry() bool {
	mode := m.Snapshot.Mode.Actual
	return m.Snapshot.ProxyMembersDiagnostic != nil && (mode == "rule" || mode == "global") &&
		m.Ready() && m.groupsForMode() > 0
}
func (m *Frame) Direct() bool { return m.Snapshot.Mode.Actual == "direct" }
func (m *Frame) Narrow() bool { return m.Width < m.WideWidth }
func (m *Frame) ExpandedGroup(name string) bool {
	if name == "" {
		return false
	}
	if group := m.SearchGroup(); group != "" {
		return group == name
	}
	if m.Narrow() {
		return m.Model.ActiveGroup == name
	}
	if m.Query() != "" {
		return !m.Model.SearchCollapsed[name]
	}
	return m.Model.Expanded[name]
}
func (m *Frame) ExpandGroup(name string) {
	if m.Direct() {
		return
	}
	if m.Model.Expanded == nil {
		m.Model.Expanded = make(map[string]bool)
	}
	if !m.Narrow() && m.Query() != "" {
		delete(m.Model.SearchCollapsed, name)
	} else {
		m.Model.Expanded[name] = true
	}
	m.Model.ActiveGroup = name
}
func (m *Frame) HasExpandedGroups() bool {
	if m.SearchGroup() != "" {
		return true
	}
	if len(m.Model.History) > 0 || m.Narrow() {
		return m.Model.ActiveGroup != ""
	}
	if m.Query() != "" {
		for _, index := range m.VisibleGroups() {
			if !m.Model.SearchCollapsed[m.Snapshot.Groups[index].Name] {
				return true
			}
		}
		return false
	}
	return len(m.Model.Expanded) > 0
}
func (m *Frame) SortOrder(group string) string {
	if order := m.Model.Sorts[group]; order != "" {
		return order
	}
	return "default"
}
func (m *Frame) Sortable(g controller.Group) bool {
	query := m.Query()
	if m.searchIncludesGroup(query, g) {
		return len(g.All) > 1
	}
	found := false
	for _, node := range g.All {
		if m.SearchMatchesNode(query, g.Name, node) {
			if found {
				return true
			}
			found = true
		}
	}
	return false
}
func cloneProxyExpansion(expanded map[string]bool) map[string]bool {
	copy := make(map[string]bool, len(expanded))
	for group, open := range expanded {
		if open {
			copy[group] = true
		}
	}
	return copy
}
func (m *Frame) Group(name string) (int, controller.Group, bool) {
	return proxyroute.Group(&m.Snapshot, name)
}

func (m *Frame) AtFocus() (int, controller.Group, string, bool) {
	if m.Direct() {
		return 0, controller.Group{}, "", false
	}
	return m.focusedGroup()
}

// Locations retain their identity while Direct temporarily hides the groups.
func (m *Frame) focusedGroup() (int, controller.Group, string, bool) {
	var gi, ni int
	nodeFocus := CardFocus(m.Focus)
	if _, err := fmt.Sscanf(nodeFocus, "node.%d.%d", &gi, &ni); err == nil && gi >= 0 && gi < len(m.Snapshot.Groups) {
		g := m.Snapshot.Groups[gi]
		if ni >= 0 && ni < len(g.All) {
			return gi, g, g.All[ni], true
		}
	}
	if index, ok := strings.CutPrefix(m.Focus, cmp.Or(GroupActionPrefix(m.Focus), "group.")); ok {
		gi, err := strconv.Atoi(index)
		if err == nil && gi >= 0 && gi < len(m.Snapshot.Groups) {
			return gi, m.Snapshot.Groups[gi], "", true
		}
	}
	gi, g, ok := m.Group(m.Model.ActiveGroup)
	return gi, g, "", ok
}

func GroupActionPrefix(id string) string {
	for _, prefix := range []string{LocatePrefix, "proxies.sort.", "proxies.test."} {
		if strings.HasPrefix(id, prefix) {
			return prefix
		}
	}
	return ""
}

func IsGroupFocus(id string) bool {
	return strings.HasPrefix(id, "group.") || strings.HasPrefix(id, "node.") || CardFocus(id) != id || GroupActionPrefix(id) != ""
}

func listFocus(id string) string {
	if prefix := GroupActionPrefix(id); prefix != "" {
		return "group." + strings.TrimPrefix(id, prefix)
	}
	return CardFocus(id)
}

func CardFocus(id string) string {
	for _, prefix := range []string{"proxies.reference.", "proxies.delay."} {
		if index, ok := strings.CutPrefix(id, prefix); ok {
			return "node." + index
		}
	}
	return id
}
func (m *Frame) member(group, node string) (controller.ProxyMember, bool) {
	return m.Snapshot.ProxyMembers.Lookup(m.Snapshot.Proxies, group, node)
}

func (m *Frame) Reference(group, node string) (controller.Group, bool) {
	return proxyroute.Reference(&m.Snapshot, group, node)
}

func (m *Frame) ReferenceInPath(group, node string) bool {
	return group == node || slices.ContainsFunc(m.Model.History, func(loc Location) bool {
		return !loc.RuleLinkReturn && loc.Group == node
	})
}

func (m *Frame) canBrowseReference(group, node string) bool {
	_, exists := m.Reference(group, node)
	return exists && !m.ReferenceInPath(group, node)
}

func (m *Frame) GroupSummary(g controller.Group) (summary string, isMember bool) {
	path := proxyroute.Selected(&m.Snapshot, g)
	if path.Issue != "" {
		return m.tr(path.Issue), false
	}
	return path.Names[len(path.Names)-1], true
}

func (m *Frame) NodeMeta(group, node string) (metadata, currentMember string) {
	if g, ok := m.Reference(group, node); ok {
		prefix := m.GroupTypeLabel(g.Type) + " · "
		summary, isMember := m.GroupSummary(g)
		if isMember {
			return prefix, summary
		}
		return prefix + summary, ""
	}
	member, ok := m.member(group, node)
	if !ok {
		if _, overriding := m.Snapshot.ProxyMembers[group][node]; !overriding {
			switch node {
			case "DIRECT":
				return "Direct", ""
			case "REJECT", "REJECT-DROP":
				return "Reject", ""
			}
		}
		return m.tr("proxies.unknown_type"), ""
	}
	meta := member.Proxy.Type
	if member.Proxy.UDP {
		meta += " · UDP"
	}
	return meta, ""
}
func (m *Frame) GroupInMode(name string) bool {
	return (m.Snapshot.Mode.Actual == "global") == (name == "GLOBAL")
}

func (m *Frame) VisibleGroups() []int {
	return m.Groups(m.Query())
}

func (m *Frame) Groups(query string) []int {
	if m.Direct() {
		return nil
	}
	if group := m.MemberGroup(); group != "" {
		if index, _, ok := m.Group(group); ok {
			return []int{index}
		}
		return nil
	}
	var out []int
	for i, g := range m.Snapshot.Groups {
		if g.Listed() && m.GroupInMode(g.Name) && m.groupMatches(query, g) {
			out = append(out, i)
		}
	}
	return out
}
func (m *Frame) Members(g controller.Group) []int {
	indices := make([]int, 0, len(g.All))
	query := m.Query()
	all := m.searchIncludesGroup(query, g)
	for i, node := range g.All {
		if all || m.SearchMatchesNode(query, g.Name, node) {
			indices = append(indices, i)
		}
	}
	switch m.SortOrder(g.Name) {
	case "name":
		sort.SliceStable(indices, func(i, j int) bool { return g.All[indices[i]] < g.All[indices[j]] })
	case "delay":
		// Freeze the order on an explicit sort action. Incoming samples never move
		// a row under the cursor; newly discovered members append in core order.
		ranks := make(map[string]int)
		for i, name := range m.Model.Order[g.Name] {
			ranks[name] = i + 1
		}
		sort.SliceStable(indices, func(i, j int) bool {
			a, b := ranks[g.All[indices[i]]], ranks[g.All[indices[j]]]
			return a > 0 && (b == 0 || a < b)
		})
	}
	return indices
}
func (m *Frame) Sort(order string) {
	_, g, _, ok := m.AtFocus()
	if !ok {
		return
	}
	if m.Model.Sorts == nil {
		m.Model.Sorts = make(map[string]string)
	}
	m.Model.Sorts[g.Name] = order
	delete(m.Model.Order, g.Name)
	if order == "delay" {
		names := append([]string(nil), g.All...)
		type latencyOrder struct{ source, delay int }
		values := make(map[string]latencyOrder, len(names))
		for _, name := range names {
			result := m.Delay(g.Name, name).Result
			if result.State != "success" {
				values[name] = latencyOrder{source: 2}
				continue
			}
			// The controller's generic history does not identify the test URL.
			// Keep comparable manual observations ahead of historical samples.
			source := 1
			if target, ok := m.DelayTarget(g.Name, name); ok {
				if _, measured := m.Model.Latency.Samples[target.Key()]; measured {
					source = 0
				}
			}
			values[name] = latencyOrder{source: source, delay: result.Delay}
		}
		sort.SliceStable(names, func(i, j int) bool {
			a, b := values[names[i]], values[names[j]]
			return a.source < b.source || a.source == b.source && a.delay < b.delay
		})
		m.Model.Order[g.Name] = names
	}
	m.revealFocus()
}
func (m *Frame) CycleSort() {
	if !m.Ready() || m.MenuOpen || m.Busy || m.Quitting {
		return
	}
	_, g, _, ok := m.AtFocus()
	if !ok || !m.Sortable(g) {
		return
	}
	switch m.SortOrder(g.Name) {
	case "name":
		m.Sort("delay")
	case "delay":
		m.Sort("default")
	default:
		m.Sort("name")
	}
}
