package overview

import (
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
)

func runtimeStatus(s app.RuntimeSnapshot, received, pending bool, installed bool, locale i18n.Localizer) string {
	if !installed {
		return locale.T("runtime.status.not_installed")
	}
	if !received {
		if pending {
			return locale.T("runtime.status.connecting")
		}
		return locale.T("runtime.status.waiting")
	}
	switch s.Service.State {
	case "activating":
		return locale.T("runtime.status.starting")
	case "deactivating":
		return locale.T("runtime.status.stopping")
	case "failed":
		return locale.T("runtime.status.failed")
	}
	switch s.State {
	case "stopped":
		return locale.T("runtime.status.stopped")
	case "unsupported":
		return locale.T("runtime.status.management_unavailable")
	case "uninstalled":
		return locale.T("runtime.status.not_installed")
	case "unavailable":
		return locale.T("runtime.status.api_unavailable")
	case "ready":
		if s.Traffic == nil || s.Connections == nil || s.Memory == nil {
			return locale.T("runtime.status.partial")
		}
		return locale.T("runtime.status.live")
	default:
		return locale.T("runtime.status.connecting")
	}
}
