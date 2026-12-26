package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestOnlineInstallPreparesGeoAfterCommitAndRetainsPartialSuccess(t *testing.T) {
	a, svc := coreFixture(t)
	cfg := download.Config{Method: download.MethodAccelerated, Prefix: "https://mirror.example"}
	successful := []string{"GeoSite.dat", "GeoIP.dat", "ASN.mmdb"}
	data := map[string][]byte{
		"geosite": geotest.GeoSite(),
		"geoip":   geotest.GeoIP(),
		"asn":     geotest.ASNMMDB(),
	}
	var calls atomic.Int32
	started := make(chan struct{})
	a.DownloadGeo = func(ctx context.Context, kind, target string, actual download.Config, report func(download.Progress)) error {
		if actual != cfg || svc.installs != 1 {
			t.Errorf("wrong route or uncommitted installation: route=%+v, installs=%d", actual, svc.installs)
		}
		if _, err := os.Stat(filepath.Join(a.Home, "install-pending.json")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("core install journal present during GEO download: %v", err)
		}
		if calls.Add(1) == 2 {
			close(started)
		}
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			return errors.New("downloads did not run in parallel")
		}
		report(download.Progress{Stage: "geodata", Detail: kind, Downloaded: 15, Total: 30})
		if kind == "mmdb" {
			return errors.Join(context.DeadlineExceeded, errors.New("private fixture transport failure https://private.example/?token=secret"))
		}
		return os.WriteFile(target, data[kind], 0600)
	}
	plan, err := a.PrepareInstall(t.Context(), release.Info{Version: "v1.20.0", Size: 128}, "", false)
	testutil.NoError(t, err)
	var stages []string
	terminal := map[string]download.Progress{}
	bin, _, live := a.paths()
	installed, err := a.InstallCore(t.Context(), plan, cfg, func(p download.Progress) {
		stages = append(stages, p.Stage)
		if p.FileStatus != "" {
			switch p.FileStatus {
			case download.FileStaged:
				if _, err := os.Stat(filepath.Join(live, p.Detail)); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("staged file %s already in runtime: %v", p.Detail, err)
				}
			case download.FileComplete:
				if terminal[p.Detail].FileStatus != download.FileStaged ||
					!bytes.Equal(read(t, filepath.Join(live, p.Detail)), data[geoFileKind(p.Detail)]) {
					t.Errorf("%s was reported ready without staging and publication", p.Detail)
				}
			}
			terminal[p.Detail] = p
		}
	})
	if file := terminal["geoip.metadb"]; file.FileStatus != download.FileTimedOut || file.Downloaded != 15 || file.Total != 30 {
		t.Fatalf("incorrect terminal transfer samples: %+v", terminal)
	}
	for _, name := range successful {
		if terminal[name].FileStatus != download.FileComplete {
			t.Errorf("missing completed transfer for %s: %+v", name, terminal[name])
		}
	}
	result := installed.GeoData
	if err != nil || result == nil || result.Cancelled || result.Warning == "" || strings.Contains(result.Warning, "private") ||
		!slices.Equal(result.Failed, []string{"geoip.metadb"}) || !slices.Equal(result.Prepared, successful) {
		t.Fatalf("installation=%+v, GEO=%+v, error=%v", installed, result, err)
	}
	if len(stages) == 0 || slices.Index(stages, "done") != len(stages)-1 || !slices.Contains(stages, "geodata") {
		t.Fatalf("installation progress: %v", stages)
	}
	if string(read(t, bin)) != "version:v1.20.0" {
		t.Fatal("failed country download did not retain the core")
	}
	for _, name := range successful {
		if !bytes.Equal(read(t, filepath.Join(live, name)), data[geoFileKind(name)]) {
			t.Errorf("completed file %s not retained", name)
		}
	}
	assertMissing(t, filepath.Join(live, "geoip.metadb"))
	calls.Store(0)
	a.DownloadGeo = func(ctx context.Context, kind, target string, _ download.Config, _ func(download.Progress)) error {
		calls.Add(1)
		if kind != "mmdb" {
			return errors.New("already-installed GEO file requested")
		}
		return os.WriteFile(target, geotest.CountryMMDB(), 0600)
	}
	events := map[string][]download.FileStatus{}
	retry, err := a.PrepareDefaultGeo(t.Context(), cfg, func(p download.Progress) {
		if p.FileStatus != "" {
			events[p.Detail] = append(events[p.Detail], p.FileStatus)
		}
	})
	if err != nil || !slices.Equal(retry.Present, successful) || !slices.Equal(retry.Prepared, []string{"geoip.metadb"}) {
		t.Fatalf("retry result=%+v err=%v", retry, err)
	}
	for _, name := range successful {
		if !slices.Equal(events[name], []download.FileStatus{download.FileComplete}) {
			t.Errorf("already-present file %s: %v", name, events[name])
		}
	}
	if !slices.Equal(events["geoip.metadb"], []download.FileStatus{download.FileStaged, download.FileComplete}) {
		t.Fatalf("published file events: %v", events)
	}
	again, err := a.PrepareDefaultGeo(t.Context(), cfg, nil)
	if err != nil || !slices.Equal(again.Present, []string{"geoip.metadb", "GeoSite.dat", "GeoIP.dat", "ASN.mmdb"}) || calls.Load() != 1 || svc.active || len(svc.actions) != 0 {
		t.Fatalf("repeat result=%+v, calls=%d, service=%+v, err=%v", again, calls.Load(), svc, err)
	}
}

