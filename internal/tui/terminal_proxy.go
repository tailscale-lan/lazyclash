package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"
)

type terminalProxyBackend interface {
	SetTerminalProxy(context.Context, bool) error
}

func (m *Model) terminalProxyAction(enabled bool) tea.Cmd {
	if enabled && m.snapshot.TerminalCanStart() {
		m.form, m.terminalPrompt = terminalForm, terminalPrompt{focus: "terminalPrompt.cancel"}
		return nil
	}
	backend, ok := m.backend.(terminalProxyBackend)
	if !ok {
		return nil
	}
	return m.begin(m.tr("terminal.updating"), m.tr("terminal.saved"), func(ctx context.Context) error {
		return backend.SetTerminalProxy(ctx, enabled)
	}, notificationOperation{Key: "terminal-proxy", Context: m.tr("terminal.title")})
}

// Updating the installed hook is a separate operation. A settings draft
// must be saved or cancelled first so closing the editor cannot discard it.
func (m *Model) canUpdateTerminalIntegration() bool {
	p := &m.network
	return p.Open && p.Kind == "terminal" && p.Step == "edit" && !p.Terminal.Changed(p.Current.MixedPort) &&
		m.navigationOptions().networkView().TerminalAction() == "terminal.updateIntegration"
}

func (m *Model) updateTerminalIntegration() tea.Cmd {
	backend, ok := m.backend.(interface{ UpdateTerminalIntegration(context.Context) error })
	if !ok || m.quitting || !m.canUpdateTerminalIntegration() {
		return nil
	}
	m.closeNetwork()
	return m.begin(m.tr("dashboard.network.updateIntegration"), m.tr("terminal.integrationUpdated"), backend.UpdateTerminalIntegration)
}

func (m *Model) terminalDefaultLabel(enabled bool) string {
	if enabled {
		return m.tr("dashboard.control.on")
	}
	return m.tr("dashboard.control.off")
}
