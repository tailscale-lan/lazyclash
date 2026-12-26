package corestatus

import (
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func Unsupported(s app.Snapshot) bool {
	capability := s.Capabilities.Runtime
	return s.Service.State == "unsupported" || !capability.Supported && (s.Capabilities.Scope != "" || capability.Reason != "")
}

func StartLimited(s app.Snapshot) bool {
	return s.ServiceError == "" &&
		s.Service.State == "failed" && s.Service.Result == "start-limit-hit"
}

// Stopping remains available for recovery while service status is uncertain or
// a transition is in progress. The application still verifies service ownership.
func StopIssue(s app.Snapshot, locales ...i18n.Localizer) string {
	var locale i18n.Localizer
	if len(locales) > 0 {
		locale = locales[0]
	}
	if !s.Installed {
		return locale.T("runtime.not_installed")
	}
	if Unsupported(s) {
		if reason := layout.Clean(s.Capabilities.Runtime.Reason); reason != "" {
			return locale.Detail(reason)
		}
		return locale.T("runtime.management_unavailable")
	}
	return ""
}

func ControlIssue(s app.Snapshot, locales ...i18n.Localizer) string {
	var locale i18n.Localizer
	if len(locales) > 0 {
		locale = locales[0]
	}
	if issue := StopIssue(s, locale); issue != "" {
		return issue
	}
	if s.ServiceError != "" {
		return layout.Clean(locale.Diagnostic(s.ServiceError, s.ServiceDiagnostic))
	}
	switch s.Service.State {
	case "activating", "deactivating", "reloading":
		return locale.T("runtime.transition")
	}
	return ""
}

func InstallIssue(s app.Snapshot, locale i18n.Localizer) string {
	runtime := s.Capabilities.Runtime
	if runtime.Supported || runtime.Reason == "" && s.Service.State != "unsupported" {
		return ""
	}
	reason := runtime.Reason
	if reason == "" {
		reason = s.ServiceError
	}
	if reason == "" {
		return locale.T("diagnostic.service.platform")
	}
	return layout.Clean(locale.Diagnostic(reason, s.ServiceDiagnostic))
}

func ManagerName(locale i18n.Localizer, c app.Capabilities) string {
	if c.Runtime.Supported && (c.Backend == service.SystemdBackend || c.Backend == service.BuiltinBackend) {
		return locale.T("runtime.backend." + c.Backend)
	}
	return ""
}

func ManagerLabel(locale i18n.Localizer, c app.Capabilities) string {
	if manager := ManagerName(locale, c); manager != "" {
		switch c.Scope {
		case "system":
			return locale.T("dashboard.setup.systemManager", manager)
		case "user":
			return locale.T("dashboard.setup.userManager", manager)
		}
	}
	return locale.T("dashboard.status.unavailable")
}

func AutostartKnown(s app.Snapshot) bool {
	return s.Capabilities.Autostart.Supported && s.ServiceError == "" && (s.Service.EnableState == "enabled" || s.Service.EnableState == "disabled")
}
