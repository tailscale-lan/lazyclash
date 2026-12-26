package tui

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func listTarget(id string) bool {
	if strings.HasPrefix(id, "profile.") {
		_, err := strconv.Atoi(strings.TrimPrefix(id, "profile."))
		return err == nil
	}
	for _, prefix := range []string{"provider.row.", "connection.", "rule.", "group.", "node."} {
		if strings.HasPrefix(id, prefix) {
			return true
		}
	}
	return false
}

// Navigation and the active list each form one Tab stop; arrows move inside
// those groups. Keep the unshifted body regions for scrolling in this key event.
func (m *Model) tabTargets() (controls, body []layout.Region) {
	if m.providersOpen {
		return m.providers.Controls(), nil
	}
	if m.sidebarOpen {
		return []layout.Region{{ID: "nav." + m.page}}, nil
	}
	var list layout.Region
	o := m.layoutOptions()
	g := dashboardGeometry(o)
	if g.Sidebar {
		controls = append(controls, layout.Region{ID: "nav." + m.page})
	} else if !o.installOnly {
		controls = append(controls, layout.Region{ID: "menu"})
	}
	first := len(controls)
	for _, target := range m.targets {
		if !target.TooltipOnly() && target.ID != "menu" && target.ID != "logo" && !strings.HasPrefix(target.ID, "nav.") && (target.Y < g.Y || strings.HasPrefix(target.ID, "notification.")) {
			controls = append(controls, target)
		}
	}
	body = m.contentTargets()
	// Each subscription card has its own action group. Keep the card and
	// its buttons adjacent in both directions, including in a multi-column grid.
	profileActions := m.page == "profiles" && !m.busy && !m.quitting
	if profileActions || m.page == "settings" {
		controls = slices.Grow(controls, len(body))
	}
	var groupedCards []layout.Region
	for _, target := range body {
		target.X += g.X
		target.Y += g.Y
		switch target.ID {
		case "overview.card.dashboard.control.core", "overview.card.dashboard.profile.title", "overview.card.dashboard.overview.network":
			groupedCards = append(groupedCards, target)
		}
		if profileActions && target.TitleRow != 0 {
			controls = append(controls, target)
		} else if listTarget(target.ID) || strings.HasPrefix(target.ID, "proxies.delay.") || strings.HasPrefix(target.ID, "overview.card.") || target.ID == "logs.list" {
			if list.ID == "" || list.ID != m.focus && target.ID == m.focus {
				list = target
			}
		} else {
			controls = append(controls, target)
		}
	}
	// Pages made up of controls need a body stop only when none are available.
	controlsOnly := m.page == "settings" ||
		m.page == "overview" && m.inlineInstallVisible() && m.inlineInstallState().Step != core.Installing ||
		m.page == "profiles" && m.snapshotReady ||
		m.page == "proxies" && m.proxyFrame().SearchVisible()
	if len(body) == 0 || list.ID == "" && !controlsOnly || m.focus == "content" {
		list = layout.Region{ID: "content", X: g.X, Y: g.Y, W: g.Width, H: 1}
	}
	if list.ID != "" {
		controls = append(controls, list)
	}
	tabPosition := func(r layout.Region) (int, int) {
		if r.TitleRow != 0 && (profileActions || strings.HasPrefix(r.ID, "proxies.")) {
			return r.Anchor().Y, r.X
		}
		// Settings already provides card-by-card reading order, including
		// the active tab and its pane. Keep it intact across both columns.
		if m.page == "settings" && r.Y >= g.Y && r.ID != "content" && !strings.HasPrefix(r.ID, "notification.") {
			return g.Y + 1, g.X
		}
		// Visit grouped overview controls in renderer order, before
		// moving to the neighboring column.
		if !strings.HasPrefix(r.ID, "notification.") {
			for _, card := range groupedCards {
				if r.ID != card.ID && layout.Overlap(r, card) {
					return card.Y + 1, card.X
				}
			}
		}
		// Read framed searches at their text row, alongside scope controls,
		// rather than placing the frame's top before controls to its left.
		if r.H == 3 && searchClearID(r.ID) != "" {
			r.Y++
		}
		return r.Y, r.X
	}
	sort.SliceStable(controls[first:], func(i, j int) bool {
		ay, ax := tabPosition(controls[i+first])
		by, bx := tabPosition(controls[j+first])
		if ay == by {
			return ax < bx
		}
		return ay < by
	})
	return controls, body
}

