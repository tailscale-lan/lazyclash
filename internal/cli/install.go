package cli

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
)

func newInstallCommand(backend func() *app.App) *cobra.Command {
	cmd := &cobra.Command{Use: "install", Short: "Install, update, or explicitly reinstall Mihomo without restarting its service"}
	var bin, version string
	overrides := addDownloadFlags(cmd)
	var reinstall, dryRun bool
	flags := cmd.Flags()
	flags.SortFlags = false
	flags.StringVar(&version, "core-version", "latest", "Rain Core stable release: latest or vX.Y.Z-rain.N")
	flags.StringVar(&bin, "bin", "", "Use an absolute local Mihomo executable path")
	flags.BoolVar(&dryRun, "dry-run", false, "Resolve the version and show installation preflight without installing")
	flags.BoolVar(&reinstall, "reinstall", false, "Replace the binary even when the same version is installed")
	cmd.Args = func(cmd *cobra.Command, args []string) error {
		if err := noArgs(cmd, args); err != nil {
			return err
		}
		if flags.Changed("bin") && !filepath.IsAbs(bin) {
			return usageError{diag.New("diagnostic.install.localAbsolute", "local Mihomo path must be absolute")}
		}
		if bin != "" && flags.Changed("core-version") {
			return usageError{diag.New("diagnostic.cli.bin_version_conflict", "--bin and --core-version cannot be combined")}
		}
		return nil
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		locale := commandLocale(cmd)
		a := backend()
		prefs, err := a.ReadPreferences(cmd.Context())
		if err != nil {
			return err
		}
		route := prefs.Network
		if bin == "" {
			route = route.ForInstall(prefs.FirstInstallMirror)
		}
		cfg, err := configuredDownload(cmd, route, *overrides)
		if err != nil {
			return err
		}
		var release release.Info
		if bin == "" {
			if prefs.FirstInstallMirror != "" && cfg.Prefix == prefs.FirstInstallMirror && !flags.Changed("acceleration-prefix") {
				fmt.Fprintln(cmd.ErrOrStderr(), locale.T("cli.install.mirror", safe(cfg.Prefix)))
			}
			fmt.Fprintln(cmd.ErrOrStderr(), locale.T("cli.install.query"))
			release, err = a.ResolveRelease(cmd.Context(), version, cfg)
			if err != nil {
				var d *diag.Error
				if flags.Changed("core-version") && errors.As(err, &d) && d.Code == "diagnostic.release.versionChoice" && version != "latest" && version != "" {
					return usageError{err}
				}
				return err
			}
		}
		plan, err := a.PrepareInstall(cmd.Context(), release, bin, reinstall)
		if err != nil {
			return err
		}
		fmt.Fprint(cmd.ErrOrStderr(), locale.T("cli.install.plan", safe(plan.Release.Version), safe(plan.Operation), safe(plan.ActualPath)))
		if plan.Backend != "" {
			fmt.Fprintln(cmd.ErrOrStderr(), locale.T("cli.status.manager"), locale.T("runtime.backend."+plan.Backend))
		}
		if plan.ExistingVersion != "" {
			fmt.Fprint(cmd.ErrOrStderr(), locale.T("cli.install.versions", safe(plan.ExistingVersion), safe(plan.RunningVersion)))
		}
		if plan.DiskKnown {
			fmt.Fprint(cmd.ErrOrStderr(), locale.T("cli.install.disk", plan.FreeBytes>>20))
		}
		for _, warning := range plan.Warnings {
			fmt.Fprintln(cmd.ErrOrStderr(), locale.Detail(safe(warning)))
		}
		if plan.BlockedReason != "" {
			return reportedError(plan.BlockedReason, plan.BlockedDiagnostic)
		}
		if dryRun {
			// Resolved releases contain only official URLs, but keep the CLI
			// preflight deliberately independent of any session URL credentials.
			return writeJSON(cmd, struct {
				Version, Operation, Path, Backend, Installed, Running string
				FreeBytes                                             uint64
				DiskKnown                                             bool
			}{plan.Release.Version, plan.Operation, plan.ActualPath, plan.Backend, plan.ExistingVersion, plan.RunningVersion, plan.FreeBytes, plan.DiskKnown})
		}
		progress := newDownloadProgress(cmd)
		result, err := a.InstallCore(progress.validationContext(cmd.Context()), plan, cfg, progress.core)
		progress.finish()
		if err != nil {
			return err
		}
		if geo := result.GeoData; geo != nil {
			fmt.Fprintln(cmd.ErrOrStderr(), geo.Summary(locale))
		}
		return writeJSON(cmd, result)
	}
	return cmd
}
