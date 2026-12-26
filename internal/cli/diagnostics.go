package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/spf13/cobra"
)

func newStatusCommand(backend func() *app.App) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{Use: "status [--json]", Short: "Show the current instance and Mihomo status", Args: noArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		a := backend()
		s, err := a.Snapshot(cmd.Context())
		if err != nil {
			return err
		}
		if asJSON {
			return writeJSON(cmd, s)
		}
		return printStatus(cmd.OutOrStdout(), commandLocale(cmd), a.Name, s)
	}}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print status as JSON")
	return cmd
}

func printStatus(w io.Writer, locale i18n.Localizer, name string, s app.Snapshot) error {
	tr := locale.T
	var summary strings.Builder
	row := func(key, value string) {
		fmt.Fprintf(&summary, "%s  %s\n", tr(key), safe(value))
	}
	scope := tr("cli.status.user")
	if s.Capabilities.Scope == "system" {
		scope = tr("cli.status.system")
	}
	if s.Capabilities.Backend == service.SystemdBackend {
		name += ".service"
	}
	row("cli.status.instance", scope+" · "+name)
	if s.Capabilities.Backend != "" {
		row("cli.status.manager", tr("runtime.backend."+s.Capabilities.Backend))
	}
	if !s.Installed {
		row("cli.status.core", tr("cli.status.installHint"))
	} else {
		state := map[string]string{
			"active": "dashboard.status.running", "inactive": "dashboard.status.stopped",
			"activating": "dashboard.status.starting", "deactivating": "dashboard.status.stopping",
			"reloading": "dashboard.status.reloading", "failed": "dashboard.status.failed",
		}[s.Service.State]
		if s.ServiceError != "" {
			state = "dashboard.status.unavailable"
		}
		row("cli.status.core", cmp.Or(s.Version, tr("dashboard.status.unknown"))+" · "+tr(cmp.Or(state, "dashboard.status.unknown")))
		if s.Service.PID > 0 {
			row("cli.status.corePID", strconv.Itoa(s.Service.PID))
		}
		if s.Service.SupervisorPID > 0 {
			row("cli.status.supervisorPID", strconv.Itoa(s.Service.SupervisorPID))
		}
		if s.RunningVersion != "" && s.RunningVersion != s.Version {
			row("cli.status.runningVersion", s.RunningVersion)
		}
		userinfo := ""
		if s.ProxyAddressRequiresAuth() {
			userinfo = tr("settings.proxyUserinfo")
		}
		address := locale.ProxyAddress(s.RuntimeSettings.ProxyAddress(userinfo))
		width := 0
		if out, ok := w.(*os.File); ok {
			if cols, _, err := term.GetSize(out.Fd()); err == nil {
				width = cols
			}
		}
		fmt.Fprintln(&summary, statusProxyLine(tr("cli.status.proxy"), cmp.Or(address, tr("dashboard.status.disabled")), width))
		api := tr("cli.status.apiIdle")
		if s.ServiceError != "" || s.Service.Active && s.APIError != "" {
			api = tr("dashboard.status.unavailable")
		} else if s.Service.Active {
			api = tr("cli.status.available")
		}
		row("cli.status.api", api)
		if s.ControlSocket != "" {
			row("access.controlSocket", s.ControlSocket)
		}
		if s.AppliedName != "" {
			row("cli.status.profile", s.AppliedName)
		}
		if mode := cmp.Or(s.Mode.Actual, s.Mode.Desired); mode != "" {
			row("cli.status.mode", mode)
		}
		if s.TUN || s.TUNError != "" || s.TUNActual != nil && *s.TUNActual {
			label, state := "dashboard.network.tun", tr("tun.onNextStart")
			if s.Capabilities.TUNScope == "uid" {
				label = "tun.user_title"
			}
			switch {
			case s.TUNError != "":
				state = locale.Diagnostic(s.TUNError, s.TUNDiagnostic)
			case s.Service.Active && s.TUNActual != nil && *s.TUNActual:
				state = tr("dashboard.network.on")
			case s.Service.Active || s.ServiceError != "":
				state = tr("tun.savedUnconfirmed")
			}
			row(label, state)
		}
		switch {
		case s.Capabilities.Backend == service.BuiltinBackend:
			row("cli.status.autostart", tr("dashboard.status.unsupported"))
		case s.Capabilities.Autostart.Supported && (s.Service.EnableState == "enabled" || s.Service.EnableState == "disabled"):
			row("cli.status.autostart", tr("dashboard.status."+s.Service.EnableState))
		}
	}
	if state, hint := terminalStatus(locale, s); state != "" {
		row("cli.status.terminal", state)
		if hint != "" {
			fmt.Fprintln(&summary, safe(hint))
		}
	}
	if s.ServiceError != "" || s.Service.State == "failed" || s.Service.Active && s.APIError != "" {
		fmt.Fprintln(&summary, tr("cli.status.doctorHint"))
	}
	_, err := io.WriteString(w, summary.String())
	return err
}

