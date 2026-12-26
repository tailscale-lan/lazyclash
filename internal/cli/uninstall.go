package cli

import (
	"context"
	"fmt"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/spf13/cobra"
)

type removalBackend interface{ RemoveCore(context.Context) error }

func newUninstallCommand(backend func() *app.App) *cobra.Command {
	return uninstallCommand(func() removalBackend { return backend() })
}

func uninstallCommand(backend func() removalBackend) *cobra.Command {
	cmd := &cobra.Command{Use: "uninstall [--yes]", Short: "Stop and uninstall Mihomo, keeping profiles and general settings"}
	var yes bool
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip the uninstall confirmation")
	cmd.Args = func(cmd *cobra.Command, args []string) error {
		if err := noArgs(cmd, args); err != nil {
			return err
		}
		if !yes && !interactive(cmd) {
			return usageError{diag.New("diagnostic.cli.uninstallConfirmation", "non-interactive uninstall requires --yes")}
		}
		return nil
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if !yes {
			if _, err := fmt.Fprint(cmd.ErrOrStderr(), commandLocale(cmd).T("cli.uninstall.prompt")); err != nil {
				return err
			}
			confirmed, err := readConfirmation(cmd.Context(), cmd.InOrStdin())
			if err != nil {
				return err
			}
			if !confirmed {
				return diag.New("diagnostic.cli.uninstallDeclined", "uninstall canceled")
			}
		}
		return backend().RemoveCore(cmd.Context())
	}
	return cmd
}
