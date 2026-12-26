package tui

import (
	"context"
	"errors"
	"os/exec"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
	"github.com/nelvko/lazyclash/internal/version"
)

// Freeze both the traffic scope and the expected process before leaving
// the UI for sudo. Only the terminal handles the password.
type tunConfirmation struct {
	enable, reviewedMismatch bool
	user, authorize, revoke  bool
	review                   app.TUNReview
}

func (m *Model) newTUNConfirmation(enabled bool) tunConfirmation {
	s := m.snapshot
	user := s.Capabilities.TUNScope == "uid"
	return tunConfirmation{enable: enabled, user: user, authorize: user && enabled && !s.Capabilities.TUNAuthorized, review: s.TUNReview()}
}

func (m *Model) tunAction(enabled bool) tea.Cmd {
	if m.busy || m.quitting || !m.tunAvailable() || enabled == m.snapshot.TUN {
		return nil
	}
	change := m.newTUNConfirmation(enabled)
	if !change.enable && !change.review.Running {
		return m.applyTUN(change)
	}
	change.reviewedMismatch = m.navigationOptions().networkView().CanReviewTUN()
	m.form, m.tunFocus, m.tunConfirm = "tun-confirm", "tun.cancel", change
	m.failure = ""
	m.input.Blur()
	return nil
}

func (m *Model) tunAvailable() bool {
	if issue := m.navigationOptions().networkView().TUNIssue(); issue != "" {
		m.prepareNotification("tun", m.tr("tun.title"))
		m.failure = issue
		return false
	}
	return true
}

func (m *Model) applyTUN(change tunConfirmation) tea.Cmd {
	backend := m.backend
	return m.begin(m.tr("tun.applying"), m.tr("tun.saved"), func(ctx context.Context) error {
		return backend.SetObservedTUN(ctx, change.enable, change.review)
	}, notificationOperation{Key: "tun", Context: m.tr("tun.title")})
}

func (m *Model) tunConfirmationAction(id string) tea.Cmd {
	if m.form != "tun-confirm" || m.busy || m.quitting {
		return nil
	}
	if id != "tun.cancel" && id != "tun.confirm" {
		return nil
	}
	if id == "tun.confirm" {
		if _, b := m.tunConfirmationBlock(); !visibleTarget(b.Targets, id) {
			return nil
		}
	}
	change := m.tunConfirm
	m.form, m.tunFocus, m.tunConfirm = "", "", tunConfirmation{}
	if id == "tun.cancel" || !m.tunAvailable() || !change.revoke && change.enable == m.snapshot.TUN {
		return nil
	}
	if change.review != m.snapshot.TUNReview() || change.revoke && m.snapshot.TUN {
		m.prepareNotification("tun", m.tr("tun.title"))
		m.failure = m.tr("tun.changed")
		return nil
	}
	if change.revoke {
		return m.authorizeTUN(change)
	}
	if !change.reviewedMismatch && m.navigationOptions().networkView().CanReviewTUN() {
		return m.openNetwork("tun")
	}
	if change.authorize {
		return m.authorizeTUN(change)
	}
	return m.applyTUN(change)
}

func (c tunConfirmation) action() string {
	if c.revoke {
		return "tun.revoke"
	}
	if c.authorize {
		if c.review.InstallHelper {
			return "tun.install_grant"
		}
		return "tun.grant"
	}
	if c.enable && c.user {
		return "tun.enable_user"
	}
	if c.enable {
		return "tun.enable"
	}
	return "tun.disable"
}

