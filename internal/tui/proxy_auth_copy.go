package tui

import (
	"errors"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) terminalCopyTarget(action string, p *network.Model) (network.CopyTarget, bool) {
	if !m.snapshot.TerminalAuthRequired || !p.Open || m.navigationOptions().networkView().HasAutomaticTerminal() ||
		p.Kind != "terminal" || p.Step != "edit" {
		return network.CopyTarget{}, false
	}
	shell := m.snapshot.TerminalProxy.Shell
	target := network.CopyTarget{
		Action: action, Page: m.page, Dialog: p.Kind, Generation: m.snapshot.Generation,
		Shell: shell, Port: m.manualProxy().Port,
	}
	return target, target.Port > 0
}

func (m *Model) currentCopyTarget(target *network.CopyTarget, dialog *network.Model) bool {
	now, ok := m.terminalCopyTarget(target.Action, dialog)
	return ok && now == *target
}

// Only the clipboard command captures the URL. The model and its feedback
// retain no credentials.
type proxyCopyMsg struct {
	terminal *network.CopyTarget
	id       uint64
	accounts app.ProxyAuthSettings
	write    tea.Cmd
	template bool
	err      error
}

func (m *Model) proxyCopyAccounts(d *modal.Document) {
	for i, name := range m.network.Access.Auth.Current.Usernames {
		m.modalRows().Choice(d, network.CopyAccountID(i), layout.Clean(name), m.network.Focus, "", " "+m.icons().Slot(widget.IconCopy))
	}
}

func (m *Model) copyProxyAddress() tea.Cmd {
	if !m.pageSelectionMenuAvailable("settings") || !m.snapshotReady || m.snapshotStale || !m.snapshot.Installed {
		return nil
	}
	saved := m.snapshot.RuntimeSettings
	if saved.ProxyUserCount == 0 {
		address := saved.ProxyAddress("")
		if address == "" {
			return nil
		}
		m.resolveNotificationIssue("settings.copyProxyAddress")
		return m.notifyCopyRequest(proxyAddressClipboard(address, m.locale))
	}
	return m.requestProxyCopy(nil, "", nil)
}

func proxyAddressClipboard(address string, locale i18n.Localizer) (tea.Cmd, bool) {
	return tea.SetClipboard(locale.ProxyAddress(address)), strings.Contains(address, "<LAN ")
}

func (m *Model) chooseProxyCopyAccount(id string) tea.Cmd {
	index, err := strconv.Atoi(strings.TrimPrefix(id, network.CopyAccountPrefix))
	accounts := m.network.Access.Auth.Current
	if err != nil || index < 0 || index >= len(accounts.Usernames) {
		return nil
	}
	terminal := m.network.CopyTarget
	m.closeNetwork()
	if terminal != nil && !m.currentCopyTarget(terminal, &m.network) {
		return nil
	}
	return m.requestProxyCopy(&accounts, accounts.Usernames[index], terminal)
}

func (m *Model) requestProxyCopy(selected *app.ProxyAuthSettings, name string, terminal *network.CopyTarget) tea.Cmd {
	ctx := m.newJob("settings.copyProxyAddress", notificationOperation{Key: "settings.copyProxyAddress", Context: m.tr("access.copyAddress")})
	id, backend, locale := m.id, m.backend, m.locale
	return func() tea.Msg {
		reply := proxyCopyMsg{id: id, terminal: terminal}
		copyError := func(err error) proxyCopyMsg {
			if terminal != nil {
				// Backend errors can quote a URL. The clipboard is the only
				// destination for credentials in the terminal workflow.
				err = errors.New(locale.T("network.manualConfig.credentialFailed"))
			}
			reply.err = err
			return reply
		}
		accounts, username := selected, name
		if accounts == nil {
			saved, err := backend.GetProxyAuth(ctx)
			if err != nil {
				return copyError(err)
			}
			if len(saved.Usernames) != 1 {
				reply.accounts = saved
				return reply
			}
			accounts, username = &saved, saved.Usernames[0]
		}
		if ctx.Err() != nil {
			return reply
		}
		if terminal != nil {
			address, err := backend.GetTerminalProxyAddress(ctx, *accounts, username, terminal.Port)
			if err != nil {
				return copyError(err)
			}
			if terminal.Action == "terminal.copyCredentialSOCKS" {
				address = "socks5h://" + strings.TrimPrefix(address, "http://")
			}
			reply.write = tea.SetClipboard(address)
			return reply
		}
		address, err := backend.GetProxyAddress(ctx, *accounts, username)
		if err != nil {
			reply.err = err
			return reply
		}
		reply.write, reply.template = proxyAddressClipboard(address, locale)
		return reply
	}
}

func (m *Model) acceptProxyCopy(msg proxyCopyMsg) tea.Cmd {
	if msg.id != m.id || m.job != "settings.copyProxyAddress" {
		return nil
	}
	cancelled := m.opCtx.Err() != nil
	m.abortLookup()
	if m.quitting {
		return tea.Quit
	}
	if msg.terminal != nil {
		m.network.Cancelling = false
		if !m.currentCopyTarget(msg.terminal, &m.network) {
			return nil
		}
	} else if m.page != "settings" || m.network.Open {
		return nil
	}
	if cancelled {
		return nil
	}
	if msg.err != nil || msg.write == nil && len(msg.accounts.Usernames) == 0 {
		message := m.tr("access.authEmpty")
		if msg.err != nil {
			message = m.localizeError(msg.err)
		}
		if msg.terminal != nil {
			m.network.Problem = message
		} else {
			m.failure = message
		}
		return nil
	}
	if msg.write != nil {
		if msg.terminal == nil {
			m.resolveNotificationIssue("settings.copyProxyAddress")
		}
		return m.notifyCopyRequest(msg.write, msg.template)
	}
	p := network.New()
	p.Kind, p.Open, p.Step = "copyProxy", true, "choose"
	p.ReturnFocus, p.Focus, p.Reveal = "settings.copyProxyAddress", network.CopyAccountID(0), true
	p.Access.Auth.Current = msg.accounts
	if msg.terminal != nil {
		// Keep the editor, including unsaved fields and scroll position,
		// while the shared account picker is on top.
		parent := m.network
		parent.Focus, parent.Reveal = msg.terminal.Action, true
		p.Parent, p.CopyTarget = &parent, msg.terminal
	}
	m.network = p
	return nil
}
