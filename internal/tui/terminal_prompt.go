package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const terminalForm = "terminal-prompt"

type terminalPrompt struct {
	focus   string
	command string // Empty while confirming a core start.
}

func (p terminalPrompt) labels() (string, string) {
	if p.command != "" {
		return "terminal.later", "terminal.copyQuit"
	}
	return "wizard.cancel", "terminal.startConfirm"
}

func (m *Model) offerTerminalActivation() {
	op := m.notification.operation
	command := networkview.ActivationCommand(m.snapshot.TerminalProxy)
	if command == "" || !m.snapshot.TerminalProxy.Desired || m.quitting || op.Page != m.page || m.inputLayer() != layerPage {
		return
	}
	if i := m.notification.Index(op.ID, op.Key); i >= 0 && m.notification.Items[i].Kind == "working" {
		m.dismissNotificationID(m.notification.Items[i].ID)
	}
	m.form, m.terminalPrompt = terminalForm, terminalPrompt{focus: "terminalPrompt.confirm", command: command}
}

func (m *Model) renderTerminalPrompt(base string) (string, []layout.Region) {
	p := &m.terminalPrompt
	title := m.tr("terminal.startTitle")
	details := []string{m.tr("terminal.startHelp")}
	width := min(m.width, 72)
	if p.command != "" {
		title = m.tr("terminal.activateTitle")
		inner := max(1, width-2*widget.DialogPadding)
		help := m.tr("terminal.activateHelp")
		if ansi.StringWidth(help) > inner {
			// Break between steps so the final punctuation never wraps alone.
			help = strings.Replace(help, "，", "，\n", 1)
		}
		details = []string{help, ""}
		// Preserve whitespace in quoted paths across soft line breaks.
		for line := range strings.SplitSeq(ansi.Hardwrap(layout.Clean(p.command), inner, true), "\n") {
			details = append(details, theme.Render(line, theme.Info, modalBackground, false))
		}
	}
	cancel, confirm := p.labels()
	b := modal.Confirmation(width, m.modalHeight(), theme.Render(title, theme.Foreground, modalBackground, false), details,
		m.modalButton("terminalPrompt.cancel", m.tr(cancel), widget.ButtonSecondary, p.focus),
		m.modalButton("terminalPrompt.confirm", m.tr(confirm), widget.ButtonPrimary, p.focus))
	if len(b.Targets) == 0 {
		p.focus = "terminalPrompt.cancel"
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	return m.paintConfirmation(base, width, b)
}

func (m *Model) terminalPromptAction(id string) tea.Cmd {
	if m.form != terminalForm || m.busy || m.quitting {
		return nil
	}
	if id != "terminalPrompt.cancel" && (id != "terminalPrompt.confirm" || !m.targetVisible(id)) {
		return nil
	}
	command := m.terminalPrompt.command
	m.form, m.terminalPrompt = "", terminalPrompt{}
	if id == "terminalPrompt.cancel" {
		return nil
	}
	if command != "" {
		if m.snapshotStale || !m.snapshot.TerminalProxy.Desired || command != networkview.ActivationCommand(m.snapshot.TerminalProxy) {
			return nil
		}
		m.exitResult.ActivationToPaste = command
		return tea.Sequence(tea.SetClipboard(command), m.requestQuit())
	}
	if on, ok := m.navigationOptions().networkView().TerminalStatus().Toggle.Intent(); !ok || !on {
		return nil
	}
	return m.startTerminalProxy(nil, 0)
}

func (m *Model) startTerminalProxy(conflict *app.StartPortConflict, port int) tea.Cmd {
	backend, ok := m.backend.(interface {
		terminalProxyBackend
		EnsureTerminalProxy(context.Context) (shellproxy.Status, error)
		StartWithPort(context.Context, *app.StartPortConflict, int) error
	})
	if !ok {
		return nil
	}
	return m.begin(m.tr("terminal.starting"), m.tr("terminal.saved"), func(ctx context.Context) error {
		if conflict != nil {
			if err := backend.StartWithPort(ctx, conflict, port); err != nil {
				return err
			}
			return backend.SetTerminalProxy(ctx, true)
		}
		_, err := backend.EnsureTerminalProxy(ctx)
		return err
	}, notificationOperation{Key: "terminal-proxy", Context: m.tr("terminal.title")})
}
