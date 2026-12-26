package core

import (
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func updateStatusLabel(locale i18n.Localizer, status mihomo.UpdateStatus) string {
	switch status {
	case mihomo.UpdateCurrent:
		return locale.T("core_update.current")
	case mihomo.UpdateAvailable:
		return locale.T("core_update.available")
	case mihomo.UpdateAhead:
		return locale.T("core_update.ahead")
	case mihomo.UpdateIncomparable:
		return locale.T("core_update.incomparable")
	case mihomo.UpdateNotInstalled:
		return locale.T("core_update.not_installed")
	case mihomo.UpdateUnavailable:
		return locale.T("core_update.unavailable")
	default:
		return ""
	}
}

func StepLabel(locale i18n.Localizer, step Step) string {
	switch step {
	case Manage:
		return locale.T("wizard.manage.title")
	case Source:
		return locale.T("wizard.step.version")
	case Confirm, Remove:
		return locale.T("wizard.step.confirm")
	case Installing:
		return locale.T("wizard.step.installing")
	case Result:
		return locale.T("wizard.step.result")
	default:
		return layout.Clean(string(step))
	}
}
