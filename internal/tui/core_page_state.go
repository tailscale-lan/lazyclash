package tui

import (
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
)

// An absent core or a clean stop has no live rows. Transitions, failed units
// and unreadable snapshots still need their diagnostic or loading state.
func (m *Model) coreListIdle() bool {
	s := &m.snapshot
	if !m.snapshotReady {
		return false
	}
	if !s.Installed {
		// Platforms without a service manager can still manage saved profiles.
		return s.ServiceError == "" || s.Service.State == "unsupported"
	}
	return s.ServiceError == "" && s.Service.State == "inactive" && !s.Service.Active
}

// Live pages share the confirmed service state. A stopped core is not a failed
// connection, even while the monitor stays subscribed to observe its next start.
func (m *Model) corePageState() (state, label string) {
	if !m.snapshotReady {
		return "", ""
	}
	if corestatus.Unsupported(m.snapshot) {
		return "unsupported", m.tr("runtime.management_unavailable")
	}
	if !m.snapshot.Installed && m.coreListIdle() {
		return "uninstalled", m.tr("runtime.status.not_installed")
	}
	if m.snapshot.ServiceError != "" {
		if m.snapshot.Service.State == "unknown" {
			return "unavailable", m.tr("dashboard.status.unknown")
		}
		return "unavailable", m.tr("dashboard.status.unavailable")
	}
	switch m.snapshot.Service.State {
	case "activating":
		return "transition", m.tr("runtime.status.starting")
	case "deactivating":
		return "transition", m.tr("runtime.status.stopping")
	case "reloading":
		return "transition", m.tr("dashboard.status.reloading")
	case "failed":
		if !m.snapshot.Service.Active {
			return "failed", m.tr("runtime.status.failed")
		}
	case "inactive":
		if !m.snapshot.Service.Active {
			return "stopped", m.tr("runtime.status.stopped")
		}
	case "unknown":
		label, _ = corestatus.Summary(m.snapshot, m.locale)
		return "unavailable", label
	}
	return "", ""
}

func (m *Model) corePageAction() (id, label string) {
	if m.snapshotStale {
		return "", ""
	}
	state, _ := m.corePageState()
	switch state {
	case "uninstalled":
		if !m.installPlatformUnavailable() {
			return "card.install", m.tr("dashboard.action.install")
		}
	case "stopped", "failed":
		if corestatus.ControlIssue(m.snapshot, m.locale) == "" {
			return "core.start", m.tr("dashboard.action.start")
		}
	}
	return "", ""
}
