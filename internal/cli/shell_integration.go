package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/spf13/cobra"
)

func newShellCommand(home, name string) *cobra.Command {
	cmd := &cobra.Command{Use: "__shell", Hidden: true, Short: "Manage per-terminal Shell Integration", Args: noArgs, RunE: groupHelp}
	install := &cobra.Command{Use: "install", Short: "Install the calling shell's startup hook", Args: noArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		m, err := shellproxy.New()
		if err != nil {
			return err
		}
		return m.InstallCurrent()
	}}
	var asJSON bool
	status := &cobra.Command{Use: "status", Short: "Show the calling shell's integration and proxy state", Args: noArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		m, err := shellproxy.New()
		if err != nil {
			return err
		}
		s, err := m.Current()
		if err != nil {
			s.State, s.Detail = "error", err.Error()
		}
		if asJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(s)
		}
		tr := commandLocale(cmd).T
		_, err = fmt.Fprintln(cmd.OutOrStdout(), tr("cli.shell.status", s.Shell, s.Installed, s.Loaded, s.HookConfirmed, s.State, s.Pending))
		if s.Detail != "" {
			fmt.Fprintln(cmd.OutOrStdout(), diagnosticText(commandLocale(cmd).Diagnostic(s.Detail, s.Diagnostic)))
		}
		if s.Pending && s.ActivationCommand != "" {
			fmt.Fprintln(cmd.OutOrStdout(), s.ActivationCommand)
		}
		return err
	}}
	status.Flags().BoolVar(&asJSON, "json", false, "Print integration status as JSON")
	uninstall := &cobra.Command{Use: "uninstall", Short: "Restore this shell and remove owned integration references", Args: noArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		m, err := shellproxy.New()
		if err != nil {
			return err
		}
		id, err := m.RequestUninstall()
		if err != nil || id == "" {
			return err
		}
		binary, err := os.Executable()
		if err != nil {
			return err
		}
		worker := exec.Command(binary, "__shell", "_uninstall-finish", "--session", id)
		// A bounded worker waits independently so the parent shell can reach
		// its prompt and acknowledge restoration. It never writes to the TTY.
		if err := worker.Start(); err != nil {
			return err
		}
		_ = worker.Process.Release()
		_, err = fmt.Fprintln(cmd.OutOrStdout(), commandLocale(cmd).T("cli.shell.uninstallPending"))
		return err
	}}
	var shell string
	var pid int
	attach := &cobra.Command{Use: "_attach", Hidden: true, Args: noArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		m, err := shellproxy.New()
		if err != nil {
			return err
		}
		var namespace string
		if backend, err := app.New(home, name); err == nil {
			namespace = backend.TerminalDefaultNamespace(cmd.Context())
		}
		a, err := m.Attach(shell, pid, namespace)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\n%s\n%s\n", a.SessionID, a.SessionDir, a.EndpointFile)
		return err
	}}
	attach.Flags().StringVar(&shell, "shell", "", "Calling shell type")
	attach.Flags().IntVar(&pid, "pid", 0, "Calling shell process ID")
	var finalizedSession string
	finalize := &cobra.Command{Use: "_finalize", Hidden: true, Args: noArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		m, err := shellproxy.New()
		if err != nil {
			return err
		}
		return m.FinalizeAttach(finalizedSession)
	}}
	finalize.Flags().StringVar(&finalizedSession, "session", "", "Session synchronized during source")
	var finishSession string
	finish := &cobra.Command{Use: "_uninstall-finish", Hidden: true, Args: noArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		m, err := shellproxy.New()
		if err != nil {
			return err
		}
		return m.FinishUninstall(cmd.Context(), finishSession)
	}}
	finish.Flags().StringVar(&finishSession, "session", "", "Session awaiting restoration")
	ready := &cobra.Command{Use: "_ready", Hidden: true, Args: noArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		ctx, cancel := context.WithTimeout(cmd.Context(), 250*time.Millisecond)
		defer cancel()
		m, err := shellproxy.New()
		if err != nil {
			return err
		}
		backend, err := app.New(home, name)
		if err != nil {
			return err
		}
		return backend.ResolveTerminalDefault(ctx, m)
	}}
	userinfo := &cobra.Command{Use: "_userinfo PORT FINGERPRINT", Hidden: true, Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		port, err := strconv.Atoi(args[0])
		if err != nil {
			return err
		}
		m, err := shellproxy.New()
		if err != nil {
			return err
		}
		value, err := m.HookUserinfo(port, args[1])
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), value)
		return err
	}}
	cmd.AddCommand(install, status, uninstall, attach, finalize, finish, ready, userinfo)
	return cmd
}

func shellActivationNotice(cmd *cobra.Command, activation string) string {
	tr := commandLocale(cmd).T
	return tr("terminal.activateTitle") + "\n" + tr("cli.shell.activationNotice", safe(activation))
}

// Bubble Tea has restored the terminal before this runs, including on a
// handled interrupt. A crash cannot delete the durable pending request.
func printShellActivationNotice(cmd *cobra.Command, pasteCommand string) {
	// Consume the one-time reminder even when Copy and quit supplies its own
	// fallback. An explicit copy still needs that fallback on a later attempt.
	var activation string
	if m, err := shellproxy.New(); err == nil {
		activation, _ = m.TakeNotice()
	}
	if pasteCommand != "" {
		fmt.Fprintln(cmd.OutOrStdout(), commandLocale(cmd).T("cli.shell.pasteNotice", safe(pasteCommand)))
	} else if activation != "" {
		fmt.Fprintln(cmd.OutOrStdout(), shellActivationNotice(cmd, activation))
	}
}