func statusProxyLine(label, address string, width int) string {
	prefix := label + "  "
	lines := termtext.WrapProxyAddress(prefix+safe(address), width)
	// Align continuations under the URI when there is room for the whole host.
	indent := ansi.StringWidth(prefix)
	for _, line := range lines[1:] {
		indent = min(indent, width-ansi.StringWidth(line))
	}
	return strings.Join(lines, "\n"+strings.Repeat(" ", max(0, indent)))
}

func newDoctorCommand(backend func() *app.App) *cobra.Command {
	return &cobra.Command{Use: "doctor", Short: "Diagnose service, control API and TUN issues", Args: noArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		s, err := backend().Snapshot(cmd.Context())
		if err != nil {
			return err
		}
		return diagnose(cmd.OutOrStdout(), commandLocale(cmd), s)
	}}
}

func diagnose(w io.Writer, locale i18n.Localizer, s app.Snapshot) error {
	if s.Capabilities.Backend != "" {
		if _, err := fmt.Fprintf(w, "%s  %s\n", locale.T("cli.status.manager"), locale.T("runtime.backend."+s.Capabilities.Backend)); err != nil {
			return err
		}
	}
	if s.ServiceError != "" {
		return reportedError(s.ServiceError, s.ServiceDiagnostic)
	}
	if s.Service.State == "failed" {
		if s.Capabilities.Backend == service.SystemdBackend {
			return diag.New("diagnostic.cli.systemd_failed", "Mihomo service failed: %s (exit %d); inspect the systemd journal", safe(s.Service.Result), s.Service.ExitCode)
		}
		switch s.Service.Result {
		case "supervisor-exited":
			return diag.New("diagnostic.cli.supervisorExited", "The built-in supervisor exited. Run lazyclash core stop to verify cleanup before restarting.")
		case "cleanup-failed":
			return diag.New("diagnostic.cli.cleanupFailed", "The built-in supervisor could not finish cleanup. Run lazyclash core stop to inspect the instance.")
		}
		return diag.New("diagnostic.cli.service_failed", "Mihomo exited: %s (exit %d)", safe(s.Service.Result), s.Service.ExitCode)
	}
	if s.Service.Active && s.APIError != "" {
		return diag.New("diagnostic.cli.api_unavailable", "Mihomo is running but the local control API is unavailable: %s", safe(locale.Diagnostic(s.APIError, s.APIDiagnostic)))
	}
	if s.Service.Active && s.TUNError != "" {
		return errors.New(safe(locale.Diagnostic(s.TUNError, s.TUNDiagnostic)))
	}
	if s.Capabilities.Backend == service.SystemdBackend && s.Capabilities.Scope == "user" && s.Installed {
		switch {
		case !s.Service.LingerKnown:
			if _, err := fmt.Fprintln(w, locale.T("cli.doctor.linger_unknown")); err != nil {
				return err
			}
		case !s.Service.Linger:
			if _, err := fmt.Fprintln(w, locale.T("cli.doctor.linger_disabled")); err != nil {
				return err
			}
		}
	}
	var result string
	switch {
	case !s.Installed:
		result = locale.T("cli.status.installHint")
	case s.Service.Active:
		result = locale.T("cli.status.healthy")
	case s.Service.State == "inactive":
		result = locale.T("cli.status.startHint")
	default:
		result = locale.T("cli.status.observe", safe(s.Service.State))
	}
	_, err := fmt.Fprintln(w, result)
	return err
}
