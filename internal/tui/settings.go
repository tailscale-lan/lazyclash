package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func (m *Model) settingsAction(id string) (bool, tea.Cmd) {
	if settings.IsTabID(id) {
		if m.settings.SelectTab(id) {
			m.focusBodyControl(id)
		}
		return true, nil
	}
	if _, ok := clientSettings[id]; ok {
		return true, m.openClientSetting(id)
	}
	switch id {
	case settingsSectionsID:
		m.openSettingsSections()
		return true, nil
	case settings.AdvancedID:
		return true, m.openAdvancedSettings()
	case "runtime-settings":
		return true, m.openNetwork("proxy")
	case "settings.allowLAN":
		return true, m.openNetwork("lan")
	case "settings.accessRules":
		return true, m.openNetwork("rules")
	case "settings.copyProxyAddress":
		return true, m.copyProxyAddress()
	case "settings.externalControl":
		return true, m.openNetwork("control")
	case "settings.proxyAuth":
		return true, m.openNetwork("auth")
	case "settings.tcpKeepAlive", "settings.dnsOverride":
		m.openCoreEditor(id)
		return true, nil
	case "settings.geoUpdateInterval":
		return true, m.openCoreNumber(id)
	case settings.GeoID:
		return true, m.manageGeo()
	case "settings.language", "settings.startPage", "settings.theme", "settings.iconStyle", "settings.logLevel",
		"settings.findProcessMode", "settings.geodataLoader":
		m.openPageSelectionMenu("settings", id, m.navigationOptions().settingsView().Select(id))
		return true, nil
	case settings.AboutID:
		return true, m.openAbout()
	case "editor.configure":
		return true, m.openEditorPreference()
	case networkview.SystemDetails, networkview.TerminalDetails, networkview.TUNDetails, networkview.BypassDetails:
		network := m.navigationOptions().networkView()
		fromOverview := m.page == "overview" && id != networkview.BypassDetails && m.overviewFrame().HasNetworkDetails()
		if (!fromOverview && m.page != "settings") || m.menu.IsOpen() || !m.pageSelectionMenuAvailable(m.page) || !network.CanConfigure() {
			return true, nil
		}
		for _, detail := range network.Details() {
			if detail.ID == id {
				return true, m.openNetwork(detail.Kind)
			}
		}
		return true, nil
	case "network.returnOverview", "settings.returnOverview":
		if m.pageSelectionMenuAvailable("settings") && m.settingsPageHeader().enabled(id) {
			m.navigate("overview")
		}
		return true, nil
	}
	return false, nil
}

func (o dashboardOptions) switchPosition() func(string) *float64 {
	if o.switchMotion != nil {
		return o.switchMotion.position
	}
	return nil
}

func (o dashboardOptions) settingsView() settings.Options {
	return settings.Options{
		Icons:    o.Icons,
		Snapshot: o.Snapshot, Locale: o.Locale, Tab: o.settingsTab, Number: o.coreNumber,
		InitialSnapshot: o.initialSnapshot, BodyHeight: dashboardGeometry(o).Height,
		Focus: o.Focus, Hover: o.Hover, OpenSelect: o.OpenSelect, PendingOperation: o.PendingOperation, CoreAction: o.CoreAction,
		LanguagePreference: o.LanguagePreference, Theme: o.Theme, EffectiveTheme: o.EffectiveTheme,
		StartPage: o.StartPage, EditorCommand: o.EditorCommand, EffectiveEditorCommand: o.EffectiveEditorCommand, DownloadMethod: o.DownloadMethod,
		Busy: o.Busy, Dim: o.Dim, PlainButtons: o.PlainButtons, Monochrome: o.Monochrome,
		CapsuleSwitches: o.CapsuleSwitches, PlainSwitches: o.PlainSwitches, SwitchPosition: o.switchPosition(),
		HideKeyHints: o.HideKeyHints, KeyHintsPending: o.KeyHintsPending, StateUnavailable: o.StateUnavailable,
		ShowKeyHintsPending: o.ShowKeyHintsPending,
		PointerFocus:        o.settingsPointerFocus,
		Tooltips:            o.tooltips != nil,
	}
}

func (m *Model) settingsTabNavigation(key string) bool {
	if m.page != "settings" || m.sidebarOpen {
		return false
	}
	id := m.settings.MoveTab(key, m.focus)
	if id == "" {
		return false
	}
	m.focusBodyControl(id)
	return true
}

func (m *Model) settingsDirectionKey(key string) bool {
	if m.page != "settings" || m.sidebarOpen {
		return false
	}
	o := m.navigationOptions()
	target, back, ok := o.settingsView().Move(dashboardBodyWidth(o), key)
	if !ok {
		return false
	}
	if back {
		m.returnToNavigation()
	} else {
		m.focus = target.ID
		m.revealBodyTarget(target)
	}
	return true
}

func (m *Model) saveCoreSetting(id, key, current, value string) tea.Cmd {
	if value == current || !m.pageSelectionMenuAvailable("settings") || !m.snapshot.Installed {
		return nil
	}
	label := m.tr("settings.coreSaving", m.tr(id))
	saved := m.tr("settings.coreSaved", m.tr(id))
	backend := m.backend
	op := notificationOperation{Key: id, Context: m.tr(id)}
	return m.begin(label, saved, func(ctx context.Context) error {
		return backend.SetCoreSetting(ctx, key, value)
	}, op)
}