func (m *Model) openDrawer() {
	m.blurInlineInput()
	m.blurPageEditors()
	m.sidebarOpen, m.sidebar.reveal = true, true
	m.focus = "nav." + m.page
}

func (m *Model) navigationKey(k tea.KeyPressMsg) bool {
	if m.focus == "menu" {
		switch k.String() {
		case "up", "k", "down", "j":
			m.openDrawer()
			return true
		}
	}
	if !strings.HasPrefix(m.focus, "nav.") {
		return false
	}
	if k.String() == "right" || k.String() == "l" {
		m.enterContent()
		return true
	}
	pages := prefs.StartPages()
	index := 0
	for i, page := range pages {
		if page == m.page {
			index = i
			break
		}
	}
	switch k.String() {
	case "up", "k":
		index = max(0, index-1)
	case "down", "j":
		index = min(len(pages)-1, index+1)
	case "home":
		index = 0
	case "end":
		index = len(pages) - 1
	default:
		return false
	}
	m.browsePage(pages[index])
	return true
}

func (m *Model) bodyListKey(k tea.KeyPressMsg) bool {
	if m.page != "proxies" || strings.HasPrefix(m.focus, "nav.") {
		return false
	}
	switch k.String() {
	case "up", "k", "down", "j":
		frame := m.proxyFrame()
		handled := frame.ListKey(k)
		m.applyProxyFrame(frame)
		return handled
	default:
		return false
	}
}

func (m *Model) revealBodyTarget(hit layout.Region) {
	if m.page == "proxies" {
		frame := m.proxyFrame()
		frame.Reveal(hit)
		m.scroll = frame.Scroll
		return
	}
	g := m.viewport()
	m.scroll = layout.RevealScroll(m.scroll, max(1, g.Height), 0, hit)
}

func (m *Model) contextHelp() string { return m.contextHints().String() }

// Keep command bindings intact for the footer. Modal instructions and
// composite legends are supplied by the owning page in its current locale.
func (m *Model) contextHints() shortcuts.Hints {
	layer := m.inputLayer()
	if layer == layerConnection {
		return m.connectionHints()
	}
	if layer == layerPage && m.inlineInstallFocused() {
		return shortcuts.Legend(m.inlineInstallHint())
	}
	if text := m.contextOverride(layer); text != "" {
		return shortcuts.Legend(text)
	}
	switch m.page {
	case "connections":
		return m.connectionHints()
	case "rules":
		return m.rulesView().Hints()
	case "logs":
		return m.logs.Hints(m.locale, m.focus, m.coreListIdle(), m.logStreamAvailable())
	case "profiles":
		return shortcuts.Legend(m.profilesContextHelp())
	case "proxies":
		hints := m.proxyFrame().Hints()
		if label := m.returnRuleLabel(); label != "" && !m.proxies.Editing {
			hints.Add(shortcuts.ReturnRule, label)
		}
		return hints
	case "overview":
		return shortcuts.Legend(m.overviewContextHelp())
	case "settings":
		return shortcuts.Legend(m.settingsContextHelp())
	default:
		return shortcuts.Legend(m.tr("navigation.default"))
	}
}

