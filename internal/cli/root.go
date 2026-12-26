// Package cli exposes automation, diagnostics and parent-shell integration.
package cli

import (
	"os"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui"
	"github.com/nelvko/lazyclash/internal/tui/pages/about"
)

// Cobra's sorting policy is process-wide. Keep the declared order within each group.
func init() { cobra.EnableCommandSorting = false }

func interactive(cmd *cobra.Command) bool {
	in, inOK := cmd.InOrStdin().(*os.File)
	out, outOK := cmd.OutOrStdout().(*os.File)
	return inOK && outOK && term.IsTerminal(in.Fd()) && term.IsTerminal(out.Fd())
}

func newCommand(home, name string, args []string) *cobra.Command {
	var language string
	var backend *app.App
	current := func() *app.App { return backend }
	initialize := func(_ *cobra.Command, _ []string) error {
		var err error
		backend, err = app.New(home, name)
		return err
	}
	root := &cobra.Command{Use: "lazyclash", Short: "Manage Mihomo from a terminal UI", SilenceUsage: true, Args: noArgs}
	root.PersistentFlags().StringVar(&language, "lang", "", "Interface language: auto, en or zh-Hans")
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return usageError{err} })
	root.RunE = func(cmd *cobra.Command, args []string) error {
		if !interactive(cmd) {
			return usageError{diag.New("diagnostic.cli.no_terminal", "TUI requires a terminal; use status, doctor or --help for automation")}
		}
		if err := initialize(cmd, args); err != nil {
			return err
		}
		websites := prefs.WebsiteList{Home: backend.Home, SettingsDir: backend.SettingsDir}
		result, runErr := tui.RunWithResult(cmd.Context(), backend, websites, language)
		printShellActivationNotice(cmd, result.ActivationToPaste)
		return runErr
	}
	root.AddGroup(
		&cobra.Group{ID: "terminal", Title: "Terminal Proxy"},
		&cobra.Group{ID: "instance", Title: "Instance management"},
		&cobra.Group{ID: "help", Title: "Other"},
	)
	add := func(parent *cobra.Command, group string, commands ...*cobra.Command) {
		for _, command := range commands {
			command.GroupID = group
			command.PreRunE = initialize
			parent.AddCommand(command)
		}
	}
	add(root, "terminal", newOnCommand(current), newOffCommand(current))
	add(root, "instance", newStatusCommand(current))
	core := &cobra.Command{
		Use: "core", Short: "Manage Mihomo and its service", GroupID: "instance",
		Args: noArgs, RunE: groupHelp,
	}
	core.AddGroup(
		&cobra.Group{ID: "runtime", Title: "Runtime"},
		&cobra.Group{ID: "autostart", Title: "Start on Boot"},
		&cobra.Group{ID: "installation", Title: "Installation and updates"},
	)
	root.AddCommand(core)
	add(root, "instance", newDoctorCommand(current))
	root.AddCommand(newClientUpgradeCommand(home, name))
	service := func() serviceBackend { return backend }
	for _, action := range []string{"start", "stop", "restart"} {
		add(core, "runtime", serviceCommand(action, service))
	}
	add(core, "autostart", autostartCommand("enable", service), autostartCommand("disable", service))
	add(core, "installation", newInstallCommand(current), newUpgradeCommand(current), newUninstallCommand(current))
	root.AddCommand(&cobra.Command{
		Use: "__install-mirror", Hidden: true, Args: noArgs, PreRunE: initialize,
		RunE: func(cmd *cobra.Command, _ []string) error {
			prefix, ok := os.LookupEnv("LAZYCLASH_INSTALL_MIRROR")
			if !ok {
				return nil
			}
			return backend.SetFirstInstallMirror(cmd.Context(), prefix)
		},
	})
	root.AddCommand(newShellCommand(home, name), newLifecycleCommand())
	// Like help, About must work without initializing or recovering an instance.
	root.AddCommand(&cobra.Command{
		Use: "about", Aliases: []string{"cat"}, GroupID: "help", Args: noArgs,
		Short: "Show lazyclash and its sleeping cat",
		RunE: func(cmd *cobra.Command, _ []string) error {
			locale, theme := commandAppearance(cmd)
			if !interactive(cmd) || os.Getenv("TERM") == "dumb" {
				return about.Print(cmd.OutOrStdout(), locale)
			}
			return about.Run(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout(), locale, theme)
		},
	})
	configurePresentation(root, args, home, name)
	if len(args) > 0 {
		root.SetArgs(args)
	}
	return root
}
