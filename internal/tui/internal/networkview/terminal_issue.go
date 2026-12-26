package networkview

import (
	"errors"
	"io/fs"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
)

// TerminalIssue carries the translation keys for the overview, settings row
// and optional explanation. Shell diagnostics supply their own details.
type TerminalIssue struct {
	Summary, Reason, Help string
}

func (o State) TerminalIssue() TerminalIssue {
	s := o.Snapshot
	t := s.TerminalProxy
	switch {
	case o.StateUnavailable:
		return TerminalIssue{}
	case TerminalAuthMismatch(s):
		return TerminalIssue{Summary: "dashboard.network.error", Reason: "settings.network.authMismatch"}
	case t.State == "conflict":
		return TerminalIssue{Summary: "dashboard.network.error", Reason: integrationIssue(t)}
	case t.State == "error":
		if t.HookConfirmed {
			return TerminalIssue{Summary: "dashboard.network.error", Reason: "settings.network.syncFailed"}
		}
		return TerminalIssue{Summary: "dashboard.status.unknown", Reason: syncIssue(t)}
	case t.State == "on" || t.RevisionOnly && t.Desired:
		if s.TerminalListenerIssue() != 0 {
			return o.portIssue()
		}
		if s.TerminalBypassesAll() {
			return TerminalIssue{"terminal.allBypassed", "terminal.allBypassed", "bypass.all"}
		}
	case s.Service.Active && s.ServiceError == "" && (!o.HasAutomaticTerminal() && s.TerminalPort <= 0 ||
		(t.State == "off" || t.State == "uninstalled" || t.State == "incomplete") && s.TerminalPortIssue != 0):
		return o.portIssue()
	}
	return TerminalIssue{}
}

func syncIssue(t shellproxy.Status) string {
	if d, ok := errors.AsType[*diag.Error](t.Diagnostic); ok {
		switch d.Code {
		case "diagnostic.shell.ackInvalid":
			return "settings.network.ackInvalid"
		case "diagnostic.shell.ackRead":
			return "settings.network.ackRead"
		}
	}
	return "settings.network.syncUnknown"
}

func (o State) TerminalDiagnostic() string {
	t := o.Snapshot.TerminalProxy
	if o.StateUnavailable || t.Detail == "" || t.State != "conflict" && t.State != "error" {
		return ""
	}
	if path, ok := errors.AsType[*fs.PathError](t.Diagnostic); ok && t.Diagnostic.Error() == t.Detail && errors.Is(path, fs.ErrPermission) {
		return o.Locale.T("network.terminalConfig.readDenied", path.Path)
	}
	return o.Locale.Diagnostic(t.Detail, t.Diagnostic)
}

func integrationIssue(t shellproxy.Status) string {
	if errors.Is(t.Diagnostic, fs.ErrPermission) {
		return "settings.network.fileDenied"
	}
	if d, ok := errors.AsType[*diag.Error](t.Diagnostic); ok {
		switch d.Code {
		case "diagnostic.shell.scriptConflict":
			return "settings.network.scriptChanged"
		case "diagnostic.shell.referenceConflict":
			return "settings.network.hookConflict"
		case "diagnostic.shell.startupMoved":
			return "settings.network.startupChanged"
		}
	}
	return "settings.network.integrationError"
}

func (o State) portIssue() TerminalIssue {
	switch o.Snapshot.TerminalListenerIssue() {
	case app.TerminalCoreStopped:
		return TerminalIssue{"network.manualConfig.stopped", "network.manualConfig.stopped", "terminal.stoppedHelp"}
	case app.TerminalPortDisabled:
		return TerminalIssue{"dashboard.status.unavailable", "settings.network.portDisabled", "network.manualConfig.portDisabled"}
	case app.TerminalBindExcluded:
		return TerminalIssue{"dashboard.status.unavailable", "settings.network.bindExcluded", "network.manualConfig.bindExcluded"}
	case app.TerminalAccessDenied:
		return TerminalIssue{"dashboard.status.unavailable", "settings.network.accessDenied", "network.manualConfig.accessDenied"}
	case app.TerminalProbeFailed:
		return TerminalIssue{"dashboard.status.unknown", "settings.network.probeFailed", "network.manualConfig.probeFailed"}
	default:
		return TerminalIssue{"dashboard.status.unknown", "network.manualConfig.noPort", "network.manualConfig.portUnknown"}
	}
}
