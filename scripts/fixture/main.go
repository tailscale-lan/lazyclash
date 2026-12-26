// Command fixture drives shared app operations in end-to-end tests. It is
// built beside the test's product binary and never included in release packages.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/pflag"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/cli"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/store"
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "__tun" || os.Args[1] == "__service") {
		os.Exit(cli.Run("", "", os.Args[1:]))
	}
	home := flag.String("home", "", "Dedicated test data directory")
	name := flag.String("service-name", "", "Dedicated test service")
	productPaths := flag.Bool("product-paths", false, "Use product settings only when its data directory matches the explicit test home")
	flag.Parse()
	if !filepath.IsAbs(*home) || !strings.HasPrefix(*name, "lazyclash-") || flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "fixture requires an explicit test home, service name and operation")
		os.Exit(2)
	}
	if runtime.GOOS == "linux" && os.Geteuid() == 0 {
		// The system scope harness preflights and owns these instances.
		if (*name != app.DefaultService && !strings.HasPrefix(*name, "lazyclash-scopes-")) || *home != filepath.Join("/var/lib/lazyclash", *name) {
			fmt.Fprintln(os.Stderr, "expected the system scope harness's dedicated instance")
			os.Exit(2)
		}
	}
	if *productPaths {
		productHome, err := store.HomeForService("", *name)
		if err != nil || productHome != *home {
			fmt.Fprintln(os.Stderr, "product data directory does not match the explicit fixture home")
			os.Exit(2)
		}
		*home = ""
	}
	if flag.Arg(0) == "cli" {
		os.Exit(cli.Run(*home, *name, flag.Args()[1:]))
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	a, err := app.New(*home, *name)
	if err == nil {
		err = run(ctx, a, flag.Args())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func output[T any](v T, err error) error {
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(v)
}

func run(ctx context.Context, a *app.App, args []string) error {
	switch args[0] {
	case "generation-stats":
		if len(args) == 1 {
			stats, err := a.GenerationStats(ctx)
			if pathErr, ok := errors.AsType[*os.PathError](err); ok {
				return fmt.Errorf("cannot inspect configuration generations: %w", pathErr.Err)
			}
			return output(stats, err)
		}
	case "upgrade-local":
		if len(args) == 2 {
			return upgradeLocal(ctx, a, args[1])
		}
	case "geo-fixture":
		if len(args) == 2 {
			generate := map[string]func() []byte{
				"mmdb": geotest.CountryMMDB, "geoip": geotest.GeoIP, "asn": geotest.ASNMMDB,
			}
			if data := generate[args[1]]; data != nil {
				_, err := os.Stdout.Write(data())
				return err
			}
		}
	case "nodes":
		s, err := a.Snapshot(ctx)
		if err != nil {
			return err
		}
		if !s.Installed || s.APIError != "" || s.ServiceError != "" {
			return errors.New("fixture needs running core and reachable API")
		}
		return output(s.Groups, nil)
	case "select":
		if len(args) == 3 {
			return a.Select(ctx, args[1], args[2])
		}
	case "rules":
		s, err := a.Rules(ctx)
		if err != nil {
			return err
		}
		if s.State != "ready" {
			return fmt.Errorf("rules unavailable: %s", s.State)
		}
		return output(s.Rules, nil)
	case "stats":
		return output(a.Runtime(ctx))
	case "connections":
		if len(args) == 1 {
			return output(a.Connections(ctx))
		}
		if len(args) == 3 && args[1] == "close" {
			return a.CloseConnection(ctx, args[2])
		}
	case "mode":
		if len(args) == 2 {
			return a.SetMode(ctx, args[1])
		}
	case "tun":
		if len(args) == 2 && args[1] == "off" {
			return a.SetTUN(ctx, false)
		}
		if len(args) == 2 && (args[1] == "grant" || args[1] == "revoke") && os.Geteuid() != 0 {
			snapshot, err := a.Snapshot(ctx)
			if err != nil {
				return err
			}
			cmd, err := a.TUNAuthorization(ctx, args[1] == "revoke", snapshot.TUNReview())
			if err != nil || cmd == nil {
				return err
			}
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			return cmd.Run()
		}
		if len(args) == 5 && args[1] == "on" && args[2] == "--scope" &&
			(os.Geteuid() == 0 && args[3] == "host" && args[4] == "--confirm-host" ||
				os.Geteuid() != 0 && args[3] == "uid" && args[4] == "--confirm-uid") {
			return a.SetTUN(ctx, true)
		}
	case "profile":
		if len(args) > 1 {
			return profileCommand(ctx, a, args[1:])
		}
	case "settings":
		if len(args) == 4 && args[1] == "core" {
			return a.SetCoreSetting(ctx, args[2], args[3])
		}
		if len(args) == 2 && args[1] == "proxy-auth" {
			var accounts map[string]string
			if err := json.NewDecoder(os.Stdin).Decode(&accounts); err != nil {
				return err
			}
			current, err := a.GetProxyAuth(ctx)
			if err != nil {
				return err
			}
			var users []app.ProxyAuthUser
			for name, password := range accounts {
				users = append(users, app.ProxyAuthUser{Username: name, Password: password})
			}
			plan, err := a.PrepareProxyAuth(ctx, current, users)
			if err != nil {
				return err
			}
			return output(a.ApplyRuntimeSettings(ctx, plan))
		}
		if len(args) == 3 && args[1] == "download-prefix" {
			return a.SaveNetworkPreferences(ctx, download.Config{Method: download.MethodAccelerated, Prefix: args[2]})
		}
		if len(args) == 2 && args[1] == "show" {
			return output(a.GetRuntimeSettings(ctx))
		}
		if len(args) > 2 && args[1] == "ports" {
			return ports(ctx, a, args[2:])
		}
	case "logs":
		return logs(ctx, a, args[1:])
	}
	return errors.New("unrecognized fixture operation or arguments")
}

func profileCommand(ctx context.Context, a *app.App, args []string) error {
	switch args[0] {
	case "list":
		return output(a.ListProfiles(ctx))
	case "deactivate":
		return a.DeactivateProfile(ctx, "")
	case "add":
		flags := pflag.NewFlagSet("add", pflag.ContinueOnError)
		name := flags.String("name", "", "")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() == 1 {
			_, err := a.ImportProfile(ctx, app.ProfileDraft{Name: *name, Address: flags.Arg(0)})
			return err
		}
	case "show":
		if len(args) == 2 {
			return output(a.ProfileDetails(ctx, args[1]))
		}
	case "apply":
		if len(args) == 2 {
			return a.Apply(ctx, args[1])
		}
	case "refresh":
		if len(args) == 2 {
			return a.Refresh(ctx, args[1])
		}
	case "edit-overrides":
		if len(args) == 2 {
			doc, err := a.GetProfileDocument(ctx, args[1], app.ProfileOverrides)
			if err != nil {
				return err
			}
			edited, err := io.ReadAll(io.LimitReader(os.Stdin, profile.MaxDocumentSize+1))
			if err != nil {
				return err
			}
			return a.SaveProfileDocument(ctx, doc, edited)
		}
	case "edit-rules":
		if len(args) == 2 {
			draft, err := a.GetProfileCustomization(ctx, args[1])
			if err != nil {
				return err
			}
			var rules []string
			if err := json.NewDecoder(io.LimitReader(os.Stdin, profile.MaxDocumentSize+1)).Decode(&rules); err != nil {
				return err
			}
			draft.Edits.Rules.Prepend = rules
			_, err = a.SaveProfileCustomization(ctx, draft)
			return err
		}
	case "delete":
		if len(args) >= 2 {
			target, err := a.ProfileDetails(ctx, args[1])
			if err != nil {
				return err
			}
			switch {
			case len(args) == 2:
				return a.DeleteProfileWithReplacement(ctx, target.ID, "")
			case len(args) == 3 && args[2] == "--no-profile":
				return a.DeleteProfileWithReplacement(ctx, target.ID, "default")
			case len(args) == 4 && args[2] == "--use":
				other, err := a.ProfileDetails(ctx, args[3])
				if err != nil {
					return err
				}
				return a.DeleteProfileWithReplacement(ctx, target.ID, other.ID)
			}
		}
	}
	return errors.New("unrecognized profile fixture arguments")
}

func ports(ctx context.Context, a *app.App, args []string) error {
	old, err := a.GetRuntimeSettings(ctx)
	if err != nil {
		return err
	}
	proposed := old
	flags := pflag.NewFlagSet("ports", pflag.ContinueOnError)
	flags.IntVar(&proposed.MixedPort, "mixed-port", old.MixedPort, "")
	flags.IntVar(&proposed.SOCKSPort, "socks-port", old.SOCKSPort, "")
	flags.IntVar(&proposed.RedirPort, "redir-port", old.RedirPort, "")
	flags.IntVar(&proposed.ControllerPort, "controller-port", old.ControllerPort, "")
	flags.BoolVar(&proposed.AllowLAN, "allow-lan", old.AllowLAN, "")
	flags.StringVar(&proposed.BindAddress, "bind-address", old.BindAddress, "")
	preview := flags.Bool("dry-run", false, "")
	restart := flags.Bool("restart", false, "")
	if err := flags.Parse(args); err != nil {
		return err
	}
	plan, err := a.PrepareRuntimeSettingsEdit(ctx, old, proposed)
	if err != nil {
		return err
	}
	if *preview {
		return output(plan, nil)
	}
	if plan.RestartRequired && !*restart {
		return errors.New("changing running ports requires restart acknowledgement")
	}
	return output(a.ApplyRuntimeSettings(ctx, plan))
}

func logs(ctx context.Context, a *app.App, args []string) error {
	flags := pflag.NewFlagSet("logs", pflag.ContinueOnError)
	lines := flags.Int("lines", 3, "")
	duration := flags.Duration("duration", 4*time.Second, "")
	if err := flags.Parse(args); err != nil {
		return err
	}
	stream, cancel := context.WithTimeout(ctx, *duration)
	defer cancel()
	var entries []controller.LogEntry
	err := a.StreamLogs(stream, func(entry controller.LogEntry) {
		if len(entries) < *lines {
			entries = append(entries, entry)
		}
		if len(entries) == *lines {
			cancel()
		}
	})
	if err != nil && len(entries) != *lines && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return output(entries, ctx.Err())
}
