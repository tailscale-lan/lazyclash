package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

type installService struct{ installs, actions, starts int }

func (s *installService) BackendName() string                     { return service.SystemdBackend }
func (s *installService) Check(ctx context.Context) error         { return ctx.Err() }
func (s *installService) Available(ctx context.Context) error     { return ctx.Err() }
func (s *installService) VerifyRemoved(ctx context.Context) error { return s.Available(ctx) }
func (s *installService) Registration() (service.Registration, error) {
	return service.Registration{Path: "fixture", Identity: "installed"}, nil
}
func (s *installService) Inspect(ctx context.Context) (service.Status, error) {
	return service.Status{State: "inactive"}, ctx.Err()
}
func (s *installService) Install(ctx context.Context, _, _, _ string) error {
	s.installs++
	return ctx.Err()
}
func (s *installService) Verify(ctx context.Context, _, _, _ string) error { return ctx.Err() }
func (s *installService) RemoveRegistered(ctx context.Context, _, _, _ string, _ service.Registration) error {
	return ctx.Err()
}
func (s *installService) RemoveOwned(ctx context.Context, _, _, _ string) error { return ctx.Err() }
func (s *installService) Action(ctx context.Context, action string) error {
	s.actions++
	if action == "start" || action == "restart" {
		s.starts++
	}
	return ctx.Err()
}

func installBackend(t *testing.T) (*app.App, *installService) {
	t.Helper()
	a, err := app.New(t.TempDir(), "lazyclash-cli-fixture")
	testutil.NoError(t, err)
	s := &installService{}
	a.Service = s
	a.PlatformError = nil
	a.CheckPorts = func(string, int) error { return nil }
	a.Version = func(ctx context.Context, _ string) (string, error) { return "v1.20.0", ctx.Err() }
	a.Validate = func(ctx context.Context, _, _, _ string) error { return ctx.Err() }
	a.DownloadRelease = func(ctx context.Context, dest string, r release.Info, cfg download.Config, p func(download.Progress)) error {
		return os.WriteFile(dest, []byte("fixture core"), 0700)
	}
	a.DownloadGeo = func(context.Context, string, string, download.Config, func(download.Progress)) error {
		return errors.New("offline test fixture")
	}
	return a, s
}

func TestInstallCLIUsesSharedPlanDefaultsOverridesAndExplicitReinstall(t *testing.T) {
	a, svc := installBackend(t)
	saved := download.Config{Method: download.MethodAccelerated, Prefix: "https://mirror.example/"}
	testutil.NoError(t, a.SaveNetworkPreferences(t.Context(), saved))
	queries := 0
	downloads := 0
	a.Resolve = func(ctx context.Context, selection string, cfg download.Config) (release.Info, error) {
		queries++
		if selection != "latest" || cfg.Method != download.MethodDirect || cfg.Prefix != "" {
			t.Fatalf("selection=%s cfg=%+v", selection, cfg)
		}
		return release.Info{Version: "v1.20.0"}, ctx.Err()
	}
	downloader := a.DownloadRelease
	a.DownloadRelease = func(ctx context.Context, dest string, r release.Info, cfg download.Config, p func(download.Progress)) error {
		downloads++
		return downloader(ctx, dest, r, cfg, p)
	}
	for _, args := range [][]string{{"--download-method", "direct"}, {"--download-method", "direct"}, {"--download-method", "direct", "--reinstall"}} {
		cmd := newInstallCommand(func() *app.App { return a })
		var out, diagnostics bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&diagnostics)
		cmd.SetArgs(args)
		testutil.NoError(t, cmd.ExecuteContext(t.Context()))
		if !strings.Contains(out.String(), `"InstalledVersion": "v1.20.0"`) {
			t.Fatal(out.String())
		}
	}
	if queries != 3 || downloads != 2 || svc.installs != 1 || svc.actions != 0 {
		t.Fatalf("queries=%d downloads=%d svc=%+v", queries, downloads, svc)
	}
	loaded, err := a.ReadPreferences(t.Context())
	if err != nil || loaded.Network != saved {
		t.Fatalf("override was implicitly remembered: %+v %v", loaded, err)
	}
}

