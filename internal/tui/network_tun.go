package tui

import (
	"errors"
	"io/fs"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) canConfigureTUN() bool {
	return m.navigationOptions().networkView().CanEditTUN()
}

func (m *Model) networkTUNDocument(width int) (modal.Document, []modal.Action, string) {
	d := modal.Document{Icons: m.icons(), Pointer: m.network.PointerFocus, Locale: m.locale, Width: width, Hover: m.hover, Plain: m.lowColor(), Busy: m.busy}
	view := m.navigationOptions().networkView()
	subtitle := m.tr("network.tunConfig.scope")
	buttons := []modal.Action{{ID: "ports.cancel", Label: m.tr("profiles.close")}}
	s := m.snapshot
	user := s.Capabilities.TUNScope == "uid"
	if !view.HostTUN() {
		subtitle = m.tr("tun.user_scope")
	}
	if ansi.StringWidth(m.tr(view.TUNSettingsTitleKey()))+2+ansi.StringWidth(subtitle) > width {
		d.Hint(subtitle)
		subtitle = ""
	}
	if !s.Capabilities.TUN.Supported {
		d.Line(m.tr("network.tunConfig.userHelp"))
		return d, buttons, subtitle
	}
	if issue := view.TUNIssue(); issue != "" {
		d.Line(theme.Render(issue, theme.Warning, modalBackground, false))
		return d, buttons, subtitle
	}

	actual := m.tr("dashboard.status.unknown")
	if s.Service.Active {
		if s.TUNActual != nil {
			actual = m.tr("dashboard.control.off")
			if *s.TUNActual {
				actual = m.tr("dashboard.control.on")
			}
		}
	} else if s.Service.State == "inactive" || s.Service.State == "failed" {
		actual = m.tr("dashboard.status.stopped")
	}
	d.Value(m.tr("network.tunConfig.runtime"), actual)
	if user {
		auth := "tun.needs_grant"
		if s.Capabilities.TUNAuthorized {
			auth = "tun.granted"
		}
		d.Value(m.tr("tun.authorization"), m.tr(auth))
	}
	if view.TUNRoutingUnknown() && errors.Is(s.TUNDiagnostic, fs.ErrPermission) && s.TUNError == s.TUNDiagnostic.Error() {
		d.Line(theme.Render(m.tr("network.tunConfig.routeDenied"), theme.Warning, modalBackground, false))
	} else if s.TUNError != "" {
		d.Line(theme.Render(layout.Clean(m.locale.Diagnostic(s.TUNError, s.TUNDiagnostic)), theme.Warning, modalBackground, false))
	} else if s.Service.Active && s.TUNActual != nil && *s.TUNActual != s.TUN {
		d.Line(theme.Render(m.tr("diagnostic.snapshot.tunMismatch"), theme.Warning, modalBackground, false))
	}
	d.Blank()
	d.Value(m.tr("network.tunConfig.policy"), m.tr(map[bool]string{true: "dashboard.control.on", false: "dashboard.control.off"}[m.network.TUN.Enabled]))
	d.Line(m.tunImpact(s.Service.Active))
	d.Hint(m.tr("network.tunConfig.preset"))
	buttons = []modal.Action{{ID: "ports.cancel", Label: m.tr("ports.cancel")}}
	if user && s.Capabilities.TUNAuthorized && !s.TUN && !m.network.TUN.Enabled {
		buttons = append(buttons, modal.Action{ID: "tun.revoke", Label: m.tr("tun.revoke")})
	}
	return d, buttons, subtitle
}

func (m *Model) tunImpact(running bool) string {
	if running {
		return m.tr("network.tunConfig.live")
	}
	return m.tr("network.tunConfig.nextStart")
}

func (m *Model) networkTUNActivate(id string) tea.Cmd {
	if !m.network.Open || m.network.Kind != "tun" || m.busy || m.quitting {
		return nil
	}
	if !m.canConfigureTUN() {
		return nil
	}
	switch id {
	case "tun.revoke":
		if m.snapshot.Capabilities.TUNScope != "uid" || !m.snapshot.Capabilities.TUNAuthorized || m.snapshot.TUN || m.network.TUN.Enabled {
			return nil
		}
		m.closeNetwork()
		change := m.newTUNConfirmation(false)
		change.revoke = true
		m.form, m.tunFocus, m.tunConfirm = "tun-confirm", "tun.cancel", change
		m.input.Blur()
	}
	return nil
}