func (m *Model) tunConfirmationBlock() (int, layout.Block) {
	width := min(76, m.width)
	if width < 24 || m.modalHeight() < 9 {
		return width, layout.Block{}
	}
	title, scope := "tun.confirm_title", "tun.confirm_host"
	if m.tunConfirm.user {
		title, scope = "tun.confirm_user", "tun.confirm_uid"
	}
	if !m.tunConfirm.enable {
		title = "tun.confirm_disable"
		if m.tunConfirm.user {
			title = "tun.disable_user"
		}
	}
	impact := m.tunImpact(m.tunConfirm.review.Running)
	if m.tunConfirm.enable && m.tunConfirm.review.Running {
		impact = m.tr("tun.keep_running")
	}
	if m.tunConfirm.revoke {
		title, scope, impact = "tun.revoke_title", "tun.revoke_scope", m.tr("tun.revoke_impact")
	}
	details := []string{theme.Render(m.tr(scope), theme.Warning, modalBackground, false)}
	if m.tunConfirm.authorize {
		if m.tunConfirm.review.InstallHelper {
			verify := "tun.verify_release"
			if version.IsDev() {
				verify = "tun.trust_build"
			}
			details = append(details,
				theme.Render(m.tr("tun.confirm_install"), theme.Warning, modalBackground, false),
				theme.Render(m.tr(verify), theme.Warning, modalBackground, false))
		} else {
			details = append(details, theme.Render(m.tr("tun.confirm_grant"), theme.Warning, modalBackground, false))
		}
	}
	details = append(details, theme.Render(impact, theme.Foreground, modalBackground, false))
	return width, modal.Confirmation(width, m.modalHeight(),
		theme.Render(m.tr(title), theme.Foreground, modalBackground, false),
		details,
		m.modalButton("tun.cancel", m.tr("wizard.cancel"), widget.ButtonSecondary, m.tunFocus),
		m.modalButton("tun.confirm", m.tr(m.tunConfirm.action()), widget.ButtonDangerConfirm, m.tunFocus),
	)
}

func (m *Model) renderTUNConfirmation(base string) (string, []layout.Region) {
	width, b := m.tunConfirmationBlock()
	if len(b.Targets) == 0 {
		m.tunFocus = "tun.cancel"
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	return m.paintConfirmation(base, width, b)
}

type tunAuthorizationBackend interface {
	TUNAuthorization(context.Context, bool, app.TUNReview) (*exec.Cmd, error)
}

type tunAuthorizationMsg struct {
	id      uint64
	change  tunConfirmation
	command *exec.Cmd
	err     error
}

func (m *Model) authorizeTUN(change tunConfirmation) tea.Cmd {
	backend, ok := m.backend.(tunAuthorizationBackend)
	if !ok {
		m.failure = m.tr("tun.no_helper")
		return nil
	}
	key := "tun"
	if change.revoke {
		key = "tun-auth"
	}
	ctx := m.newJob("tun-auth", notificationOperation{Key: key, Context: m.tr("tun.title")})
	id := m.id
	m.message = m.tr("tun.authorizing")
	return tea.Batch(func() tea.Msg {
		cmd, err := backend.TUNAuthorization(ctx, change.revoke, change.review)
		return tunAuthorizationMsg{id: id, change: change, command: cmd, err: err}
	}, m.spinner.Tick)
}

func (m *Model) finishTUNAuthorization(msg tunAuthorizationMsg) tea.Cmd {
	if msg.id != m.id || m.job != "tun-auth" {
		return nil
	}
	if msg.err == nil && msg.command != nil && !m.quitting && m.opCtx.Err() == nil {
		return m.execAuthorization(msg.command, func(err error) tea.Msg {
			return tunAuthorizationMsg{id: msg.id, change: msg.change, err: err}
		})
	}
	if msg.err == nil {
		msg.err = m.opCtx.Err()
	}
	if msg.err != nil || m.quitting {
		msg.err = msg.change.review.AuthorizationError(msg.err)
		return func() tea.Msg { return resultMsg{id: msg.id, err: msg.err} }
	}
	change := msg.change
	// A successful install is the one expected difference after sudo.
	change.review.InstallHelper = false
	backend := m.backend
	summary := m.tr("tun.saved")
	if change.revoke {
		summary = m.tr("tun.revoked")
	}
	changed := errors.New(m.tr("tun.changed"))
	unconfirmed := errors.New(m.tr("diagnostic.runtime.tunDenied"))
	return m.begin(m.tr("tun.applying"), summary, func(ctx context.Context) error {
		s, err := backend.Snapshot(ctx)
		if err != nil {
			return err
		}
		if s.Capabilities.TUNScope != "uid" || s.Capabilities.TUNAuthorized == change.revoke {
			return unconfirmed
		}
		if change.revoke {
			return nil
		}
		if !s.Installed || s.TUNReview() != change.review || s.TUN {
			return changed
		}
		return backend.SetObservedTUN(ctx, true, change.review)
	}, m.notification.operation)
}
