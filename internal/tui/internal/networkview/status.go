package networkview

import (
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type State struct {
	Snapshot               app.Snapshot
	Locale                 i18n.Localizer
	PendingOperation       string
	Busy, StateUnavailable bool
	Overview               bool
}

// The overview has a narrow status column. Settings and notifications can
// name the operation, the missing prerequisite or the available manual action.
func (o State) statusText(summary, detail string) string {
	if o.Overview {
		return o.Locale.T(summary)
	}
	return o.Locale.T(detail)
}

func (o State) DesktopStatus() widget.StatusControl {
	control := o.networkStatus()
	on, action := o.desktop()
	control.Toggle.On, control.Toggle.Disabled = on, action == ""
	if !o.HasDesktop() || o.StateUnavailable {
		control.Message = o.Locale.T("dashboard.status.unknown")
		if !o.StateUnavailable {
			control.Message = o.Locale.T("dashboard.status.unavailable")
		}
		return control
	}
	state := o.Snapshot.SystemProxy.State
	switch state {
	case "on", "off":
	case "unavailable", "unapplied", "conflict":
		control.Toggle.Disabled = true
		control.Message, control.Color = o.Locale.T("system.summary."+state), theme.Warning
	case "error":
		control.Toggle.Disabled = true
		control.Message = o.Locale.T("dashboard.status.unknown")
	default:
		control.Message = o.Locale.T("dashboard.status.unknown")
		return control
	}
	if o.desktopPending() {
		control.Toggle.Pending, control.Message = true, o.statusText("dashboard.network.updating", "system.updating")
	}
	return control
}

func (o State) networkStatus() widget.StatusControl {
	return widget.StatusControl{
		Toggle:  widget.Switch{Disabled: o.Busy},
		OnLabel: o.Locale.T("dashboard.network.on"), OffLabel: o.Locale.T("dashboard.network.off"),
	}
}

func (o State) TerminalStatus() widget.StatusControl {
	tr, s := o.Locale.T, o.Snapshot
	t := s.TerminalProxy
	control := o.networkStatus()
	on, action := o.terminal()
	control.Toggle.On, control.Toggle.Disabled = on, action != "terminal.toggle"
	if o.StateUnavailable {
		control.Message = tr("dashboard.status.unknown")
		return control
	}
	if o.PendingOperation == "terminal-proxy" {
		control.Toggle.Pending, control.Color = true, theme.Accent
		control.Message = o.statusText("dashboard.network.updating", "terminal.updating")
		return control
	}
	if issue := o.TerminalIssue(); issue.Summary != "" {
		control.Message = o.statusText(issue.Summary, issue.Reason)
		if issue.Summary == "terminal.allBypassed" || issue.Summary == "network.manualConfig.stopped" {
			control.Color = theme.Warning
		}
		if issue.Summary == "dashboard.network.error" {
			control.Color = theme.Error
		}
		return control
	}
	switch t.State {
	case "off", "on":
	case "uninstalled":
		control.OffLabel = o.statusText("dashboard.network.notSetUp", "settings.network.notSetUp")
	case "incomplete":
		control.OffLabel = tr("dashboard.network.incomplete")
	case "outdated":
		control.Message = o.statusText("dashboard.network.outdated", "settings.network.outdated")
	case "enabling", "disabling":
		if t.RevisionOnly {
			// Undo restored the applied value. Only the hook receipt is outstanding.
			break
		}
		fallthrough
	case "pending", "syncing":
		// A saved request can still be reversed while waiting for the shell.
		control.Waiting, control.Message, control.Color = true, tr("dashboard.network."+t.State), theme.Accent
	case "waiting":
		control.Waiting, control.Color = true, theme.Accent
		control.Message = o.statusText("dashboard.network.waiting", "settings.network.waiting")
	case "customized":
		control.Message = o.statusText("dashboard.network.customized", "settings.network.customized")
	case "", "unsupported":
		control.Message = tr(o.ManualStatusKey())
	default:
		control.Message = tr("dashboard.status.unknown")
	}
	return control
}

func (o State) TUNStatus() widget.StatusControl {
	tr, s := o.Locale.T, o.Snapshot
	control := o.networkStatus()
	// The switch edits the saved policy, including when Mihomo has yet to apply it.
	control.Toggle.On = s.TUN
	switch {
	case o.StateUnavailable:
		control.Toggle.Disabled, control.Message = true, tr("dashboard.status.unknown")
	case !s.Capabilities.TUN.Supported || !s.Installed:
		control.Toggle.Disabled, control.Message = true, tr("dashboard.status.unavailable")
	case o.PendingOperation == "tun":
		control.Toggle.Pending, control.Message = true, o.statusText("dashboard.network.updating", "tun.applying")
	case o.TUNIssue() != "":
		control.Toggle.Disabled, control.Message = true, tr("dashboard.status.unknown")
	case !s.Service.Active && (s.Service.State == "inactive" || s.Service.State == "failed"):
		control.OnLabel = tr("tun.onNextStart")
	case o.TUNRoutingUnknown():
		control.Toggle.Disabled = true
		control.Message = o.statusText("dashboard.status.unknown", "settings.network.routesUnknown")
	case !s.Service.Active || s.TUNActual == nil:
		// The switch retains the saved policy. The status must not imply
		// that the core is running with this policy.
		control.Message, control.Color = tr("dashboard.status.unknown"), theme.Muted
	case *s.TUNActual != s.TUN:
		control.Toggle.Disabled, control.Message, control.Color = true, tr("tun.notApplied"), theme.Warning
	}
	return control
}

func (o State) ManualStatusKey() string {
	switch {
	case o.StateUnavailable || o.Snapshot.ServiceError != "":
		return "dashboard.status.unknown"
	case !o.Snapshot.Service.Active:
		return "network.manualConfig.stopped"
	case o.Snapshot.TerminalPort <= 0:
		issue := o.portIssue()
		if o.Overview {
			return issue.Summary
		}
		return issue.Reason
	case o.Overview:
		return "dashboard.network.manual"
	case shellproxy.ManualShell(o.Snapshot.TerminalProxy.Shell):
		return "network.manualConfig.setup"
	default:
		return "network.manualConfig.address"
	}
}

func ManualPort(s app.Snapshot) int {
	if !s.Service.Active || s.ServiceError != "" || TerminalAuthMismatch(s) {
		return 0
	}
	return s.TerminalPort
}

func ActivationCommand(status shellproxy.Status) string {
	if status.State == "pending" && status.Pending {
		return status.ActivationCommand
	}
	return ""
}

func (o State) HostTUN() bool {
	c := o.Snapshot.Capabilities
	return c.TUNScope == "host" || c.TUNScope == "" && c.Scope == "system"
}

func (o State) TUNSettingsTitleKey() string {
	if o.HostTUN() {
		return "network.tunConfig.hostTitle"
	}
	return "network.tunConfig.title"
}

func (o State) TUNLabel() string {
	if o.HostTUN() {
		return o.Locale.T("dashboard.network.tun")
	}
	return o.Locale.T("dashboard.network.virtualNIC")
}
