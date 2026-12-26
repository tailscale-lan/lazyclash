package tui

import (
	"errors"
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/internal/routemode"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

// A previous rate limit can outlive its window. Only explain a rejected
// manager command this way, never a new preflight or snapshot error.
func (m *Model) actionFailure(result resultMsg) string {
	key := m.notification.operation.Key
	var cause *diag.Error
	if (key == "service.start" || key == "service.restart" || key == "terminal-proxy") && result.hasSnapshot &&
		corestatus.StartLimited(result.snapshot) && errors.As(result.err, &cause) && cause.Code == "diagnostic.service.control" {
		return m.tr("dashboard.core.startLimit")
	}
	return m.localizeError(result.err)
}

// A resource suffix identifies the item to update on retry. Delivery depends
// on the operation itself and where its result can already be seen.
func (m *Model) announcesSuccess(op notificationOperation) bool {
	page := m.page
	action, _, _ := strings.Cut(op.Key, ":")
	switch action {
	case settings.GeoID, "core.remove", "profile.customization.save", "tun-auth":
		return true
	case "profile.apply", "profile.add", "profile.create", "profile.validate",
		"profile.delete", "profile.refresh", "profile.refresh-all", "service.restart", "terminal-proxy":
		return true
	case "tun", "service.start", "service.stop":
		// A stopped switch alone cannot show that the next-start policy was saved.
		s := m.snapshot.Service
		if page != "overview" || action == "tun" && !s.Active && (s.State == "inactive" || s.State == "failed") {
			return true
		}
		// Fast changes are visible in the overview. If a progress toast
		// actually appeared, replace it with a readable result.
		n := &m.notification
		i := n.Index(op.ID, op.Key)
		return i >= 0 && n.Items[i].Kind == "working" && slices.ContainsFunc(n.Overlays, func(card notice.Overlay) bool {
			return card.ItemID == n.Items[i].ID
		})
	case "system-proxy":
		return page != "overview"
	case "install", "upgrade", "ports-apply":
		return page != op.Page
	default:
		return false
	}
}

// The command has succeeded. Use its own follow-up snapshot to distinguish a
// confirmed change from a saved setting or an unconfirmed live selection.
func (m *Model) controlCompletion(result resultMsg) (string, bool) {
	s, message := result.snapshot, result.success
	key := m.notification.operation.Key
	if key == "tun" && s.Service.Active && m.hasNewerRuntime(&s) && !sameTUNSource(&m.runtime.snapshot, &s) {
		return m.tr("tun.savedUnconfirmed"), true
	}
	switch {
	case key == "terminal-proxy" && networkview.ActivationCommand(s.TerminalProxy) != "":
		return m.tr("terminal.savedActivation"), true
	case key == "terminal-proxy" && s.TerminalProxy.RevisionOnly:
		return m.tr("terminal.unchanged"), false
	case strings.HasPrefix(key, "system-proxy:"):
		p := s.SystemProxy
		if !s.Capabilities.SystemProxy.Supported || key == "system-proxy:enable" && p.State != "on" ||
			key == "system-proxy:disable" && (p.CanDisable || p.State != "off" && p.State != "conflict") {
			return m.tr("system.unconfirmed"), true
		}
	case s.TUNError != "" && (key == "service.start" || key == "service.restart"):
		return m.locale.Diagnostic(s.TUNError, s.TUNDiagnostic), true
	case key == "tun":
		switch {
		case s.ServiceError == "" && !s.Service.Active && (s.Service.State == "inactive" || s.Service.State == "failed"):
			return m.tr("tun.savedForStart"), false
		case s.ServiceError != "" || !s.Service.Active || s.TUNError != "" || s.TUNActual == nil || *s.TUNActual != s.TUN:
			return m.tr("tun.savedUnconfirmed"), true
		case s.TUN:
			return m.tr("tun.enabled"), false
		default:
			return m.tr("tun.disabled"), false
		}
	case key == overview.ReapplyModeID:
		if routemode.Observed(s) == "" || s.Mode.Actual != s.Mode.Desired {
			return m.tr("notification.modeUnconfirmed"), true
		}
	case strings.HasPrefix(key, "mode."):
		requested := strings.TrimPrefix(key, "mode.")
		if s.Mode.Desired != requested || s.ServiceError != "" || (s.Service.Active && (s.Mode.Error != "" || s.APIError != "" || s.Mode.Actual != s.Mode.Desired)) {
			return m.tr("notification.modeUnconfirmed"), true
		}
	case strings.HasPrefix(key, "node.select:") && m.proxies.PendingGroup != "":
		groupName, node := m.proxies.PendingGroup, m.proxies.PendingNode
		if !m.listsStale() && s.Service.Active && s.APIError == "" && s.ServiceError == "" &&
			s.ProxySelection(groupName, node) == m.snapshot.ProxySelection(groupName, node) {
			for _, group := range s.Groups {
				if group.Name == groupName && group.Selectable() && group.Now == node && slices.Contains(group.All, group.Now) {
					return message, false
				}
			}
		}
		return m.tr("notification.nodeUnconfirmed"), true
	}
	return message, false
}
