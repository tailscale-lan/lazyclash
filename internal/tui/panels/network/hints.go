package network

import (
	"slices"
	"strings"
)

func (m Editor) SaveLabel() string {
	if m.Panel.StagingTerminalPort() {
		return m.Locale.T("network.terminalConfig.confirm")
	}
	return m.Locale.T("profile_settings.save")
}

func (m Editor) StartPortLabel() string {
	if m.Panel.Step == "edit" {
		return m.Locale.T("ports.startConflict.save")
	}
	return m.Locale.T("ports.startConflict.use")
}

func (m Editor) Help(canConfigureTUN bool) string {
	p := m.Panel
	if strings.HasPrefix(p.Focus, "notification.close.") {
		return m.Locale.T("notification.hints.dismiss") + " · " + m.Locale.T("notification.hints.controls")
	}
	if m.Busy {
		return m.Locale.T("ports.busy_help")
	}
	if p.Access.BindMenu.Open && p.Step == "edit" {
		return m.Locale.T("access.bindMenuKeys")
	}
	if key := CopyHint(p.Focus); key != "" {
		return m.Locale.T("navigation.hints.control", m.Locale.T(key))
	}
	if p.Step == "edit" && p.Textarea(p.Focus) != nil {
		return m.Locale.T("navigation.hints.control", m.Locale.T("access.newLine"))
	}
	if (p.EditingAccess() || p.Kind == "terminal") && p.Step == "edit" && (p.Field(p.Focus) != nil || p.Focus == "ports.save") && !slices.Contains(p.Controls, "ports.save") {
		return m.Locale.T("navigation.hints.browse")
	}
	label := ""
	switch p.Focus {
	case "terminal.updateIntegration":
		return m.Locale.T("navigation.hints.control", m.Locale.T("dashboard.network.updateIntegration"))
	case "system.enable", "system.disable", "system.release", "system.cleanup":
		label = m.Locale.T(p.Focus)
	case "terminal.ports":
		label = m.Locale.T("access.proxyTitle")
	case "terminal.viewApply":
		label = m.Locale.T("network.manualConfig.viewApply")
	case "terminal.viewRestore":
		label = m.Locale.T("network.manualConfig.viewRestore")
	case "ports.manual":
		label = m.Locale.T("ports.startConflict.manual")
	case "ports.start":
		label = m.StartPortLabel()
	case "ports.mixed", "ports.save":
		label = m.SaveLabel()
		if p.StartConflict != nil {
			label = m.StartPortLabel()
		}
	case "ports.back":
		label = m.Locale.T("ports.back")
		if p.Step == "review" {
			label = m.Locale.T("ports.back_edit")
		}
	case "ports.cancel", "ports.done":
		label = m.Locale.T(p.Focus)
		if p.Kind == "system" || p.Kind == "bypass" && p.Step != "edit" || p.Kind == "tun" && !canConfigureTUN {
			label = m.Locale.T("profiles.close")
		}
	case "terminal.default", "ports.private", ControlEnabledID, AllowLANID, CoreEnabledID:
		label = m.Locale.T("network.tunConfig.toggle")
	case RandomSecretID:
		label = m.Locale.T("access.generateSecret")
	case "ports.rulesReset":
		label = m.Locale.T("access.rulesReset")
	case BindAllID:
		label = m.Locale.T("access.allInterfaces")
	case BindMenuID:
		label = m.Locale.T("access.bindChoose")
	case "ports.auth.add":
		label = m.Locale.T("access.authAdd")
	case TerminalBypassSection, SystemBypassSection, "ports.tlsSection", "ports.corsSection", "ports.advancedSection", AuthBypassID:
		label = m.Locale.T("access.expand")
		if p.Access.Sections[p.Focus] {
			label = m.Locale.T("access.collapse")
		}
	case "bypass.lan", "bypass.china", "bypass.refresh":
		label = m.Locale.T(p.Focus)
	case "tun.revoke":
		label = m.Locale.T("tun.revoke")
	case "ports.apply":
		label = m.Locale.T(p.ApplyLabelKey())
	case "ports.retry":
		label = m.Locale.T("ports.retry")
	default:
		if strings.HasPrefix(p.Focus, ModePrefix) || strings.HasPrefix(p.Focus, IPv6Prefix) {
			return m.Locale.T("dns.choiceKeys")
		}
		if strings.HasPrefix(p.Focus, CopyAccountPrefix) {
			label = m.Locale.T("access.copyAddress")
		}
		if strings.HasPrefix(p.Focus, "ports.auth.remove.") {
			label = m.Locale.T("access.authRemove")
		}
		if p.Field(p.Focus) != nil {
			label = m.Locale.T("profile_settings.save")
		}
		if strings.HasSuffix(p.Focus, ".clear") {
			label = m.Locale.T("navigation.hints.clear")
		}
	}
	if label == "" {
		return m.Locale.T("navigation.hints.browse")
	}
	return m.Locale.T("navigation.hints.control", label)
}
