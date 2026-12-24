package tui

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) openNetwork(kind string) tea.Cmd {
	if kind == "system" && !m.navigationOptions().networkView().CanOpenSettings() {
		return nil
	}
	if !m.snapshot.Installed && kind != "system" {
		m.failure = m.tr("ports.require_install")
		return nil
	}
	p := network.New()
	p.Kind, p.Open, p.ReturnFocus, p.Reveal = kind, true, m.focus, true
	switch kind {
	case "terminal":
		p.Terminal = network.TerminalDraft{
			OriginalDefault: m.snapshot.TerminalDefault, DefaultEnabled: m.snapshot.TerminalDefault,
		}
	case "bypass":
		p.InitBypass(m.snapshot.BypassRules)
		p.BypassPending = m.snapshot.CoreBypassPending
		m.network = p
		return nil
	case "system":
		p.Step, p.Focus = "edit", "ports.cancel"
		m.network = p
		return nil
	case "tun":
		p.Step, p.Focus = "edit", "ports.cancel"
		p.TUN = network.TUNDraft{Original: m.snapshot.TUN, Enabled: m.snapshot.TUN}
		if m.canConfigureTUN() && m.snapshot.Capabilities.TUNScope == "uid" && m.snapshot.Capabilities.TUNAuthorized && !m.snapshot.TUN {
			p.Focus = "tun.revoke"
		}
		m.network = p
		return nil
	}
	m.network = p
	return m.loadNetwork()
}

func (m *Model) acceptNetwork(msg networkMsg) tea.Cmd {
	if msg.id != m.id || !m.network.Open || msg.kind == "prepare" && m.network.Step != "preparing" {
		return nil
	}
	if m.cancel != nil {
		m.cancel()
	}
	m.busy, m.job = false, ""
	m.message = ""
	p := &m.network
	if (p.Cancelling || m.quitting) && (msg.kind == "load" || msg.kind == "prepare" || msg.kind == "core-review") {
		m.closeNetwork()
		return nil
	}
	p.Cancelling, p.Reveal = false, true
	m.reconcileSave(msg.saveOutcome)
	if msg.kind == "bypass" || msg.kind == "bypass-refresh" {
		m.acceptBypass(msg)
		return nil
	}
	p.Problem = ""
	if msg.err != nil {
		p.Problem = m.localizeError(msg.err)
	}
	switch msg.kind {
	case "core-review":
		p.Core.Confirmation = msg.coreReview
		p.Review([]string{"ports.restart_warning"})
	case "load":
		if (p.Kind == "auth" || p.Kind == "control") && (!m.snapshot.Installed || msg.generation != m.snapshot.Generation || m.quitting || msg.err == nil && p.Step != "loading") {
			p.Step, p.Focus, p.Problem = "load-error", "ports.retry", m.tr("diagnostic.settings.editChanged")
			return nil
		}
		p.Step, p.Focus = "edit", p.FirstField()
		if msg.err == nil && p.Kind == "auth" {
			m.network.InitAuth(msg.auth, msg.passwords)
			p.Access.Generation = msg.generation
		} else if msg.err == nil {
			p.Current = msg.settings
			if p.Kind == "terminal" {
				p.Terminal.MixedPort = p.Current.MixedPort
				switch {
				case networkview.ActivationCommand(m.snapshot.TerminalProxy) != "":
					p.Focus = "terminal.copyActivation"
				case m.canUpdateTerminalIntegration():
					p.Focus = "terminal.updateIntegration"
				case !m.navigationOptions().networkView().HasAutomaticTerminal() && m.manualProxy().Port > 0:
					p.Focus = m.manualAddressCopyID("HTTP")
				}
			}
			if p.EditingAccess() {
				m.networkEditor().LoadAccess(msg.generation, msg.secret, msg.addresses)
			}
		} else {
			p.Step, p.Focus = "load-error", "ports.retry"
		}
		for _, area := range p.Access.Areas {
			if area.Err != nil {
				p.Step, p.Focus, p.Problem = "load-error", "ports.retry", m.tr("access.listTooLong")
			}
		}
	case "prepare":
		if p.InvalidateStaleDraft(m.snapshot.Installed, m.snapshot.Generation, m.locale) {
			return nil
		}
		if msg.err != nil {
			p.ResumeEditing()
			m.network.RevealControlError(msg.err)
			if m.networkEditor().RevealProxyBindError(msg.err) {
				m.message = ""
			}
			return nil
		}
		switch p.Prepared(msg.plan, m.locale) {
		case network.CloseEditor:
			m.closeNetwork()
		case network.ApplyPlan:
			return m.applyNetwork()
		}
	case "apply":
		p.RecordApply(msg.result, msg.committed)
		if p.Applied {
			m.message = m.tr("ports.applied")
		} else {
			m.message = m.tr("ports.finished")
		}
		if msg.refreshError != nil {
			p.RefreshError = m.tr("ports.refresh_failed") + " " + m.localizeError(msg.refreshError)
		}
		m.notification.operation.Context = m.tr("notification.ports")
		if p.Core != nil {
			m.notification.operation.Context = m.tr(p.Kind)
			if p.Applied {
				m.message = m.tr("settings.coreSaved", m.tr(p.Kind))
			}
		}
		switch p.Kind {
		case "auth":
			m.notification.operation.Context = m.tr("settings.proxyAuth")
		case "lan", "rules":
			m.notification.operation.Context = m.tr("access." + p.Kind + "Title")
		}
		m.notification.critical = diag.RequiresAttention(msg.err) || msg.refreshError != nil || msg.committed && msg.err != nil
		if (m.notification.critical || m.notification.retainDialog) && (msg.err != nil || msg.refreshError != nil) {
			var summary []string
			if p.Applied {
				summary = append(summary, m.message)
			}
			if msg.err != nil {
				reason := p.Problem
				if p.Applied {
					reason = m.tr("ports.endpoint_failed")
				}
				summary = append(summary, reason)
			}
			if msg.refreshError != nil {
				summary = append(summary, m.tr("notification.state_unknown"))
			}
			m.failure = strings.Join(summary, " · ")
			m.notification.details = m.locale.Error(errors.Join(msg.err, msg.refreshError))
		}
		switch {
		case msg.err == nil && msg.refreshError == nil:
			m.closeNetwork()
		case !p.Applied && !m.notification.critical:
			p.ResumeEditing()
			m.message = ""
			m.network.RevealControlError(msg.err)
			if m.networkEditor().RevealProxyBindError(msg.err) {
				m.message = ""
			}
		}
	}
	return nil
}