func TestInstallCLILocalAndEnvironmentCredentialsAreNotLoggedOrSaved(t *testing.T) {
	a, _ := installBackend(t)
	t.Setenv("HTTPS_PROXY", "http://user:private-token@127.0.0.1:18080")
	a.Resolve = func(ctx context.Context, selection string, cfg download.Config) (release.Info, error) {
		if cfg.Method != download.MethodEnvironment {
			t.Fatal("explicit environment download method was not passed")
		}
		return release.Info{Version: "v1.20.0"}, nil
	}
	cmd := newInstallCommand(func() *app.App { return a })
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--download-method", "environment"})
	testutil.NoError(t, cmd.ExecuteContext(t.Context()))
	if strings.Contains(out.String(), "private-token") {
		t.Fatal("proxy credential leaked")
	}
	if _, err := os.Stat(filepath.Join(a.SettingsDir, "settings.json")); !os.IsNotExist(err) {
		t.Fatal("session settings were implicitly written")
	}
	a, _ = installBackend(t)
	a.Resolve = func(context.Context, string, download.Config) (release.Info, error) {
		t.Fatal("--bin queried network metadata")
		return release.Info{}, nil
	}
	local := filepath.Join(t.TempDir(), "mihomo")
	testutil.NoError(t, os.WriteFile(local, []byte("local fixture"), 0700))
	cmd = newInstallCommand(func() *app.App { return a })
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--bin", local})
	testutil.NoError(t, cmd.ExecuteContext(t.Context()))
}

func TestInstallCLIAppliesOneAcceleratedRouteAndRejectsObsoleteSettings(t *testing.T) {
	a, _ := installBackend(t)
	queries := 0
	const wantPrefix = "https://accelerator.example/proxy/"
	a.Resolve = func(ctx context.Context, _ string, cfg download.Config) (release.Info, error) {
		queries++
		if cfg.Method != download.MethodAccelerated || cfg.Prefix != wantPrefix {
			t.Fatalf("download route = %+v, want accelerator %s", cfg, wantPrefix)
		}
		return release.Info{Version: "v1.20.0"}, ctx.Err()
	}
	cmd := newInstallCommand(func() *app.App { return a })
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--download-method", "accelerated", "--dry-run"})
	if err := cmd.ExecuteContext(t.Context()); err == nil || !strings.Contains(err.Error(), "--acceleration-prefix") || queries != 0 {
		t.Fatalf("missing address should prompt for a prefix before querying: queries=%d err=%v", queries, err)
	}
	cmd.SetArgs([]string{"--download-method", "accelerated", "--acceleration-prefix", "https://accelerator.example/proxy///", "--dry-run"})
	if err := cmd.ExecuteContext(t.Context()); err != nil || queries != 1 {
		t.Fatalf("accelerated dry run failed: queries=%d err=%v", queries, err)
	}
	for _, args := range [][]string{
		{"--download-method", "unknown"},
		{"--acceleration-prefix", "https://accelerator.example/"},
		{"--download-method", "direct", "--acceleration-prefix", "https://accelerator.example/"},
		{"--download-method", "accelerated", "--acceleration-prefix", ""},
		{"--download-method", "accelerated", "--acceleration-prefix", "https://private-user:private-pass@accelerator.example/"},
		{"--download-method", "accelerated", "--acceleration-prefix", "https://accelerator.example/?token=private-token"},
		{"--download-proxy", "http://proxy.example"},
		{"--download-method", "proxy"},
		{"--download-method", "proxy", "--download-proxy", "https://proxy.example/?token=private-token"},
		{"--proxy-mode", "none"},
		{"--download-source", "official"},
		{"--download-mirror", "https://mirror.example/{version}/{asset}"},
	} {
		cmd := newInstallCommand(func() *app.App { return a })
		cmd.SilenceUsage = true
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		if err := cmd.ExecuteContext(t.Context()); err == nil || strings.Contains(err.Error(), "private-") {
			t.Fatalf("unsupported flags were accepted or exposed: args=%q err=%v", args, err)
		}
	}
	if queries != 1 {
		t.Fatal("invalid settings triggered network activity", queries)
	}
}

