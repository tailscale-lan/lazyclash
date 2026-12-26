package proxies

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
)

func (m *Frame) Hints() shortcuts.Hints {
	tr := m.tr
	if m.Focus == "proxies.profiles" {
		return shortcuts.Legend(m.actionHelp(tr("proxies.open_profiles")))
	}
	if m.Focus == "proxies.retry" && (!m.Ready() || m.MembersNeedRetry()) {
		return shortcuts.Legend(m.actionHelp(tr("empty.retry")))
	}
	if m.CoreIdle {
		return shortcuts.Legend(tr("navigation.hints.back"))
	}
	if strings.HasPrefix(m.Focus, "mode.") && m.ModeControl().Enabled(m.Focus) {
		return shortcuts.Legend(tr("navigation.overview.modeChoice"))
	}
	if m.Direct() || !m.Ready() {
		return shortcuts.Legend(tr("navigation.proxies.directBrowse"))
	}
	if m.Model.Editing {
		return shortcuts.Legend(tr("navigation.proxies.searching"))
	}
	compactHeader := m.compactMemberHeader(m.BodyWidth)
	backHint := tr("navigation.proxies.backKey")
	if m.SearchVisible() {
		backHint = tr("navigation.proxies.endSearchKey")
	} else if !compactHeader && len(m.Model.History) == 0 && m.escapeClosesGroup() {
		backHint = tr("navigation.proxies.collapseKey")
	}
	control := ""
	switch m.Focus {
	case "proxies.back":
		control = "back"
	case "proxies.directory":
		control = "directory"
	case "proxies.collapse_all":
		control = "collapseAll"
	case "proxies.search":
		control = "search"
	case "proxies.clear":
		control = "clear"
	}
	_, group, node, ok := m.AtFocus()
	for prefix, action := range map[string]string{
		"proxies.delay.": "testNode", "proxies.sort.": "sort", "proxies.test.": "testGroup", LocatePrefix: "locate",
	} {
		if strings.HasPrefix(m.Focus, prefix) {
			control = action
		}
	}
	var testHints shortcuts.Hints
	nodeTest := ok && node != "" && m.NodeHasTestAction(group.Name, node)
	if nodeTest {
		testHints.Add(shortcuts.TestNode, tr("navigation.proxies.testNodeKey"))
	}
	if ok && IsGroupFocus(m.Focus) {
		switch {
		case m.GroupTesting(group.Name):
			testHints.Add(shortcuts.TestGroup, tr("navigation.proxies.cancelTestKey"))
			if control == "testGroup" {
				control = "cancelTest"
			}
		case m.groupHasTestAction(group):
			testHints.Add(shortcuts.TestGroup, tr("navigation.proxies.testKey"))
		case control == "testGroup":
			control = ""
		}
	}
	if control == "testNode" && !nodeTest {
		control = ""
	}
	if control != "" {
		hint := tr("navigation.proxies.control", tr("navigation.proxies.action."+control), backHint)
		return append(shortcuts.Legend(hint), testHints...)
	}
	var hints shortcuts.Hints
	if ok && strings.HasPrefix(m.Focus, "group.") && (compactHeader || len(m.Model.History) == 0) {
		action := "expand"
		if compactHeader {
			action = "back"
		} else if m.ExpandedGroup(group.Name) {
			action = "collapse"
			if m.Narrow() {
				action = "directory"
			}
		}
		hints.Add(shortcuts.Activate, tr("navigation.proxies.action."+action))
	} else if ok && node != "" && strings.HasPrefix(m.Focus, "node.") {
		_, reference := m.Reference(group.Name, node)
		if group.Selectable() && group.Now != node {
			action := "selectNode"
			if reference {
				action = "select"
			}
			hints.Add(shortcuts.Activate, tr("navigation.proxies.action."+action))
		}
		if reference && m.canBrowseReference(group.Name, node) {
			hints.Add(shortcuts.OpenGroup, tr("navigation.proxies.openKey"))
		}
	}
	if len(m.VisibleGroups()) == 0 {
		return shortcuts.Legend(tr("navigation.proxies.emptyBrowse", backHint))
	}
	hints.Group(tr("navigation.proxies.listBrowse"))
	if ok && IsGroupFocus(m.Focus) && m.visibleCurrentMember(group) >= 0 {
		hints.Add(shortcuts.Locate, tr("navigation.proxies.locateKey"))
	}
	if ok && node != "" && m.Grid(m.BodyWidth).Columns > 1 && len(m.Members(group)) > 1 {
		hints.Group(tr("navigation.proxies.columnsKey"))
	}
	hints = append(hints, testHints...)
	if ok && m.Sortable(group) {
		hints.Add(shortcuts.Sort, tr("navigation.proxies.sortKey"))
	}
	hints.Add(shortcuts.Back, backHint)
	return hints
}

func (m *Frame) groupHasTestAction(group controller.Group) bool {
	if m.DelayBackend == nil {
		return false
	}
	directory := m.Model.Latency.Directory
	return directory != nil && len(directory.Group(group.Name)) > 0
}

func (m *Frame) NodeHasTestAction(group, node string) bool {
	if m.DelayBackend == nil {
		return false
	}
	target, ok := m.DelayTarget(group, node)
	return ok && m.Model.Latency.Interactive[target.Key()] == 0 && m.NodeTestState(group, node) != "testing"
}
