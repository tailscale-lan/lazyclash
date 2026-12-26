package tui

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/service"
)

// A real PTY can run this opt-in fixture through a test binary. It uses no
// app storage, network, executable or system service, and writes only a report.
func TestCoreUpdatePTYFixture(t *testing.T) {
	report := ptyReportPath(t, "CORE_UPDATE")
	var checks, upgrades atomic.Int32
	var resolves, prepares, reinstalls, replacements atomic.Int32
	b := &fakeBackend{snapshot: app.Snapshot{
		Installed: true, ConfigReady: true, HasRun: true, Version: "v1.19.32", ServiceName: "lazyclash-fixture",
		Service:      service.Status{State: "inactive"},
		Capabilities: app.Capabilities{Backend: service.BuiltinBackend, Scope: "user", Runtime: app.Capability{Supported: true}},
	}}
	b.checkUpdate = func(ctx context.Context, channel mihomo.Channel, cfg download.Config) (app.CoreUpdateCheck, error) {
		checks.Add(1)
		select {
		case <-ctx.Done():
			return app.CoreUpdateCheck{}, ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
		return app.CoreUpdateCheck{InstalledVersion: "v1.19.32", LatestVersion: "v1.19.33", Channel: mihomo.ChannelStable, Status: mihomo.UpdateAvailable, CheckedAt: time.Now()}, nil
	}
	b.upgradeCore = func(ctx context.Context, check app.CoreUpdateCheck, cfg download.Config, progress func(download.Progress)) (app.CoreUpgradeResult, error) {
		upgrades.Add(1)
		progress(download.Progress{Stage: "download", Downloaded: 1024, Total: 4096, Detail: "Fixture transfer; cancellation is safe"})
		<-ctx.Done()
		progress(download.Progress{Stage: "rollback", Detail: "Fixture recovery in progress"})
		time.Sleep(150 * time.Millisecond)
		return app.CoreUpgradeResult{}, ctx.Err()
	}
	b.resolve = func(ctx context.Context, tag string, _ download.Config) (release.Info, error) {
		resolves.Add(1)
		r := testRelease()
		r.Version = tag
		return r, ctx.Err()
	}
	b.prepare = func(ctx context.Context, r release.Info, local string, reinstall bool) (app.InstallPlan, error) {
		prepares.Add(1)
		existing := b.snapshot.Version
		if local != "" {
			if local != "/tmp/same-mihomo" {
				return app.InstallPlan{}, fmt.Errorf("unexpected fixture path %q", local)
			}
			r = release.Info{Version: existing, Asset: filepath.Base(local)}
		}
		op := "update"
		if r.Version == existing {
			op = "use existing"
			if reinstall {
				reinstalls.Add(1)
				op = "reinstall"
			}
		}
		return app.InstallPlan{Release: r, Local: local, ExistingVersion: existing, Operation: op, ActualPath: "/tmp/mihomo"}, ctx.Err()
	}
	b.install = func(ctx context.Context, p app.InstallPlan, _ download.Config, _ func(download.Progress)) (app.InstallResult, error) {
		replacements.Add(1)
		if p.Operation != "reinstall" {
			return app.InstallResult{}, fmt.Errorf("unexpected fixture operation %q", p.Operation)
		}
		return app.InstallResult{InstalledVersion: p.Release.Version, Operation: p.Operation}, ctx.Err()
	}
	language := ptyLanguage("CORE_UPDATE")
	testutil.NoError(t, Run(context.Background(), b, b, language))
	writePTYReport(t, report, map[string]int32{
		"checks": checks.Load(), "upgrades": upgrades.Load(),
		"resolves": resolves.Load(), "prepares": prepares.Load(), "reinstalls": reinstalls.Load(), "replacements": replacements.Load(),
	})
}
