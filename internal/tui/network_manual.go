package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/internal/terminal"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) manualProxy() network.Manual {
	var port int
	if m.snapshotReady && !m.snapshotStale {
		port = networkview.ManualPort(m.snapshot)
	}
	return network.Manual{Port: port, Shell: m.snapshot.TerminalProxy.Shell,
		Bypass: m.snapshot.TerminalBypass.Custom, AuthRequired: m.snapshot.TerminalAuthRequired}
}

type manualCommandViewedMsg struct{ err error }

func (m *Model) viewManualCommand(id string) tea.Cmd {
	copyID := "terminal.copyRestore"
	if id == "terminal.viewApply" {
		copyID = "terminal.copyApply"
	}
	command := m.manualProxy().Clipboard(copyID)
	if command == "" {
		return nil
	}
	return tea.Exec(&terminal.CommandView{Command: command, Prompt: m.tr("network.manualConfig.viewHelp")}, func(err error) tea.Msg {
		return manualCommandViewedMsg{err: err}
	})
}

func (m *Model) manualViewControls(d *modal.Document) {
	manual := m.manualProxy()
	known := shellproxy.ManualShell(manual.Shell)
	if m.snapshot.TerminalAuthRequired && manual.Port > 0 {
		key := "network.manualConfig.authAddressHelp"
		if known {
			key = "network.manualConfig.authCommandHelp"
		}
		d.Line(m.tr(key))
	}
	if known {
		d.Control("terminal.viewRestore", m.tr("network.manualConfig.viewRestore"), m.network.Focus, widget.ButtonModalSecondary)
		m.appendInlineCopy(d, "terminal.copyRestore")
		if manual.Port > 0 {
			d.Control("terminal.viewApply", m.tr("network.manualConfig.viewApply"), m.network.Focus, widget.ButtonModalSecondary)
			m.appendInlineCopy(d, "terminal.copyApply")
		}
	}
}

func (m *Model) manualAddressCopyID(protocol string) string {
	if m.snapshot.TerminalAuthRequired {
		return "terminal.copyCredential" + protocol
	}
	return "terminal.copy" + protocol
}

func (m *Model) manualAddressControls(d *modal.Document) {
	manual := m.manualProxy()
	if manual.Port > 0 {
		userinfo := ""
		if m.snapshot.TerminalAuthRequired {
			userinfo = m.tr("settings.proxyUserinfo")
		}
		for _, endpoint := range []struct{ scheme, protocol string }{{"http", "HTTP"}, {"socks5h", "SOCKS"}} {
			d.PreferGap()
			for _, line := range termtext.WrapProxyAddress(manual.Address(endpoint.scheme, userinfo), d.Width) {
				d.Lines = append(d.Lines, theme.Render(line, theme.Foreground, modalBackground, false))
			}
			m.appendInlineCopy(d, m.manualAddressCopyID(endpoint.protocol))
		}
	}
	if manual.Port > 0 && shellproxy.ManualShell(manual.Shell) {
		d.Hint(m.tr("network.manualConfig.instructions", manual.Shell))
	}
}
