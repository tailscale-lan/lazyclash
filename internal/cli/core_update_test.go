package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestCoreCheckCLIIsReadOnlyAndUsesSessionNetworkSettings(t *testing.T) {
	home := filepath.Join(t.TempDir(), "absent")
	t.Setenv("HTTPS_PROXY", "http://user:private-token@127.0.0.1:18080")
	a, err := app.New(home, "lazyclash-cli-readonly")
	testutil.NoError(t, err)
	queries := 0
	a.QueryLatest = func(ctx context.Context, channel mihomo.Channel, cfg download.Config) (string, error) {
		queries++
		if channel != mihomo.ChannelStable || cfg.Method != download.MethodEnvironment {
			t.Fatal("check did not use explicit channel/environment proxy")
		}
		return "v1.19.35-rain.2", ctx.Err()
	}
	a.DownloadRelease = func(context.Context, string, release.Info, download.Config, func(download.Progress)) error {
		t.Fatal("version check downloaded a core")
		return nil
	}
	cmd := newUpgradeCommand(func() *app.App { return a })
	var out, stderr bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"--check", "--channel", "stable", "--download-method", "environment"})
	testutil.NoError(t, cmd.ExecuteContext(t.Context()))
	var check app.CoreUpdateCheck
	if err := json.Unmarshal(out.Bytes(), &check); err != nil || check.Status != mihomo.UpdateNotInstalled || check.LatestVersion != "v1.19.35-rain.2" || queries != 1 {
		t.Fatalf("check=%+v queries=%d err=%v output=%s", check, queries, err, out.String())
	}
	if strings.Contains(out.String()+stderr.String(), "private-token") || stderr.Len() != 0 {
		t.Fatal("check exposed credentials or emitted progress instead of plain JSON")
	}
	if _, err := os.Lstat(home); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("read-only check created storage or lock", err)
	}
}

func TestCoreUpgradeCLIRequiresConfirmationBeforeBackendAccess(t *testing.T) {
	cmd := newUpgradeCommand(func() *app.App {
		t.Fatal("unconfirmed upgrade accessed backend")
		return nil
	})
	cmd.SetArgs([]string{})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	if err := cmd.ExecuteContext(t.Context()); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatal("unconfirmed upgrade did not explain the explicit confirmation", err)
	}
}

func TestCoreUpgradeCLIExplainsBlockedUpgrade(t *testing.T) {
	for _, tc := range []struct {
		status                  mihomo.UpdateStatus
		latest, channel, en, zh string
	}{
		{mihomo.UpdateNotInstalled, "v1.21.0", "stable", "lazyclash core install", "lazyclash core install"},
		{mihomo.UpdateAhead, "v1.19.0", "stable", "newer", "高于"},
		{mihomo.UpdateUnavailable, "v1.21.0", "stable", "recovery is pending", "安装恢复尚未完成"},
		{mihomo.UpdateIncomparable, "v1.custom", "stable", "cannot be established", "无法确定版本先后"},
	} {
		t.Run(string(tc.status)+"/"+tc.channel, func(t *testing.T) {
			a, svc := installBackend(t)
			if tc.status != mihomo.UpdateNotInstalled {
				a.Resolve = func(context.Context, string, download.Config) (release.Info, error) {
					return release.Info{Version: "v1.20.0"}, nil
				}
				install := newInstallCommand(func() *app.App { return a })
				var setup bytes.Buffer
				install.SetOut(&setup)
				install.SetErr(&setup)
				install.SetArgs([]string{})
				testutil.NoError(t, install.ExecuteContext(t.Context()))
			}
			if tc.status == mihomo.UpdateUnavailable {
				testutil.NoError(t, os.WriteFile(filepath.Join(a.Home, "install-pending.json"), []byte("{}"), 0600))
			}
			a.QueryLatest = func(context.Context, mihomo.Channel, download.Config) (string, error) {
				return tc.latest, nil
			}
			a.Resolve = func(context.Context, string, download.Config) (release.Info, error) {
				t.Fatal("blocked upgrade resolved an archive")
				return release.Info{}, nil
			}
			for lang, want := range map[string]string{i18n.English: tc.en, i18n.Chinese: tc.zh} {
				cmd := newUpgradeCommand(func() *app.App { return a })
				cmd.Annotations = map[string]string{"i18n.explicit": lang}
				cmd.SilenceErrors, cmd.SilenceUsage = true, true
				var out, stderr bytes.Buffer
				cmd.SetOut(&out)
				cmd.SetErr(&stderr)
				cmd.SetArgs([]string{"--yes", "--channel", tc.channel})
				err := cmd.ExecuteContext(t.Context())
				if ExitCode(err) != 1 || out.Len() != 0 || stderr.Len() != 0 || svc.actions != 0 {
					t.Fatalf("unexpected upgrade result: %v, %q, %q, actions=%d", err, out.String(), stderr.String(), svc.actions)
				}
				printCommandError(cmd, err)
				if got := stderr.String(); !strings.Contains(got, want) || tc.status == mihomo.UpdateAhead && (!strings.Contains(got, "v1.20.0") || !strings.Contains(got, tc.latest)) {
					t.Errorf("%s: got %q, want %q", lang, got, want)
				}
				if tc.status == mihomo.UpdateUnavailable && !diag.RequiresAttention(err) {
					t.Error("lost recovery diagnostic")
				}
			}
		})
	}
}

