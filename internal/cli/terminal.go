package cli

import (
	"context"
	"fmt"
	"strconv"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/spf13/cobra"
)

func newOnCommand(backend func() *app.App) *cobra.Command {
	return &cobra.Command{
		Use: "on", Short: "Enable the proxy in this terminal, starting Mihomo if needed", Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := backend().EnsureTerminalProxy(cmd.Context())
			if err != nil {
				return err
			}
			tr := commandLocale(cmd).T
			message := tr("cli.terminal.enabling")
			if s.Pending && s.ActivationCommand != "" {
				message = shellActivationNotice(cmd, s.ActivationCommand)
			} else if s.Applied && s.RevisionOnly {
				message = tr("terminal.state.on")
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), message)
			return err
		},
	}
}

type terminalBackend interface {
	SetTerminalProxy(context.Context, bool) error
	Control(context.Context, string) error
}

func newOffCommand(backend func() *app.App) *cobra.Command {
	return offCommand(func() terminalBackend { return backend() })
}

func offCommand(backend func() terminalBackend) *cobra.Command {
	var stop bool
	cmd := &cobra.Command{
		Use: "off [--stop]", Short: "Disable the proxy in this terminal without stopping Mihomo", Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			a := backend()
			if err := a.SetTerminalProxy(cmd.Context(), false); err != nil {
				return err
			}
			tr := commandLocale(cmd).T
			fmt.Fprintln(cmd.OutOrStdout(), tr("cli.terminal.disabling"))
			if stop {
				fmt.Fprintln(cmd.ErrOrStderr(), tr("cli.terminal.stopping"))
				return a.Control(cmd.Context(), "stop")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&stop, "stop", false, "Stop Mihomo and disconnect all its clients")
	return cmd
}

// Report what this shell has applied separately from the configured address.
func terminalStatus(locale i18n.Localizer, s app.Snapshot) (string, string) {
	tr, t := locale.T, s.TerminalProxy
	settings := tr("cli.terminal.settings")
	state := t.State
	if t.RevisionOnly {
		if t.Desired {
			state = "on"
		} else {
			state = "off"
		}
	}
	label, hint := "", ""
	switch state {
	case "":
		return "", ""
	case "unsupported":
		label, hint = tr("dashboard.network.manual"), tr("cli.terminal.manual")
	case "error", "conflict":
		label = tr("dashboard.status.unavailable")
		if t.Detail != "" {
			label += " · " + locale.Diagnostic(t.Detail, t.Diagnostic)
		}
		return label, settings
	case "outdated":
		return tr("terminal.state.outdated"), tr("cli.terminal.update")
	case "uninstalled", "incomplete":
		return tr("terminal.state." + state), tr("cli.terminal.setup")
	case "pending":
		label, hint = tr("terminal.state.pending"), settings
		if t.Pending && t.ActivationCommand != "" {
			hint = t.ActivationCommand
		}
	case "enabling", "disabling", "syncing":
		return tr("cli.terminal." + state), ""
	case "waiting":
		label = tr("terminal.state.waiting")
	case "on", "customized":
		label = tr("terminal.state." + state)
	case "off":
		if s.TerminalListenerIssue() == app.TerminalAuthMismatch || s.TerminalPortIssue != 0 {
			label = tr("terminal.state.off")
		} else {
			return tr("terminal.state.off"), ""
		}
	default:
		return tr("terminal.state." + state), ""
	}
	issue := s.TerminalListenerIssue()
	if state == "on" && (issue != 0 || s.TerminalBypassesAll()) {
		label = tr("cli.terminal.variables")
	}
	switch issue {
	case app.TerminalCoreStopped:
		label += " · " + tr("network.manualConfig.stopped")
		if s.Installed && state != "unsupported" {
			if state == "pending" {
				return label, "lazyclash on"
			}
			hint = tr("cli.terminal.stopped")
		}
	case app.TerminalAuthMismatch:
		label += " · " + tr("network.terminalConfig.authMismatch")
		hint = tr("network.terminalConfig.checkConfig")
	case app.TerminalPortDisabled:
		label += " · " + tr("network.manualConfig.portDisabled")
		hint = settings
	case app.TerminalBindExcluded:
		label += " · " + tr("network.manualConfig.bindExcluded")
		hint = settings
	case app.TerminalAccessDenied:
		label += " · " + tr("network.manualConfig.accessDenied")
		hint = settings
	case app.TerminalProbeFailed:
		label += " · " + tr("network.manualConfig.probeFailed")
		hint = tr("cli.terminal.diagnose")
	case app.TerminalListenerUnknown:
		label += " · " + tr("network.manualConfig.portUnknown")
		if hint == "" {
			hint = tr("cli.terminal.diagnose")
		}
	default:
		label += " · 127.0.0.1:" + strconv.Itoa(s.TerminalPort)
	}
	if s.TerminalBypassesAll() {
		label += " · " + tr("bypass.all")
	}
	return label, hint
}
