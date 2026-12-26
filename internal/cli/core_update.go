package cli

import (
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
	flags.StringVar(&channel, "channel", "auto", "Release channel: auto, stable or alpha")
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
		case "alpha":
			selected = mihomo.ChannelAlpha
		default:
			return usageError{diag.New("diagnostic.cli.updateChannel", "channel must be auto, stable or alpha")}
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
		fmt.Fprintln(cmd.ErrOrStderr(), locale.T("cli.core_update.target", safe(check.InstalledVersion), safe(check.LatestVersion), safe(string(check.Status))))
		if check.Channel == mihomo.ChannelStable && check.Status == mihomo.UpdateCurrent {
			return writeJSON(cmd, app.CoreUpgradeResult{InstalledVersion: check.InstalledVersion, PreviousVersion: check.InstalledVersion})
		}
		if !yes && check.Status == mihomo.UpdateAvailable && check.Channel == mihomo.ChannelStable {
			fmt.Fprint(cmd.ErrOrStderr(), locale.T("cli.core_update.prompt"))
			confirmed, err := readConfirmation(cmd.Context(), cmd.InOrStdin())
			if err != nil {
				return err
			}
			if !confirmed {
				return diag.New("diagnostic.cli.upgradeDeclined", "upgrade canceled")
			}
		}
		result, err := a.UpgradeCore(cmd.Context(), check, cfg, downloadProgress(cmd))
		if err != nil {
			return err
		}
		return writeJSON(cmd, result)
	}
	return cmd
}
