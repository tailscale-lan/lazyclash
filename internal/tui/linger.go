package tui

import (
	"context"
	"errors"
	"os/exec"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const lingerForm = "linger-confirm"

func (m *Model) lingerConfirmationBlock() (int, layout.Block) {
	width := min(70, m.width)
	if width < 24 || m.modalHeight() < 9 {
		return width, layout.Block{}
	}
	return width, modal.Confirmation(width, m.modalHeight(),
		theme.Render(m.tr("settings.linger.title"), theme.Foreground, modalBackground, false),
		[]string{
			theme.Render(m.tr("settings.linger.reason"), theme.Foreground, modalBackground, false),
			theme.Render(m.tr("settings.linger.scope"), theme.Warning, modalBackground, false),
			theme.Render(m.tr("settings.linger.keep"), theme.Foreground, modalBackground, false),
			theme.Render(m.tr("settings.linger.auth"), theme.Foreground, modalBackground, false),
		},
		m.modalButton("linger.cancel", m.tr("wizard.cancel"), widget.ButtonSecondary, m.lingerFocus),
		m.modalButton("linger.confirm", m.tr("settings.linger.confirm"), widget.ButtonDangerConfirm, m.lingerFocus),
	)
}

func (m *Model) renderLingerConfirmation(base string) (string, []layout.Region) {
	width, b := m.lingerConfirmationBlock()
	if len(b.Targets) == 0 {
		m.lingerFocus = "linger.cancel"
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	return m.paintConfirmation(base, width, b)
}

type lingerAuthorizationBackend interface {
	LingerAuthorization(context.Context) (*exec.Cmd, error)
}

type lingerAuthorizationMsg struct {
	id      uint64
	command *exec.Cmd
	err     error
}

func (m *Model) lingerConfirmationAction(id string) tea.Cmd {
	if m.form != lingerForm || m.busy || m.quitting {
		return nil
	}
	if id == "linger.cancel" {
		m.form, m.lingerFocus = "", ""
		return nil
	}
	if id != "linger.confirm" || !m.targetVisible(id) {
		return nil
	}
	m.form, m.lingerFocus = "", ""
	if on, known := m.observedSettingsSwitch(settings.AutostartID); !known || on || !settings.NeedsLinger(m.snapshot) {
		return nil
	}
	backend, ok := m.backend.(lingerAuthorizationBackend)
	if !ok {
		m.failure = m.tr("settings.linger.failed")
		return nil
	}
	ctx := m.newJob("linger-auth", notificationOperation{Key: settings.AutostartID, Context: m.tr("settings.autostart")})
	jobID := m.id
	m.message = m.tr("settings.linger.authorizing")
	return tea.Batch(func() tea.Msg {
		cmd, err := backend.LingerAuthorization(ctx)
		return lingerAuthorizationMsg{id: jobID, command: cmd, err: err}
	}, m.spinner.Tick)
}

func (m *Model) finishLingerAuthorization(msg lingerAuthorizationMsg) tea.Cmd {
	if msg.id != m.id || m.job != "linger-auth" {
		return nil
	}
	if m.quitting || m.opCtx.Err() != nil {
		return func() tea.Msg { return resultMsg{id: msg.id, err: context.Canceled} }
	}
	if msg.err != nil {
		failure := errors.New(m.tr("settings.linger.failed"))
		return m.begin(m.tr("model.refreshing"), "", func(context.Context) error { return failure }, m.notification.operation)
	}
	if msg.command != nil {
		return m.execAuthorization(msg.command, func(err error) tea.Msg {
			return lingerAuthorizationMsg{id: msg.id, err: err}
		})
	}
	// The command's exit code alone cannot establish persistence.
	// SetAutostart re-reads linger before saving intent or enabling the unit.
	return m.saveAutostart(true, m.notification.operation)
}
