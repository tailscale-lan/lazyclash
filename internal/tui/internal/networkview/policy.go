package networkview

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Detail identifies a settings row and the dialog it opens. Being able to
// open a dialog does not imply permission to change the host or desktop.
type Detail struct {
	ID, Kind string
}

const (
	TerminalDetails = "network.terminalDetails"
	SystemDetails   = "network.systemDetails"
	TUNDetails      = "network.tunDetails"
	BypassDetails   = "network.bypassDetails"
)

func (o State) HasDesktop() bool {
	// A desktop may still need releasing after removal of the managed core.
	return o.Snapshot.Capabilities.SystemProxy.Supported && (o.Snapshot.Installed || o.Snapshot.SystemProxy.CanDisable)
}

func (o State) Details() []Detail {
	desktop := Detail{SystemDetails, "system"}
	if o.Snapshot.Installed {
		return []Detail{
			{TerminalDetails, "terminal"},
			desktop,
			{TUNDetails, "tun"},
			{BypassDetails, "bypass"},
		}
	}
	if o.HasDesktop() {
		return []Detail{desktop}
	}
	return nil
}

func (o State) FirstDetail() string {
	if rows := o.Details(); len(rows) > 0 {
		return rows[0].ID
	}
	return ""
}

func (o State) CanOpenSettings() bool { return o.FirstDetail() != "" }

func (o State) CanConfigure() bool {
	return !o.Busy && !o.StateUnavailable && o.CanOpenSettings()
}

// Paint the last saved choice during a write. The state text describes
// whether that choice has taken effect in the shell, desktop or TUN.
func (o State) SliderValue(id string) (bool, bool) {
	o.Busy, o.PendingOperation = false, ""
	var control widget.StatusControl
	switch id {
	case "terminal.toggle":
		control = o.TerminalStatus()
	case "system.toggle":
		control = o.DesktopStatus()
	case "tun.toggle":
		control = o.TUNStatus()
	default:
		return false, false
	}
	return control.Toggle.On, control.Toggle.Enabled()
}

// The desktop can be released without overwriting changes made externally.
// The readback determines the direction; the switch never determines policy.
func (o State) desktop() (on bool, action string) {
	s := o.Snapshot.SystemProxy
	switch s.State {
	case "on":
		on = true
	case "off":
	case "unavailable", "unapplied", "conflict", "error":
		on = s.CanDisable
	default:
		return false, ""
	}
	if !o.HasDesktop() || o.StateUnavailable || o.Busy || o.desktopPending() {
		return on, ""
	}
	switch {
	case on && s.CanDisable && s.State == "conflict":
		action = "system.release"
	case on && s.CanDisable && s.State == "unapplied":
		action = "system.cleanup"
	case on && s.CanDisable:
		action = "system.disable"
	case s.State == "off" && s.CanEnable:
		action = "system.enable"
	}
	return on, action
}

func (o State) desktopPending() bool { return strings.HasPrefix(o.PendingOperation, "system-proxy:") }

func (o State) DesktopAction() string {
	_, action := o.desktop()
	return action
}

func (o State) HasAutomaticTerminal() bool {
	state := o.Snapshot.TerminalProxy.State
	return state != "" && state != "unsupported"
}

// The listener can require authentication even when the saved configuration
// has no accounts. This observation alone cannot tell us which side changed.
func TerminalAuthMismatch(s app.Snapshot) bool {
	return s.TerminalListenerIssue() == app.TerminalAuthMismatch
}

// The terminal switch edits the saved request, not the shell acknowledgment.
// Turning it off must remain possible while waiting for a listener or credentials.
func (o State) terminal() (on bool, action string) {
	s := o.Snapshot
	t := s.TerminalProxy
	on = t.Desired
	if o.StateUnavailable {
		return on, ""
	}
	switch t.State {
	case "off", "disabling":
		on = false
	case "on", "enabling":
		on = true
	case "uninstalled", "incomplete", "pending", "waiting", "syncing", "customized":
		// The saved request remains authoritative while the hook catches up.
	case "error":
		if t.Revision == 0 {
			return on, "" // No trusted direction to invert.
		}
	case "outdated":
		if !o.Busy {
			return on, "terminal.updateIntegration"
		}
		return on, ""
	default:
		return on, ""
	}
	if o.Busy || o.PendingOperation == "terminal-proxy" {
		return on, ""
	}
	if !on {
		if !s.Installed || corestatus.ControlIssue(s, o.Locale) != "" || !s.Service.Active && !s.TerminalCanStart() {
			return on, ""
		}
		switch s.TerminalListenerIssue() {
		case app.TerminalAuthMismatch, app.TerminalPortDisabled, app.TerminalAccessDenied, app.TerminalBindExcluded:
			return on, ""
		}
	}
	return on, "terminal.toggle"
}

func (o State) TerminalAction() string {
	_, action := o.terminal()
	return action
}

func (o State) CanEditTUN() bool {
	return !o.Busy && o.PendingOperation != "tun" && o.TUNIssue() == ""
}

// A route check failed after Mihomo reported an open listener. A missing
// snapshot alone has no such diagnostic and retains the usual policy editor.
func (o State) TUNRoutingUnknown() bool {
	s := o.Snapshot
	return s.Service.Active && s.TUNActual == nil && s.TUNError != ""
}

// Review uncertain routes and confirmed policy mismatches in settings.
func (o State) CanReviewTUN() bool {
	s := o.Snapshot
	mismatch := s.Service.Active && s.TUNActual != nil && *s.TUNActual != s.TUN
	return (o.TUNRoutingUnknown() || mismatch) && o.CanEditTUN()
}

// TUNIssue guards editing and the final host confirmation, not read-only help.
func (o State) TUNIssue() string {
	if o.StateUnavailable {
		return o.Locale.T("dashboard.status.unknown")
	}
	if !o.Snapshot.Capabilities.TUN.Supported {
		return o.Locale.T("dashboard.control.tunHint")
	}
	return corestatus.ControlIssue(o.Snapshot, o.Locale)
}
