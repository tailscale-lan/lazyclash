package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

func newUpgradeCommand(backend func() *app.App) *cobra.Command {
	cmd := &cobra.Command{Use: "upgrade [--check | --yes]", Short: "Check for a Mihomo update or upgrade to the reviewed stable version"}
	var channel string
	var checkOnly, yes bool
	overrides := addDownloadFlags(cmd)
	flags := cmd.Flags()
	flags.SortFlags = false
	flags.StringVar(&channel, "channel", "auto", "Release channel: auto or stable")
	flags.BoolVar(&checkOnly, "check", false, "Only check the installed and available versions")
	flags.BoolVar(&yes, "yes", false, "Confirm upgrading and restarting an active service")
	cmd.Args = func(cmd *cobra.Command, args []string) error {
		if err := noArgs(cmd, args); err != nil {
			return err
		}
		if flags.Changed("check") && flags.Changed("yes") {
			return usageError{diag.New("diagnostic.cli.upgradeFlags", "--check and --yes cannot be combined")}
		}
		if !checkOnly && !yes && !interactive(cmd) {
			return usageError{diag.New("diagnostic.cli.upgradeConfirmation", "non-interactive upgrade requires --check or --yes")}
		}
		return nil
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		var selected mihomo.Channel
		switch channel {
		case "auto":
		case "stable":
			selected = mihomo.ChannelStable
		default:
			return usageError{diag.New("diagnostic.cli.updateChannel", "channel must be auto or stable")}
		}
		a := backend()
		prefs, err := a.ReadPreferences(cmd.Context())
		if err != nil {
			return err
		}
		cfg, err := configuredDownload(cmd, prefs.Network, *overrides)
		if err != nil {
			return err
		}
		check, err := a.CheckUpdate(cmd.Context(), selected, cfg)
		if err != nil {
			return err
		}
		if checkOnly {
			return writeJSON(cmd, check)
		}
		locale := commandLocale(cmd)
		switch {
		case check.Status == mihomo.UpdateNotInstalled:
			return errors.New(locale.T("cli.status.installHint"))
		case check.Status == mihomo.UpdateUnavailable:
			err := errors.New(locale.T("core_update.unavailable"))
			if check.InstalledError != "" {
				return errors.Join(err, reportedError(check.InstalledError, check.InstalledDiagnostic))
			}
			return err
		case check.Status == mihomo.UpdateAhead:
			return errors.New(locale.T("cli.core_update.ahead", safe(check.InstalledVersion), safe(check.LatestVersion)))
		case check.Channel != mihomo.ChannelStable || check.Status == mihomo.UpdateIncomparable:
			return errors.New(locale.T("core_update.incomparable"))
		case check.Status == mihomo.UpdateCurrent:
			return writeUpgradeResult(cmd, locale.T("core_update.current"), app.CoreUpgradeResult{InstalledVersion: check.InstalledVersion, PreviousVersion: check.InstalledVersion})
		case check.Status == mihomo.UpdateAvailable:
			fmt.Fprintln(cmd.ErrOrStderr(), locale.T("cli.core_update.target", safe(check.InstalledVersion), safe(check.LatestVersion)))
		default:
			return errors.New(locale.T("core_update.unavailable"))
		}
		if !yes {
			fmt.Fprint(cmd.ErrOrStderr(), locale.T("cli.core_update.prompt"))
			confirmed, err := readConfirmation(cmd.Context(), cmd.InOrStdin())
			if err != nil {
				return err
			}
			if !confirmed {
				return diag.New("diagnostic.cli.upgradeDeclined", "upgrade canceled")
			}
		}
		progress := newDownloadProgress(cmd)
		result, err := a.UpgradeCore(progress.validationContext(cmd.Context()), check, cfg, progress.core)
		progress.finish()
		if err != nil {
			return err
		}
		return writeUpgradeResult(cmd, "Mihomo "+safe(result.InstalledVersion), result)
	}
	return cmd
}