func (m *Model) closeNetwork() {
	if m.busy {
		m.cancelTask(false)
		return
	}
	if parent := m.network.Parent; parent != nil {
		m.network = *parent
		return
	}
	m.network.DiscardDraft()
	m.focus = m.network.ReturnFocus
	if m.network.Kind == "system" || m.network.Kind == "tun" || m.page == "overview" && m.network.Kind == "terminal" {
		m.syncNetworkActionFocus()
	} else if !m.snapshot.Installed {
		m.focus = "install"
	}
	if m.network.Step == "loading" || m.network.Step == "preparing" {
		m.message = ""
	}
	if m.page == "settings" || m.page == "overview" {
		// A saved value can wrap onto a new line at the viewport edge.
		m.revealContentFocus()
	}
}

func (m *Model) activateNetwork(id string) tea.Cmd {
	p := &m.network
	if !p.AcceptsAction(id) {
		return nil
	}
	// A command can arrive between snapshot adoption and the next layout.
	if (id == "ports.apply" || id == "ports.save" || id == "ports.retry") &&
		p.HasPendingDraft() && p.InvalidateStaleDraft(m.snapshot.Installed, m.snapshot.Generation, m.locale) {
		return nil
	}
	if handled, cmd := m.clearInputField(id); handled {
		return cmd
	}
	if p.Cancelling && id == "ports.cancel" {
		return nil
	}
	if m.busy {
		if id == "ports.cancel" {
			m.cancelTask(false)
		}
		return nil
	}
	if strings.HasPrefix(id, "bypass.") {
		return m.bypassAction(id)
	}
	if p.StartConflict != nil {
		return m.startPortAction(id)
	}
	if p.Kind == "copyProxy" && strings.HasPrefix(id, network.CopyAccountPrefix) {
		return m.chooseProxyCopyAccount(id)
	}
	if p.Kind == "tun" && strings.HasPrefix(id, "tun.") {
		return m.networkTUNActivate(id)
	}
	if p.Core != nil && p.Step == "edit" {
		if handled, cmd := m.networkEditor().ActivateCoreField(id); handled {
			if id == network.CoreEnabledID {
				m.animateSwitch(id, p.Core.Enabled)
			}
			return cmd
		}
	}
	if p.EditingAccess() && p.Step == "edit" {
		if p.CopyCredentialField(id) != "" || id == "ports.copyHTTPControl" || id == "ports.copyHTTPSControl" {
			return m.requestAccessCopy(id)
		}
		if handled, cmd := p.ActivateField(id, m.animateSwitch); handled {
			return cmd
		}
	}
	switch id {
	case "system.enable", "system.disable", "system.release", "system.cleanup":
		if p.Open && p.Kind == "system" && id == m.navigationOptions().networkView().DesktopAction() {
			m.closeNetwork()
			return m.systemProxyAction(id == "system.enable")
		}
	case "terminal.updateIntegration":
		return m.updateTerminalIntegration()
	case "terminal.ports":
		m.openTerminalPorts()
	case "terminal.default":
		if p.Open && p.Kind == "terminal" && p.Step == "edit" {
			p.Terminal.DefaultEnabled = !p.Terminal.DefaultEnabled
			m.animateSwitch(id, p.Terminal.DefaultEnabled)
		}
	case "terminal.copyCredentialHTTP", "terminal.copyCredentialSOCKS":
		if target, ok := m.terminalCopyTarget(id, p); ok {
			p.Focus, p.Problem = id, ""
			return m.requestProxyCopy(nil, "", &target)
		}
	case "terminal.viewApply", "terminal.viewRestore", "terminal.copyApply", "terminal.copyRestore", "terminal.copyHTTP", "terminal.copySOCKS":
		if p.Kind == "terminal" && p.Step == "edit" && !m.navigationOptions().networkView().HasAutomaticTerminal() {
			if id == "terminal.viewApply" || id == "terminal.viewRestore" {
				return m.viewManualCommand(id)
			}
			if value := m.manualProxy().Clipboard(id); value != "" {
				return m.notifyCopyRequest(tea.SetClipboard(value), false)
			}
		}
	case "terminal.copyActivation":
		if p.Open && p.Kind == "terminal" && p.Step == "edit" {
			if command := networkview.ActivationCommand(m.snapshot.TerminalProxy); command != "" {
				return m.notifyCopyRequest(tea.SetClipboard(command), false)
			}
		}
	case "ports.cancel", "ports.done":
		m.closeNetwork()
	case "ports.save":
		return m.prepareNetwork()
	case "ports.apply":
		if p.Core != nil {
			return m.saveCoreEditor()
		}
		return m.applyNetwork()
	case "ports.back":
		p.ResumeEditing()
	case "ports.retry":
		if p.Step == "load-error" {
			return m.loadNetwork()
		}
		p.ResumeEditing()
		return m.prepareNetwork()
	}
	return nil
}