func (m *Model) contextOverride(layer inputLayer) string {
	switch layer {
	case layerMenu:
		if m.routeMembers != nil && m.menu.SelectedIndex() >= 0 {
			return m.tr("dashboard.overview.memberKeys")
		}
		if m.profileDialogs.menuProfile != "" && m.menu.SelectedIndex() >= 0 && profileview.Info(&m.snapshot, m.profileDialogs.menuProfile).Kind == "remote" {
			switch m.menu.SelectedItem().ID {
			case "edit-config", "edit-config-external":
				return m.tr("profile_editor.replaced")
			}
		}
		if m.menu.SelectedIndex() < 0 {
			return m.tr("navigation.hints.menuClose")
		}
		return m.tr("navigation.actionMenu")
	case layerNetwork:
		return m.networkEditor().Help(m.canConfigureTUN())
	case layerMirrorGuide:
		return m.tr("wizard.help")
	case layerWizard:
		switch {
		case m.job == "save-network":
			return m.tr("navigation.hints.quit")
		case m.downloads.Open:
			return m.tr("wizard.network.help")
		case m.busy:
			return m.tr("wizard.busy_help")
		default:
			return m.tr("wizard.help") + " · " + m.tr("navigation.hints.quit")
		}
	case layerNotice:
		return m.tr("notification.hints.detail")
	case layerForm:
		return m.formHelp()
	case layerProviders:
		return m.providerFrame().ContextHelp()
	case layerNumber:
		if m.settings.Number.Invalid {
			return m.tr("settings.numberInvalid")
		}
		return m.tr("settings.saveKeys")
	case layerDrawer:
		return m.tr("navigation.drawer")
	}
	// Editors supply their own bindings before navigation and page actions.
	if m.page == "profiles" && m.focus == "profiles.url" && !m.busy && !m.quitting ||
		m.page == "connections" && m.connections.Editing || m.page == "proxies" && m.proxies.Editing ||
		m.page == "rules" && m.rules.Editing || m.page == "logs" && m.logs.Editing() {
		return ""
	}
	if strings.HasPrefix(m.focus, "notification.") {
		return m.notificationContextHelp()
	}
	if hint := m.profileView().DragHelp(); hint != "" {
		return hint
	}
	if m.page == "overview" && !m.busy && !m.quitting {
		if label := m.overviewLinkLabel(m.hover); label != "" {
			return m.tr("navigation.profiles.click") + " " + label
		}
	}
	if strings.HasPrefix(m.focus, "nav.") || m.focus == "menu" {
		hint := m.tr("navigation.sidebar")
		if m.focus == "menu" {
			hint = m.tr("navigation.menu")
		}
		if m.page == "proxies" && m.proxyFrame().CanFocusSearch() {
			hint += " · " + m.tr("navigation.proxies.searchKey")
		}
		return hint
	}
	if m.importingProfile() && m.page == "profiles" {
		return m.tr("profiles.import_cancel_keys")
	}
	if m.busy && !savingSettingsSwitch(m.page, m.notification.operation.Key) {
		if m.page == "settings" && m.focus == settings.GeoID && m.notification.operation.Key == m.focus {
			return m.tr("navigation.controls.activate", m.tr(settings.GeoAction(m.snapshot.Service.Active, true)))
		}
		return m.tr("navigation.hints.busy")
	}
	if m.livePage() && (m.focus == "core.start" || m.focus == "card.install") {
		if id, label := m.corePageAction(); id == m.focus && !m.quitting {
			return m.tr("navigation.controls.activate", label)
		}
		return m.tr("navigation.hints.browse")
	}
	if m.livePage() && m.focus == "snapshot.retry" {
		return m.controlActionHelp(m.tr("empty.retry"))
	}
	if m.focus == "core.start" || m.focus == "core.install" || m.focus == "snapshot.retry" {
		return m.tr("navigation.default")
	}
	if m.page == "proxies" || m.page == "rules" {
		if header := m.pageHeader(); header.owns(m.focus) {
			if !header.enabled(m.focus) {
				return m.tr("navigation.hints.browse")
			}
			switch m.focus {
			case "mode.rule", "mode.global", "mode.direct":
				return m.tr("providers.mode_hint")
			case returnRuleID:
				return m.controlActionHelp(m.returnRuleLabel())
			case "rules.providers":
				return m.tr("providers.rules_hint")
			case "proxies.providers":
				return m.tr("providers.open_hint")
			}
		}
	}
	return ""
}

