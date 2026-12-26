package tui

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/pages/rules"
)

// Keep this link separate from the proxy group's own reference stack. Esc
// still backs out of a nested group, search or expanded directory.
type ruleOrigin struct {
	number   int
	identity string
	source   rules.Source
}

const returnRuleID = "rules.return"

func (m *Model) returnRuleLabel() string {
	if m.page != "proxies" || m.ruleOrigin == nil {
		return ""
	}
	return m.tr("rules.return_label", m.ruleOrigin.number)
}

func (m *Model) returnToRule() {
	if m.ruleOrigin == nil || m.page != "proxies" || m.busy || m.quitting || m.inputLayer() != layerPage {
		return
	}
	m.navigate("rules")
}

// On return, check both the retained rows and the first new read. A reused
// row number must never open or expand a different rule. Any other destination
// ends the link, as does navigating away from the returned row during the read.
func (m *Model) checkRuleReturn(refreshed bool) {
	origin := m.ruleOrigin
	if origin == nil {
		return
	}
	m.ruleOrigin = nil
	if m.page != "rules" || refreshed && (m.rules.Editing || m.rules.Selected != origin.identity) {
		return
	}
	if !m.listsStale() && origin.source == rules.SourceOf(m.snapshot) {
		if _, exists := m.rules.List(m.coreListIdle()).Position(origin.identity); exists {
			if !refreshed {
				m.ruleOrigin = origin
			}
			return
		}
	}
	m.rules.Selected, m.rules.Expanded, m.rules.SelectedIndex = "", "", 0
	m.scroll = 0
	m.pageViews["rules"] = pageViewState{focus: "rules.search"}
	// A source change can clear the list before the new read finishes.
	// In that gap focus repair falls back to the page, losing the row ID.
	if refreshed && (m.focus == "content" || strings.HasPrefix(m.focus, "rule.")) {
		m.focus = "rules.search"
	}
	n := &m.notification
	n.nextOperation++
	n.Publish(notice.Item{Operation: n.nextOperation, Key: "rules.return_changed", Page: "rules", Kind: "info",
		Message: m.tr("rules.return_changed", origin.number), Remaining: notice.SuccessDuration}, -1)
}
