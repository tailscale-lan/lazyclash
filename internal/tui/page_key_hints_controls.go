package tui

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func (m *Model) controlActionHelp(label string) string {
	if m.page == "settings" {
		width := m.viewport().Width
		if width >= settings.ColumnsMinWidth {
			return m.tr("settings.columnsActionHelp", label)
		}
		return m.tr("settings.actionHelp", label)
	}
	return m.tr("navigation.controls.activate", label)
}

func (m *Model) profilesContextHelp() string {
	ids := profileview.IDs(m.snapshot.Profiles)
	keys := m.profilesKeyHelp(len(ids))
	if m.hover == "" || !m.snapshot.Installed || !m.profileMenuAvailable() || m.profilesUI.Drag.Active() {
		return keys
	}
	// A click on the title also selects the card. Its drag grip never does.
	index, ok := profiles.ActionIndex(m.hover, profiles.DragPrefix, len(ids))
	if !ok {
		index, ok = profiles.ActionIndex(m.hover, "profile.", len(ids))
	}
	if ok && ids[index] != m.snapshot.Applied {
		return m.tr("navigation.profiles.click") + " " + m.tr("profile_menu.use") + " · " + keys
	}
	return keys
}

func (m *Model) profilesKeyHelp(count int) string {
	if m.focus == "profiles.url" {
		if !m.profilesUI.PasteDeadline.IsZero() {
			return m.tr("profiles.clipboard_waiting")
		}
		if m.profilesUI.Source() == "" {
			return m.tr("navigation.profiles.inputEmpty")
		}
		return m.tr("navigation.profiles.importing")
	}
	base := m.tr("navigation.profiles.controls")
	if m.profilesNeedCore() && count == 0 {
		base = m.tr("navigation.hints.back")
	}

	action := ""
	switch m.focus {
	case "profiles.install":
		action = m.tr("profiles.go_install")
		if m.width < frame.SidebarMinWidth {
			action = m.tr("profiles.go_install_short")
		}
	case "profiles.url.clear":
		action = m.tr("navigation.controls.clear")
	case "profiles.url.paste":
		action = m.tr("profiles.paste")
	case "profiles.add":
		action = m.tr("profiles.add")
	case "profiles.create":
		action = m.tr("profiles.create")
	case profileGlobalOverrideAction:
		action = m.tr("customization.global_menu")
	case "profiles.runtime":
		action = m.tr("profiles.view_runtime")
	case "profiles.update-all":
		if count > 0 {
			return m.tr("navigation.updateProfiles")
		}
	case "page.refresh":
		return m.tr("navigation.refresh")
	}
	if _, ok := profiles.ActionIndex(m.focus, "profile.", count); ok {
		return m.tr("navigation.profiles")
	}
	for _, item := range []struct{ prefix, label string }{
		{"profiles.validate.", "profiles.retry_validation"}, {"profiles.refresh.", "profiles.update"},
		{"profiles.menu.", "navigation.controls.menu"},
	} {
		if _, ok := profiles.ActionIndex(m.focus, item.prefix, count); ok {
			action = m.tr(item.label)
			break
		}
	}
	if action == "" {
		return base
	}
	return "Enter " + action + " · " + base
}

func (m *Model) overviewLinkLabel(id string) string {
	switch id {
	case "core.manage":
		if m.snapshotReady && m.snapshot.Installed && !m.quitting {
			return m.tr("navigation.controls.manageCore")
		}
	case "network.configure":
		return m.tr("dashboard.network.configure")
	case "card.profiles":
		return m.tr(overview.ProfileActionLabel(&m.snapshot))
	case "card.proxies":
		return m.tr("navigation.controls.openProxies")
	}
	return ""
}

func (m *Model) overviewContextHelp() string {
	if hint := m.overviewFrame().WebsiteHelp(); hint != "" {
		return hint
	}
	if label := m.overviewLinkLabel(m.focus); label != "" {
		return m.controlActionHelp(label)
	}
	if m.focus == "ip.refresh" {
		if !m.snapshotReady || !m.overviewFrame().IPRefreshAvailable() {
			return m.tr("navigation.controls.browse")
		}
		return m.controlActionHelp(m.tr("header.refresh"))
	}
	if strings.HasPrefix(m.focus, "mode.") {
		return m.tr("navigation.overview.modeChoice")
	}
	if strings.HasPrefix(m.focus, "overview.card.") {
		if m.overviewFrame().HasControls(m.viewport().Width) {
			return m.tr("overview.cardHint")
		}
		return m.tr("navigation.overview.readOnlyCard")
	}
	frame := m.overviewFrame()
	if control, ok := frame.Switch(m.focus); ok {
		if !control.Enabled() {
			return m.tr("navigation.controls.browse")
		}
		var off, on string
		switch m.focus {
		case "core.toggle":
			off, on = "dashboard.settings.stop", frame.CoreStartLabel()
		case "system.toggle":
			return m.controlActionHelp(m.tr(m.navigationOptions().networkView().DesktopAction()))
		case "terminal.toggle":
			if m.snapshot.TerminalProxy.State != "syncing" && m.navigationOptions().networkView().TerminalStatus().Waiting {
				return m.controlActionHelp(m.tr("dashboard.network.undo"))
			}
			off, on = "navigation.controls.disableTerminal", "navigation.controls.enableTerminal"
			if m.snapshot.TerminalCanStart() {
				on = "terminal.startConfirm"
			}
		case "tun.toggle":
			off, on = "navigation.controls.disableTUN", "navigation.controls.reviewTUN"
		}
		if control.On {
			return m.controlActionHelp(m.tr(off))
		}
		return m.controlActionHelp(m.tr(on))
	}
	return m.settingsContextHelp()
}

