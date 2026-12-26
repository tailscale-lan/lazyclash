package rules

import "github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"

func (m View) Hints() shortcuts.Hints {
	tr, focus := m.Locale.T, m.Controls.Focus
	if m.Editing {
		return shortcuts.Legend(tr("navigation.rules.searching"))
	}
	if focus == "rules.empty.clear" {
		return shortcuts.Legend(tr("empty.rules.clear_hint"))
	}
	var h shortcuts.Hints
	list := m.List(m.Idle)
	if len(list.Rows) == 0 {
		if focus == "rules.retry" {
			h.Add(shortcuts.Activate, tr("rules.retry_label"))
		}
		h.Group(tr("navigation.rules.empty"))
		return h
	}
	if index, found := list.Positions[focus]; found {
		rule := list.Rows[index]
		if m.Expanded == Identity(rule) {
			h.Add(shortcuts.Activate, tr("navigation.rules.collapse"))
		} else if m.CanExpand(rule) {
			h.Add(shortcuts.Activate, tr("navigation.rules.expand"))
		}
		if m.CanOpenProxy != nil && m.CanOpenProxy(rule.Proxy) {
			h.Add(shortcuts.RuleTarget, tr("navigation.rules.open_proxy"))
		}
	}
	h.Group(tr("navigation.rules"))
	return h
}