func (m *Model) updateNetworkInput(msg tea.Msg) tea.Cmd {
	if m.busy {
		return nil
	}
	return m.network.UpdateInput(msg, m.locale)
}

func (m *Model) networkKey(k tea.KeyPressMsg) tea.Cmd {
	p := &m.network
	key := k.String()
	if m.busy {
		if key == "esc" {
			m.cancelTask(false)
		}
		return nil
	}
	if p.Kind != "" && key != "esc" && len(p.Controls) == 0 {
		return nil
	}
	if (key == "enter" || key == "space" || key == " ") && !p.EditingText() {
		if k.IsRepeat {
			return nil
		}
		if !m.targetVisible(p.Focus) {
			p.Reveal = true
			return nil
		}
	}
	action, cmd := p.HandleKey(k, m.locale)
	if action != "" {
		return m.activateNetwork(action)
	}
	return cmd
}

func (m *Model) networkMouse(event tea.MouseMsg) tea.Cmd {
	id, activate := m.network.Pointer(event, m.targets)
	m.hover = id
	if !activate {
		return nil
	}
	if id != m.network.Focus {
		m.network.NormalizeProxyZero()
	}
	if handled, cmd := m.clearInputField(id); handled {
		return cmd
	}
	if !strings.HasPrefix(id, network.BindOptionPrefix) {
		m.network.PointerFocus = widget.PointerFocus(id)
	}
	m.network.Focus = id
	return m.activateNetwork(id)
}

func (m *Model) openCoreEditor(id string) {
	if !m.pageSelectionMenuAvailable("settings") || !m.snapshot.Installed || m.snapshotStale {
		return
	}
	m.network = network.NewCoreEditor(id, m.snapshot, m.locale)
}
