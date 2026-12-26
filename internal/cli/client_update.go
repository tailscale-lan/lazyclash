package cli

import (
	"errors"
	"fmt"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/selfupdate"
	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/version"
	"github.com/spf13/cobra"
)

func newClientUpgradeCommand(home, name string) *cobra.Command {
	cmd := &cobra.Command{Use: "upgrade [--check | --yes]", GroupID: "instance", Short: "Check or update the lazyclash client"}
	var checkOnly, yes bool
	cmd.Flags().BoolVar(&checkOnly, "check", false, "Check the client version")
	cmd.Flags().BoolVar(&yes, "yes", false, "Confirm client replacement")
	overrides := addDownloadFlags(cmd)
	cmd.Args = func(cmd *cobra.Command, args []string) error {
		if err := noArgs(cmd, args); err != nil {
			return err
		}
		if cmd.Flags().Changed("check") && cmd.Flags().Changed("yes") {
			return usageError{diag.New("diagnostic.cli.upgradeFlags", "--check and --yes cannot be combined")}
		}
		if !checkOnly && !yes && !interactive(cmd) {
			return usageError{diag.New("diagnostic.cli.upgradeConfirmation", "non-interactive upgrade requires --check or --yes")}
		}
		return nil
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		// A broken service binding must not prevent a client repair.
		if name == "" {
			name = app.DefaultService
		}
		instance, err := store.HomeForService(home, name)
		if err != nil {
			return err
		}
		dir, err := prefs.Directory(home, instance)
		if err != nil {
			return err
		}
		saved, _, err := prefs.Read(dir)
		if err != nil {
			return err
		}
		cfg, err := configuredDownload(cmd, saved.Network, *overrides)
		if err != nil {
			return err
		}
		r := app.CheckClientUpdate(cmd.Context(), version.Current, cfg)
		if checkOnly {
			return writeJSON(cmd, r)
		}
		locale := commandLocale(cmd)
		tr := locale.T
		switch r.Status {
		case selfupdate.Current, selfupdate.Ahead:
			return writeJSON(cmd, r)
		case selfupdate.Newer:
		default:
			key := map[selfupdate.Status]string{selfupdate.NoStableRelease: "no_stable", selfupdate.NotComparable: "unknown", selfupdate.Malformed: "bad_response", selfupdate.RateLimited: "rate_limit", selfupdate.Unavailable: "failed"}
			return errors.New(tr("client_update." + key[r.Status]))
		}
		out := cmd.ErrOrStderr()
		fmt.Fprintf(out, "lazyclash %s → %s (%s)\n", r.CurrentVersion, r.Latest, r.Source)
		if !r.CanInstall {
			if r.Command != "" {
				if r.Source == selfupdate.System {
					return errors.New(tr("client_update.admin") + "\n" + r.Command)
				}
				return errors.New(tr("client_update.managed") + "\n" + r.Command)
			}
			if cfg.Normalized().Method == download.MethodAccelerated {
				return errors.New(tr("client_update.accelerated"))
			}
			return errors.New(tr("client_update.manual") + "\n" + r.URL)
		}
		fmt.Fprintln(out, tr("client_update.impact"))
		if !yes {
			fmt.Fprint(out, tr("client_update.prompt"))
			confirmed, err := readConfirmation(cmd.Context(), cmd.InOrStdin())
			if err != nil {
				return err
			}
			if !confirmed {
				return diag.New("diagnostic.cli.upgradeDeclined", "upgrade canceled")
			}
		}
		err = app.UpgradeClient(cmd.Context(), r, cfg, func(p download.Progress) {
			if p.Stage == "verify" {
				fmt.Fprintln(out, tr("client_update.verify"))
				return
			}
			fmt.Fprintln(out, tr("client_update.progress", float64(p.Downloaded)/(1<<20)))
		})
		if err != nil {
			return err
		}
		fmt.Fprintln(out, tr("client_update.done"))
		return writeJSON(cmd, map[string]string{"installedVersion": r.Latest, "previousVersion": r.CurrentVersion, "source": r.Source})
	}
	return cmd
}