func (m *Model) formHelp() string {
	if m.form == "website-list" {
		if m.overview.Dragging() || m.overview.WebsiteIndex(m.hover) >= 0 || m.hover == "" && m.overview.WebsiteIndex(m.focus) >= 0 {
			return m.overviewFrame().WebsiteHelp()
		}
		return m.tr("dashboard.website.listKeys")
	}
	if m.form == "website-editor" {
		if m.busy {
			if m.opCtx.Err() != nil {
				return m.tr("model.canceling")
			}
			return m.tr("websiteEditor.cancelSave")
		}
		return m.tr("websiteEditor.keys")
	}
	if m.profileFieldsForm() {
		if m.importingProfile() {
			return m.tr("profiles.import_cancel_keys")
		}
		if strings.HasPrefix(m.focus, "notification.") {
			return m.notificationContextHelp()
		}
		if m.busy || m.quitting {
			return m.tr("navigation.hints.busy")
		}
		hint := m.tr("profiles.create_footer")
		if m.profileDialogs.fields.field == profileCreateSource {
			if _, ok := m.paths.SelectedPath(); ok {
				hint = m.tr("profiles.create_path_keys")
			} else if m.form == "profile-create" && strings.TrimSpace(m.profileDialogs.fields.source.Value()) != "" {
				hint = m.tr("profiles.create_source_keys")
			}
		} else {
			for _, action := range m.profileFormActions() {
				if m.profileDialogs.fields.field == action.field {
					hint = m.tr("navigation.hints.form", m.tr(action.label))
					break
				}
			}
		}
		if m.profileDialogs.fields.scrollable {
			hint += " · " + m.tr("profiles.form_scroll")
		}
		return hint
	}
	switch m.form {
	case clientUpdateForm:
		return m.tr("client_update.keys")
	case "editor-preference", "source", clientPreferenceForm:
		return m.textFormHelp()
	case customizationForm:
		return m.customizationHelp()
	case "runtime-config":
		if m.profileDialogs.runtimeConfig.Input.Focused() {
			return m.tr("profiles.runtime_search_keys")
		}
		if m.profileDialogs.runtimeConfig.Diff != nil {
			return m.tr("customization.workspace.expanded_diff_keys")
		}
		return m.tr("profiles.runtime_keys")
	case "profile-delete":
		return m.profileDeleteContextHelp()
	case "profile-document":
		if m.busy {
			if m.job == "profile.document.edit" {
				return m.tr("navigation.hints.quit")
			}
			return m.tr("websiteEditor.cancelSave")
		}
		if inline := m.profileDialogs.editor.inline; inline != nil {
			if inline.discardPrompt() {
				return m.tr("customization.keys")
			}
			if inline.area != nil {
				return m.tr("customization.editor.yaml_keys")
			}
			return m.tr("navigation.hints.dialogBack")
		}
		close := m.profileEditorAction(editorRecoveryClose)
		action := m.profileEditorAction(m.profileDialogs.editor.action)
		return m.tr("navigation.hints.recovery", m.tr(action.labelKey), m.tr(close.labelKey))
	case terminalForm:
		label, confirm := m.terminalPrompt.labels()
		if m.terminalPrompt.focus == "terminalPrompt.confirm" {
			label = confirm
		}
		return m.tr("navigation.hints.form", m.tr(label))
	case iconPreviewForm:
		label := "wizard.cancel"
		if m.iconPreviewFocus == "icons.confirm" {
			label = "settings.iconStyle.confirm"
		}
		return m.tr("navigation.hints.form", m.tr(label))
	case lingerForm:
		label := "wizard.cancel"
		if m.lingerFocus == "linger.confirm" {
			label = "settings.linger.confirm"
		}
		return m.tr("navigation.hints.form", m.tr(label))
	case "tun-confirm":
		label := "wizard.cancel"
		if m.tunFocus == "tun.confirm" {
			label = m.tunConfirm.action()
		}
		return m.tr("navigation.hints.form", m.tr(label))
	}
	return m.tr("navigation.hints.dialogBack")
}
