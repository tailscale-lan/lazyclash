package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	"github.com/nelvko/lazyclash/internal/tui/pages/rules"
	"github.com/nelvko/lazyclash/internal/tui/panels/providers"
)

func (m *Model) rulesView() rules.View {
	o := m.layoutOptions()
	g := dashboardGeometry(o)
	return m.ruleFrame(g.Width, g.Height, o.BodyTopRows)
}

func (m *Model) ruleFrame(width, height, fixedRows int) rules.View {
	empty, known := m.listEmptyState()
	// A toolbar-only frame does not need the proxy directory. Resolve it
	// once on the first visible target and never share it across frames.
	var directory *proxies.Frame
	return rules.View{
		Model: &m.rules, Locale: m.locale, Controls: m.searchControls(),
		Width: width, Height: height, FixedRows: fixedRows,
		Idle: m.coreListIdle(), Busy: m.busy, Quitting: m.quitting,
		CoreEmpty: empty, HasCoreEmpty: known,
		CanOpenProxy: func(name string) bool {
			if directory == nil {
				directory = m.proxyFrame()
			}
			_, ok := ruleProxyGroup(directory, name)
			return ok
		},
	}
}

func (m *Model) rulesVisible() bool {
	return m.page == "rules" && !m.providersOpen && !m.busy && !m.quitting && !m.network.Open && !m.wizard.Open && !m.downloads.Open && m.form == "" && m.ctx.Err() == nil
}

func (m *Model) syncRules() tea.Cmd {
	if m.listsStale() || !m.rulesVisible() {
		m.rules.Stop()
		return nil
	}
	return m.rules.Sync(m.ctx, rules.SourceOf(m.snapshot), m.backend.Rules)
}

func (m *Model) acceptRules(result rules.ReadResult) bool {
	if m.listsStale() {
		return false
	}
	accepted, changed := m.rules.Accept(result, rules.SourceOf(m.snapshot))
	if changed {
		m.listSourceChanged()
	} else if accepted {
		m.checkRuleReturn(true)
		m.reconcileRules()
	}
	return accepted
}

func (m *Model) reconcileRules() {
	id, moved := m.rules.Reconcile(m.coreListIdle())
	if m.page != "rules" || !strings.HasPrefix(m.focus, "rule.") {
		return
	}
	previous := m.focus
	if id == "" {
		m.focus = "content"
		return
	}
	m.focus = id
	if previous != id || moved {
		m.revealRule()
	}
}

func (m *Model) revealRule() {
	if hit, ok := m.rulesView().SelectedRegion(); ok {
		m.revealBodyTarget(hit)
	}
}

func (m *Model) applyRuleAction(action rules.Action) tea.Cmd {
	switch {
	case action.Providers:
		return m.openProviders(providers.Rules)
	case action.ProxyRule != "":
		m.openRuleProxy(action.ProxyRule)
	case action.Retry:
		if m.listsStale() {
			return m.activate("snapshot.retry")
		}
		m.rules.ResetRead()
		return m.syncRules()
	case action.Cycle != 0:
		m.cycleFocus(action.Cycle)
	}
	if action.Focus != "" {
		m.focus = action.Focus
	}
	if action.Top {
		m.scroll = 0
	}
	if action.Reconcile {
		m.reconcileRules()
	}
	if action.Reveal {
		m.revealRule()
	}
	return action.Cmd
}

func (m *Model) selectRule(id string) (controller.Rule, bool) {
	rule, ok := m.rules.Select(id, m.coreListIdle())
	if ok {
		m.focus = rules.ID(rule)
		// A click may land on just the condition at the bottom edge.
		// Reveal its target too, while preserving scroll inside an expansion.
		if m.width < 80 && m.rules.Expanded != m.rules.Selected {
			m.revealRule()
		}
	}
	return rule, ok
}

func ruleProxyGroup(directory *proxies.Frame, name string) (int, bool) {
	switch name {
	case "", "DIRECT", "REJECT", "REJECT-DROP":
		return 0, false
	}
	if directory.Busy || directory.Quitting || directory.Direct() || !directory.Ready() {
		return 0, false
	}
	index, _, found := directory.Group(name)
	return index, found
}

func (m *Model) openRuleProxy(ruleID string) {
	rule, found := m.selectRule(ruleID)
	if !found {
		return
	}
	// Recheck the current runtime instead of trusting the rendered hit.
	index, found := ruleProxyGroup(m.proxyFrame(), rule.Proxy)
	if !found {
		return
	}
	m.openProxyLink(index, true)
	m.ruleOrigin = &ruleOrigin{number: rule.Index + 1, identity: rules.Identity(rule), source: rules.SourceOf(m.snapshot)}
}