func TestInstallCLIUsesStoredProxyAndKeepsExplicitOverridesPrivate(t *testing.T) {
	a, _ := installBackend(t)
	saved := download.Config{Method: download.MethodProxy, ProxyURL: "socks5h://localhost:1080"}
	testutil.NoError(t, a.SaveNetworkPreferences(t.Context(), saved))
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, saved.ProxyURL},
		{[]string{"--download-proxy", "http://user:private-password@localhost:8080"}, "http://user:private-password@localhost:8080"},
	} {
		called := false
		a.Resolve = func(ctx context.Context, _ string, cfg download.Config) (release.Info, error) {
			called = true
			if cfg.Method != download.MethodProxy || cfg.ProxyURL != tc.want {
				t.Fatal("proxy settings were not passed to the version query")
			}
			return release.Info{Version: "v1.20.0"}, ctx.Err()
		}
		cmd := newInstallCommand(func() *app.App { return a })
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(append([]string{"--dry-run"}, tc.args...))
		if err := cmd.ExecuteContext(t.Context()); err != nil || !called || strings.Contains(out.String(), "private-password") {
			t.Fatalf("proxy dry run failed or exposed credentials: %v", err)
		}
	}
	prefs, err := a.ReadPreferences(t.Context())
	if err != nil || prefs.Network != saved {
		t.Fatal("command-line override changed saved preferences", err)
	}
}

func TestFirstInstallMirrorIsScopedToBootstrap(t *testing.T) {
	a, _ := installBackend(t)
	const prefix = "https://mirror.example/proxy/"
	t.Setenv("LAZYCLASH_INSTALL_MIRROR", prefix)
	testutil.NoError(t, executeInstance(t.Context(), a.Home, a.Name, []string{"__install-mirror"}))
	check := func(want string) {
		t.Helper()
		p, err := a.ReadPreferences(t.Context())
		testutil.NoError(t, err)
		if p.FirstInstallMirror != want || p.Network != (download.Config{Method: download.MethodDirect}) {
			t.Fatalf("unexpected preferences: mirror=%q route=%v", p.FirstInstallMirror, p.Network)
		}
	}
	check(prefix)
	var got []download.Config
	a.Resolve = func(_ context.Context, _ string, cfg download.Config) (release.Info, error) {
		got = append(got, cfg)
		return release.Info{Version: "v1.20.0"}, nil
	}
	var output bytes.Buffer
	run := func(args ...string) error {
		cmd := newInstallCommand(func() *app.App { return a })
		cmd.SetArgs(args)
		output.Reset()
		cmd.SetOut(&output)
		cmd.SetErr(&output)
		return cmd.ExecuteContext(t.Context())
	}
	testutil.NoError(t, run("--dry-run", "--download-method", "direct"))
	if strings.Contains(output.String(), prefix) {
		t.Fatal("direct override still advertised a mirror")
	}
	check(prefix)
	downloadRelease := a.DownloadRelease
	a.DownloadRelease = func(ctx context.Context, dest string, info release.Info, cfg download.Config, progress func(download.Progress)) error {
		got = append(got, cfg)
		if len(got) == 3 {
			return errors.New("mirror unavailable")
		}
		return downloadRelease(ctx, dest, info, cfg, progress)
	}
	if err := run("--core-version", "latest"); err == nil {
		t.Fatal("failed download reported success")
	}
	if !strings.Contains(output.String(), prefix) || !strings.Contains(output.String(), "--download-method direct") {
		t.Fatal("CLI did not identify the selected mirror and direct override")
	}
	check(prefix)
	testutil.NoError(t, run("--download-method", "accelerated"))
	if len(got) != 5 || got[0] != (download.Config{Method: download.MethodDirect}) {
		t.Fatalf("unexpected routes: %+v", got)
	}
	for _, cfg := range got[1:] {
		if cfg != (download.Config{Method: download.MethodAccelerated, Prefix: prefix}) {
			t.Fatalf("mirror lost: %+v", got)
		}
	}
	check("")
	stored, _, err := prefs.Read(a.SettingsDir)
	testutil.NoError(t, err)
	if stored.FirstInstallMirror != "" {
		t.Fatal("successful installation did not consume the stored hint")
	}
}
