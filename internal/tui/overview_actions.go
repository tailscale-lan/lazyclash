package tui

import (
	"cmp"
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
)

func (m *Model) serviceAction(action string) tea.Cmd {
	if m.busy || m.quitting {
		return nil
	}
	m.prepareNotification("service."+action, m.tr("notification.service."+action))
	if action != "start" && action != "stop" && action != "restart" {
		m.failure = m.tr("model.unsupported_action")
		return nil
	}
	issue := corestatus.ControlIssue(m.snapshot, m.locale)
	if action == "stop" {
		issue = corestatus.StopIssue(m.snapshot, m.locale)
	}
	if issue != "" {
		m.failure = issue
		return nil
	}
	if action == "start" && !m.snapshot.Service.Active && (m.snapshot.Service.State == "inactive" || m.snapshot.Service.State == "failed") {
		// A start from a live page needs the same fresh observation as the
		// overview switch. Another client may already have started the core.
		return m.setCoreRunning(true)
	}
	backend := m.backend
	return m.begin(m.tr("model.service_"+action), m.tr("model.service_"+action+"_done"), func(ctx context.Context) error {
		return backend.Control(ctx, action)
	}, notificationOperation{Key: "service." + action, Context: m.tr("notification.service." + action)})
}

func (m *Model) overviewAction(id string) (bool, tea.Cmd) {
	if id == "website.all" || strings.HasPrefix(id, "website.site.") {
		return true, m.activateWebsite(id)
	}
	switch id {
	case "website.add":
		if m.pageSelectionMenuAvailable("overview") {
			return true, m.beginWebsiteEdit(prefs.Website{})
		}
		return true, nil
	case "website.viewAll":
		m.openWebsiteList()
		return true, nil
	case "ip.refresh":
		return true, m.syncIPInfo(true)
	case "core.manage":
		if m.page == "overview" && m.snapshotReady && m.snapshot.Installed && !m.busy && !m.quitting {
			m.openOverviewSettings("settings.core", "install")
		}
		return true, nil
	case "card.proxies":
		m.openOverviewProxies()
		return true, nil
	case "card.profiles":
		return true, m.openProfileLibrary()
	case overview.ProfileRefreshID:
		if !m.pageSelectionMenuAvailable("overview") || !m.overviewFrame().CanRefreshProfile() {
			return true, nil
		}
		return true, m.refreshProfile(m.snapshot.Applied)
	case overview.ReapplyModeID:
		control, _ := m.overviewFrame().ModeControl()
		if !m.pageSelectionMenuAvailable("overview") || !control.Enabled(id) {
			return true, nil
		}
		return true, m.begin(m.tr("model.applying_mode"), m.tr("model.mode_reapplied"), m.backend.ReapplySavedMode,
			notificationOperation{Key: id, Context: m.tr("dashboard.overview.reapplyMode")})
	case overview.RouteMemberID:
		m.openRouteMembers()
		return true, nil
	case overview.RouteGroupID:
		d := m.overviewFrame().RuleGroupSelect()
		if len(d.Items) > 1 {
			m.openPageSelectionMenu("overview", id, d)
		}
		return true, nil
	case "network.configure":
		network := m.navigationOptions().networkView()
		if m.pageSelectionMenuAvailable("overview") && network.CanConfigure() {
			m.focus = id
			m.openOverviewSettings("settings.network", network.FirstDetail())
		}
		return true, nil
	}
	return false, nil
}

func (m *Model) openOverviewProxies() {
	index, _ := m.overviewFrame().RouteGroup()
	if index < 0 || !m.proxyFrame().Ready() {
		m.navigate("proxies")
		return
	}
	m.openProxyLink(index, false)
}

// If a fresh observation removes the focused action, keep focus in its card.
func (m *Model) syncNetworkActionFocus() {
	if m.busy {
		return
	}
	o := m.navigationOptions()
	network := o.networkView()
	if m.page == "settings" && m.focus == networkview.SystemDetails && !network.CanOpenSettings() && !m.network.Open {
		m.focus = cmp.Or(network.FirstDetail(), "install")
	}
	if m.page == "overview" {
		m.focus = o.overviewView(dashboardGeometry(o)).NetworkFocus()
	}
}