func TestPrepareDefaultGeoCancellationKeepsCompletedAsset(t *testing.T) {
	a, svc := installedApp(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	completed := make(chan struct{})
	a.DownloadGeo = func(ctx context.Context, kind, target string, _ download.Config, _ func(download.Progress)) error {
		if kind == "mmdb" {
			err := os.WriteFile(target, geotest.CountryMMDB(), 0600)
			close(completed)
			return err
		}
		<-completed
		cancel()
		return ctx.Err()
	}
	prepared, err := a.PrepareDefaultGeo(ctx, download.Config{}, nil)
	if !errors.Is(err, context.Canceled) || !prepared.Cancelled || prepared.Warning != "" || !slices.Equal(prepared.Prepared, []string{"geoip.metadb"}) {
		t.Fatalf("outcome=%+v, err=%v", prepared, err)
	}
	_, _, live := a.paths()
	if !bytes.Equal(read(t, filepath.Join(live, "geoip.metadb")), geotest.CountryMMDB()) || svc.active || len(svc.actions) != 0 {
		t.Fatal("completed file or stopped service intent lost")
	}
	assertMissing(t, filepath.Join(live, "GeoSite.dat"))
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
}

func TestPrepareDefaultGeoRepairsAliasAndRespectsCustomSource(t *testing.T) {
	a, svc := installedApp(t)
	p := fixtureFile(t, "custom.yaml", []byte("mode: rule\ngeox-url:\n  geosite: https://example.invalid/own.dat\n  geoip: https://example.invalid/own-ip.dat\n  asn: https://example.invalid/own-asn.mmdb\nrules: ['MATCH,DIRECT']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "custom", p))
	testutil.NoError(t, a.Apply(t.Context(), "custom"))
	_, _, live := a.paths()
	write(t, filepath.Join(live, "Country.mmdb"), []byte("bad preferred alias"))
	write(t, filepath.Join(live, "geoip.metadb"), geotest.CountryMMDB())
	write(t, filepath.Join(live, "GeoSite.dat"), []byte("custom site data"))
	write(t, filepath.Join(live, "GeoIP.dat"), []byte("custom IP data"))
	write(t, filepath.Join(live, "ASN.mmdb"), geotest.ASNMMDB())
	var calls atomic.Int32
	a.DownloadGeo = func(context.Context, string, string, download.Config, func(download.Progress)) error {
		calls.Add(1)
		return errors.New("unexpected download")
	}
	result, err := a.PrepareDefaultGeo(t.Context(), download.Config{}, nil)
	if err != nil || !slices.Equal(result.Prepared, []string{"geoip.metadb"}) || !slices.Equal(result.Skipped, []string{"GeoSite.dat", "GeoIP.dat", "ASN.mmdb"}) || calls.Load() != 0 {
		t.Fatalf("alias repair = %+v, calls = %d, err = %v", result, calls.Load(), err)
	}
	assertMissing(t, filepath.Join(live, "Country.mmdb"))
	if string(read(t, filepath.Join(live, "GeoSite.dat"))) != "custom site data" ||
		string(read(t, filepath.Join(live, "GeoIP.dat"))) != "custom IP data" ||
		!bytes.Equal(read(t, filepath.Join(live, "ASN.mmdb")), geotest.ASNMMDB()) {
		t.Fatal("custom GEO data replaced")
	}
	svc.active = true
	result, err = a.PrepareDefaultGeo(t.Context(), download.Config{}, nil)
	if err == nil || !strings.Contains(result.Warning, "stop") || calls.Load() != 0 || len(svc.actions) != 0 || !svc.active {
		t.Fatalf("active service preparation=%+v, actions=%v, error=%v", result, svc.actions, err)
	}
}

func TestPrepareDefaultGeoRechecksServiceAfterDownloads(t *testing.T) {
	a, svc := installedApp(t)
	a.DownloadGeo = func(ctx context.Context, kind, target string, _ download.Config, _ func(download.Progress)) error {
		if kind == "mmdb" {
			return os.WriteFile(target, geotest.CountryMMDB(), 0600)
		}
		return os.WriteFile(target, geotest.GeoSite(), 0600)
	}
	events := map[string][]download.FileStatus{}
	result, err := a.PrepareDefaultGeo(t.Context(), download.Config{}, func(p download.Progress) {
		if p.FileStatus != "" {
			events[p.Detail] = append(events[p.Detail], p.FileStatus)
			if len(events) == 4 {
				svc.active = true
			}
		}
	})
	if err == nil || len(result.Prepared) != 0 || len(result.Failed) != 4 || !svc.active || len(svc.actions) != 0 {
		t.Fatalf("service started during preparation: result=%+v, service=%+v, err=%v", result, svc, err)
	}
	_, _, live := a.paths()
	for _, name := range DefaultGeoFiles() {
		if !slices.Equal(events[name], []download.FileStatus{download.FileStaged, download.FileFailed}) {
			t.Errorf("%s: expected staged then failed, got %v", name, events[name])
		}
		assertMissing(t, filepath.Join(live, name))
	}
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
}

func TestCoreLocalInstallAndLaterReplacementsSkipGeoSeeding(t *testing.T) {
	a, _ := coreFixture(t)
	local := fixtureFile(t, "binary", []byte("version:v1.20.0"))
	var calls atomic.Int32
	a.DownloadGeo = func(context.Context, string, string, download.Config, func(download.Progress)) error {
		calls.Add(1)
		return errors.New("unexpected download")
	}
	for _, step := range []struct {
		version, local string
		reinstall      bool
	}{
		{"v1.20.0", local, false},
		{"v1.20.0", "", false},
		{"v1.20.0", "", true},
		{"v1.21.0", "", false},
	} {
		plan, err := a.PrepareInstall(t.Context(), release.Info{Version: step.version, Size: 128}, step.local, step.reinstall)
		testutil.NoError(t, err)
		result, err := a.InstallCore(t.Context(), plan, download.Config{}, nil)
		if err != nil || result.GeoData != nil || calls.Load() != 0 {
			t.Fatalf("operation %s: GEO=%+v, calls=%d, err=%v", plan.Operation, result.GeoData, calls.Load(), err)
		}
	}
}