func (m *Model) settingsContextHelp() string {
	var label string
	if settings.IsTabID(m.focus) {
		return m.tr("settings.tabHelp")
	}
	if m.page == "settings" && (m.focus == "settings.geoAutoUpdate" || m.focus == "settings.geoUpdateInterval") {
		return m.controlActionHelp(m.tr(m.focus)) + " · " + m.tr("settings.geoRestart")
	}
	if _, ok := clientSettings[m.focus]; ok {
		return m.controlActionHelp(m.tr("settings.editValue", m.tr(m.focus)))
	}
	switch m.focus {
	case settings.GeoID:
		label = settings.GeoAction(m.snapshot.Service.Active, false)
	case "settings.copyProxyAddress":
		return m.controlActionHelp(m.tr(settings.CopyAddressHint(m.snapshot.RuntimeSettings.ProxyUserCount, "settings.copyPlainProxyAddress")))
	case "settings.allowLAN", "settings.accessRules", "settings.externalControl", "settings.proxyAuth", "settings.tcpKeepAlive", "settings.dnsOverride":
		return m.controlActionHelp(m.tr("settings.editValue", m.tr(m.focus)))
	case "settings.language":
		label = "settings.chooseLanguage"
	case "settings.startPage":
		label = "settings.chooseStartPage"
	case "settings.iconStyle":
		label = "settings.chooseIconStyle"
	case "settings.theme":
		label = "settings.chooseTheme"
	case settings.AboutID:
		label = "about.title"
	case settings.AdvancedID:
		label = settings.AdvancedID
	case "editor.configure":
		label = "settings.editEditor"
	case settings.AllowLANToggleID:
		return m.controlActionHelp(m.tr("settings.toggleCoreSetting", m.tr("settings.allowLAN")))
	case settings.ExternalControlToggleID:
		return m.controlActionHelp(m.tr("settings.toggleCoreSetting", m.tr("settings.externalControl")))
	case "settings.ipv6", "settings.tcpConcurrent", "settings.storeFakeIP", "settings.unifiedDelay", "settings.etagSupport":
		return m.controlActionHelp(m.tr("settings.toggleCoreSetting", m.tr(m.focus)))
	case "settings.logLevel", "settings.findProcessMode", "settings.geodataLoader":
		return m.controlActionHelp(m.tr("settings.chooseCoreSetting", m.tr(m.focus)))
	case "key-hints.toggle":
		if m.keyHints.showPending {
			return m.tr("settings.coreSaving", m.tr("dashboard.interface.keyHints"))
		}
		label = "navigation.controls.hideHints"
		if m.keyHints.hidden {
			label = "navigation.controls.showHints"
		}
	case "runtime-settings":
		label = "navigation.controls.editPorts"
	case networkview.SystemDetails:
		label = "network.systemConfig.title"
	case networkview.TerminalDetails:
		label = "network.terminalConfig.title"
	case networkview.BypassDetails:
		label = "network.bypassConfig.title"
	case networkview.TUNDetails:
		label = m.navigationOptions().networkView().TUNSettingsTitleKey()
	case settingsSectionsID:
		return m.tr("navigation.controls.activate", m.tr("settings.jump"))
	case "network.returnOverview", "settings.returnOverview":
		label = "dashboard.website.back"
	case overview.ProfileRefreshID:
		label = "profiles.update"
	case overview.ReapplyModeID:
		label = "dashboard.overview.reapplyMode"
	case overview.RouteMemberID:
		label = "dashboard.overview.switchMember"
	case overview.RouteGroupID:
		label = "navigation.controls.viewGroup"
	case "network":
		label = "settings.downloadSettings"
	case "install", "core.install", "card.install":
		label = "dashboard.action.install"
		if m.snapshot.Installed {
			label = "navigation.controls.manageCore"
		}
	case "import", "add":
		label = "navigation.controls.importProfile"
	case "start", "card.start", "core.start":
		label = "dashboard.settings.start"
	case "stop", "core.stop":
		label = "dashboard.settings.stop"
	case "restart", "core.restart":
		label = "dashboard.action.restart"
	case settings.AutostartID:
		label = settings.AutostartHint(m.snapshot.Service.Enabled)

	}
	if strings.HasPrefix(m.focus, "mode.") {
		label = "navigation.controls.applyMode"
	}
	if label != "" {
		return m.controlActionHelp(m.tr(label))
	}
	return m.tr("navigation.controls.browse")
}