func TestCoreCheckCLIReportsNetworkAndPreferenceFailures(t *testing.T) {
	a, err := app.New(t.TempDir(), "lazyclash-cli-read-error")
	testutil.NoError(t, err)
	a.QueryLatest = func(context.Context, mihomo.Channel, download.Config) (string, error) {
		return "", errors.New("fixture query timed out")
	}
	for _, corrupted := range []bool{false, true} {
		if corrupted {
			testutil.NoError(t, os.WriteFile(filepath.Join(a.SettingsDir, "settings.json"), []byte("invalid"), 0600))
		}
		cmd := newUpgradeCommand(func() *app.App { return a })
		cmd.SilenceUsage = true
		var out, stderr bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&stderr)
		cmd.SetArgs([]string{"--check"})
		if err := cmd.ExecuteContext(t.Context()); err == nil || out.Len() != 0 {
			t.Fatal("failed query produced a successful check", err)
		}
		if _, err := os.Lstat(filepath.Join(a.Home, ".lock")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("failed check created a lock file")
		}
	}
}

func TestCoreUpgradeCLIUsesReviewedVersionAndSharedUpdater(t *testing.T) {
	a, svc := installBackend(t)
	a.Resolve = func(ctx context.Context, selection string, cfg download.Config) (release.Info, error) {
		return release.Info{Version: "v1.20.0"}, ctx.Err()
	}
	install := newInstallCommand(func() *app.App { return a })
	var setup bytes.Buffer
	install.SetOut(&setup)
	install.SetErr(&setup)
	testutil.NoError(t, install.ExecuteContext(t.Context()))
	a.QueryLatest = func(ctx context.Context, channel mihomo.Channel, cfg download.Config) (string, error) {
		return "v1.21.0", ctx.Err()
	}
	a.Resolve = func(ctx context.Context, selection string, cfg download.Config) (release.Info, error) {
		if selection != "v1.21.0" {
			t.Fatal("upgrade resolved a moving latest target", selection)
		}
		return release.Info{Version: selection}, ctx.Err()
	}
	a.DownloadRelease = func(ctx context.Context, dest string, release release.Info, cfg download.Config, progress func(download.Progress)) error {
		progress(download.Progress{Stage: "download", Downloaded: 64, Total: 64, Detail: "fixture download"})
		return os.WriteFile(dest, []byte("version:"+release.Version), 0700)
	}
	a.Version = func(ctx context.Context, path string) (string, error) {
		raw, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		if version, ok := strings.CutPrefix(string(raw), "version:"); ok {
			return version, ctx.Err()
		}
		return "v1.20.0", ctx.Err()
	}
	// Exercise the interactive path after the terminal requirement is satisfied.
	for _, answer := range []string{"n\n", "\n", ""} {
		cmd := newUpgradeCommand(func() *app.App { return a })
		cmd.SetIn(strings.NewReader(answer))
		cmd.SetContext(t.Context())
		var out, stderr bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&stderr)
		err := cmd.RunE(cmd, nil)
		if ExitCode(err) != 1 || out.Len() != 0 || !strings.Contains(stderr.String(), "v1.20.0 → v1.21.0") || !strings.Contains(stderr.String(), "[y/N]") {
			t.Fatalf("answer=%q err=%v progress=%q", answer, err, stderr.String())
		}
	}
	cmd := newUpgradeCommand(func() *app.App { return a })
	var out, stderr bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"--yes"})
	testutil.NoError(t, cmd.ExecuteContext(t.Context()))
	var upgraded app.CoreUpgradeResult
	if err := json.Unmarshal(out.Bytes(), &upgraded); err != nil || upgraded.InstalledVersion != "v1.21.0" || upgraded.PreviousVersion != "v1.20.0" || upgraded.Restarted {
		t.Fatalf("result=%+v err=%v", upgraded, err)
	}
	if svc.actions != 0 || !strings.Contains(stderr.String(), "fixture download") {
		t.Fatal("inactive service was restarted or progress was not emitted")
	}
	// Re-running the same upgrade is successful without another deployment.
	out.Reset()
	stderr.Reset()
	testutil.NoError(t, cmd.ExecuteContext(t.Context()))
	if err := json.Unmarshal(out.Bytes(), &upgraded); err != nil || upgraded.PreviousVersion != "v1.21.0" || upgraded.InstalledVersion != "v1.21.0" || upgraded.Restarted || svc.actions != 0 || stderr.Len() != 0 {
		t.Fatalf("repeated upgrade: result=%+v progress=%q err=%v", upgraded, stderr.String(), err)
	}
}

func TestUpgradeConfirmationAcceptsOnlyAffirmativeResponsesAndCanBeInterrupted(t *testing.T) {
	for _, answer := range []string{"y\n", "YES\n"} {
		if yes, err := readConfirmation(t.Context(), strings.NewReader(answer)); err != nil || !yes {
			t.Fatalf("answer=%q confirmed=%v err=%v", answer, yes, err)
		}
	}
	reader, writer, err := os.Pipe()
	testutil.NoError(t, err)
	defer reader.Close()
	defer writer.Close()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		_, err := readConfirmation(ctx, reader)
		done <- err
	}()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("confirmation kept waiting for input after cancellation")
	}
}
