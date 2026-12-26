package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
)

const copyNotificationKey = "clipboard.copy"

func (n *notificationState) copyNotificationIndex() int {
	return slices.IndexFunc(n.Items, func(item notice.Item) bool { return item.Key == copyNotificationKey })
}

func (m *Model) notifyCopyRequest(write tea.Cmd, template bool) tea.Cmd {
	message := m.tr("notification.copyRequested")
	if template {
		message = m.tr("access.copyTemplateRequested")
	}
	n := &m.notification
	n.nextOperation++
	n.Publish(notice.Item{
		Operation: n.nextOperation, Key: copyNotificationKey, Page: m.page,
		Kind: "done", Message: message, Remaining: notice.SuccessDuration,
	}, n.copyNotificationIndex())
	return write
}

type controlCopyMsg struct {
	id         uint64
	action     string
	generation string
	write      tea.Cmd
}

func (m *Model) requestAccessCopy(action string) tea.Cmd {
	p := &m.network
	if !p.CanCopyAccessValue(action) || m.busy {
		return nil
	}
	p.Focus, p.Reveal, p.Problem = action, true, ""
	if field := p.CopyCredentialField(action); field != "" {
		return m.notifyCopyRequest(tea.SetClipboard(p.CredentialCopyValue(field)), false)
	}
	ctx := m.newJob("ports-copy")
	reply := controlCopyMsg{id: m.id, action: action, generation: m.snapshot.Generation}
	backend, saved := m.backend, p.Current
	return func() tea.Msg {
		value, err := backend.GetControllerAddress(ctx, saved, action == "ports.copyHTTPSControl")
		if err == nil && value != "" && ctx.Err() == nil {
			reply.write = tea.SetClipboard(value)
		}
		return reply
	}
}

func (m *Model) acceptControlCopy(msg controlCopyMsg) tea.Cmd {
	if msg.id != m.id || m.job != "ports-copy" {
		return nil
	}
	cancelled := m.opCtx.Err() != nil
	m.abortLookup()
	p := &m.network
	p.Cancelling = false
	if m.quitting {
		return tea.Quit
	}
	if cancelled || !p.CanCopyAccessValue(msg.action) {
		return nil
	}
	if msg.write == nil || !m.snapshot.Installed || msg.generation != m.snapshot.Generation {
		p.Problem = m.tr("access.controlCopyFailed")
		return nil
	}
	return m.notifyCopyRequest(msg.write, false)
}
