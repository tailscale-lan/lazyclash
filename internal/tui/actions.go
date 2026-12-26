package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

// Clicks and keyboard activation share the same exceptions during a write.
func (m *Model) pageActionAvailable(id string) bool {
	return !m.busy || id == "menu" || id == settings.GeoID || id == "key-hints.toggle" ||
		id == "profiles.install" || id == profiles.CancelImportID || settings.IsTabID(id)
}

func (m *Model) activate(id string) tea.Cmd {
	return m.activateControl(id, nil)
}

func (m *Model) livePage() bool {
	switch m.page {
	case "proxies", "connections", "rules", "logs":
		return true
	}
	return false
}

func (m *Model) activateControl(id string, key *tea.KeyPressMsg) tea.Cmd {
	if id == settings.GeoID && m.busy {
		return m.manageGeo()
	}
	if handled, cmd := m.activateSwitch(id, key); handled {
		return cmd
	}
	if handled, cmd := m.clearInputField(id); handled {
		return cmd
	}
	if m.page == "proxies" && (strings.HasPrefix(id, "proxies.") || strings.HasPrefix(id, "group.") || strings.HasPrefix(id, "node.")) {
		return m.proxyActivate(id)
	}
	if strings.HasPrefix(id, "setup.") {
		return m.inlineInstallActivate(id)
	}
	if id == "content" {
		return nil
	}
	if strings.HasPrefix(id, "overview.card.") {
		m.overviewCardKey("enter")
		return nil
	}
	if m.notificationAction(id) {
		return nil
	}
	if handled, cmd := m.profileAction(id); handled {
		return cmd
	}
	if handled, cmd := m.overviewAction(id); handled {
		return cmd
	}
	if handled, cmd := m.settingsAction(id); handled {
		return cmd
	}
	// A new status sample can invalidate a recovery action between display
	// and activation. Never carry a stale install or start into the next state.
	if m.livePage() && (id == "core.start" || id == "card.install") {
		if current, _ := m.corePageAction(); current != id || m.busy || m.quitting || key != nil && key.IsRepeat {
			return nil
		}
		// These shared controls bypass the page's own search focus handler.
		m.blurPageEditors()
	}
	switch id {
	case returnRuleID:
		if key == nil || !key.IsRepeat {
			m.returnToRule()
		}
		return nil
	case "snapshot.retry":
		state, _ := m.corePageState()
		retryService := m.livePage() && state == "unavailable" && m.snapshot.Service.State != "unsupported"
		if (!m.snapshotReady || (m.listsStale() || retryService) && m.statusCancel == nil) && !m.busy && !m.quitting {
			m.blurPageEditors()
			return m.refresh()
		}
		return nil
	case "card.install", "core.install":
		return m.openWizard(false)
	case "card.start":
		return m.serviceAction("start")
	case "core.start", "core.stop", "core.restart":
		// Other pages retain their existing recovery/start actions. Overview
		// exposes only its observed-state toggle.
		if m.page != "overview" {
			return m.serviceAction(strings.TrimPrefix(id, "core."))
		}
		return nil
	}
	switch {
	case strings.HasPrefix(id, "logs."):
		return m.logsActivate(id)
	case strings.HasPrefix(id, "rule.") || strings.HasPrefix(id, "rules."):
		return m.applyRuleAction(m.rulesView().Activate(id))
	case strings.HasPrefix(id, "connection.") || strings.HasPrefix(id, "conn."):
		return m.connectionActivate(id)
	case strings.HasPrefix(id, "nav."):
		m.enterContent()
	case id == "menu":
		if m.sidebarOpen {
			m.sidebarOpen, m.focus = false, "menu"
		} else {
			m.openDrawer()
		}
	case id == "install":
		return m.openWizard(false)
	case id == "network":
		m.openDownloads()
	case id == "import" || id == "add":
		return m.openForm()
	case id == "start" || id == "stop" || id == "restart":
		return m.serviceAction(id)
	case strings.HasPrefix(id, "mode."):
		switch m.page {
		case "overview":
			control, _ := m.overviewFrame().ModeControl()
			if !control.Enabled(id) {
				return nil
			}
		case "proxies":
			if !m.proxyFrame().ModeControl().Enabled(id) {
				return nil
			}
		default:
			return nil
		}
		return m.activateMode(id)
	}
	return nil
}
