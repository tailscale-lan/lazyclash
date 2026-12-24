package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/bundle"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func bundleFixture(t *testing.T, version string) *bundle.Bundle {
	t.Helper()
	dir := t.TempDir()
	pack := func(name string, data []byte) []byte {
		var out bytes.Buffer
		gz := gzip.NewWriter(&out)
		_, _ = gz.Write(data)
		testutil.NoError(t, gz.Close())
		testutil.NoError(t, os.WriteFile(filepath.Join(dir, name+".gz"), out.Bytes(), 0600))
		return out.Bytes()
	}
	sum := func(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
	core := pack("core", []byte("#!/bin/sh\necho 'Mihomo Meta "+version+" fixture'\n"))
	geo := map[string]bundle.File{}
	for kind, file := range map[string]struct {
		name string
		data []byte
	}{"mmdb": {"geoip.metadb", geotest.CountryMMDB()}, "geosite": {"GeoSite.dat", geotest.GeoSite()}, "geoip": {"GeoIP.dat", geotest.GeoIP()}, "asn": {"ASN.mmdb", geotest.ASNMMDB()}} {
		pack(kind, file.data)
		geo[kind] = bundle.File{Name: file.name, SHA256: sum(file.data), Size: int64(len(file.data))}
	}
	raw, err := json.Marshal(map[string]any{"version": version, "arch": "arm64", "geo": geo,
		"core": bundle.File{Name: "mihomo-linux-arm64-" + version + ".gz", SHA256: sum(core), Size: int64(len(core))}})
	testutil.NoError(t, err)
	testutil.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0600))
	b, err := bundle.New(os.DirFS(dir))
	testutil.NoError(t, err)
	return b
}

func TestBundledFirstInstallUsesNoNetwork(t *testing.T) {
	const version = "v1.19.35-rain.2"
	a, _ := testApp(t)
	a.Bundle = bundleFixture(t, version)
	a.Version = mihomo.BinaryVersion
	a.QueryLatest = func(context.Context, mihomo.Channel, download.Config) (string, error) {
		t.Fatal("first installation queried the latest version")
		return "", nil
	}
	a.Resolve = func(context.Context, string, download.Config) (release.Info, error) {
		t.Fatal("first installation resolved an online release")
		return release.Info{}, nil
	}
	a.DownloadRelease = func(context.Context, string, release.Info, download.Config, func(download.Progress)) error {
		t.Fatal("first installation downloaded the core")
		return nil
	}
	a.DownloadGeo = func(context.Context, string, string, download.Config, func(download.Progress)) error {
		t.Error("first installation downloaded GEO data")
		return nil
	}
	ctx := t.Context()
	check, err := a.CheckUpdate(ctx, mihomo.ChannelStable, download.Config{})
	if err != nil || !check.Bundled || check.LatestVersion != version {
		t.Fatalf("bundled core not offered: %+v %v", check, err)
	}
	asset, err := a.ResolveRelease(ctx, "", download.Config{})
	testutil.NoError(t, err)
	plan, err := a.PrepareInstall(ctx, asset, "", false)
	testutil.NoError(t, err)
	result, err := a.InstallCore(ctx, plan, download.Config{}, nil)
	testutil.NoError(t, err)
	if result.InstalledVersion != version || result.GeoData == nil || len(result.GeoData.Prepared) != 4 || result.GeoData.Warning != "" {
		t.Fatalf("incomplete offline installation: %+v %+v", result, result.GeoData)
	}
	// Once installed, "latest" means the newest published release again.
	queried := false
	a.Resolve = func(context.Context, string, download.Config) (release.Info, error) {
		queried = true
		return release.Info{}, nil
	}
	if _, err := a.ResolveRelease(ctx, "latest", download.Config{}); err != nil || !queried {
		t.Fatal("bundled core hides newer releases", err)
	}
}

func TestDamagedBundleIsNeverInstalled(t *testing.T) {
	b := bundleFixture(t, "v1.19.35-rain.2")
	info := b.Core()
	dest := filepath.Join(t.TempDir(), "mihomo")
	info.Size++
	if err := b.ExtractCore(t.Context(), dest, info, nil); err == nil {
		t.Fatal("changed plan accepted")
	}
	archive := bytes.NewReader(bytes.Repeat([]byte("x"), int(b.Core().Size)))
	if err := release.Unpack(t.Context(), dest, archive, b.Core(), fmt.Sprintf("%064d", 0), nil); err == nil {
		t.Fatal("corrupt archive accepted")
	}
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		t.Fatal("rejected core was left on disk")
	}
}

func TestSharedBypassReachesDeployedRules(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_CURRENT_DESKTOP", "")
	path := fixtureFile(t, "profile.yaml", []byte("proxy-groups: [{name: ROUTE, type: select, proxies: [DIRECT]}]\nrules: ['GEOIP,CN,DIRECT', 'MATCH,ROUTE']\n"))
	testutil.NoError(t, addTestSubscription(ctx, a, "saved", path))
	testutil.NoError(t, a.Apply(ctx, "saved"))
	saved := proxy.BypassRules{}
	for list, want := range map[string]int{"ip.sb," + proxy.ChinaBypass: 6, "": 2} {
		draft := proxy.BypassRules{CommonBypass: list}
		testutil.NoError(t, a.SaveBypassRules(ctx, saved, draft))
		saved = draft
		s, err := a.Snapshot(ctx)
		if rules := generatedDocument(t, a)["rules"].([]any); err != nil || s.CoreBypassPending || len(rules) != want {
			t.Fatalf("%q deployed %v, %v", list, rules, err)
		}
		if s.TerminalBypass.Custom != strings.TrimSuffix(strings.TrimSuffix(list, proxy.ChinaBypass), ",") {
			t.Fatalf("GEO entries reached NO_PROXY: %q", s.TerminalBypass.Custom)
		}
	}
	// A client from before this setting saved the list without the core.
	testutil.NoError(t, prefs.Edit(ctx, a.Home, a.SettingsDir, func(p *prefs.Values) error { p.CommonBypass = "ip.sb"; return nil }))
	saved.CommonBypass = "ip.sb"
	if s, err := a.Snapshot(ctx); err != nil || !s.CoreBypassPending {
		t.Fatal("missing core rules were not reported", err)
	}
	testutil.NoError(t, a.SaveBypassRules(ctx, saved, saved))
	if rules := generatedDocument(t, a)["rules"].([]any); len(rules) != 3 || rules[0] != "DOMAIN-SUFFIX,ip.sb,DIRECT" {
		t.Fatal(rules)
	}
}

// Local installations skip GEO preparation, but their first profile still
// needs the databases that its rules refer to.
func TestBundleSuppliesGeoForLocalCore(t *testing.T) {
	a, _ := installedApp(t)
	a.Bundle = bundleFixture(t, "v1.19.35-rain.2")
	_, _, live := a.paths()
	plain := fixtureFile(t, "plain.yaml", []byte("rules: ['MATCH,DIRECT']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "plain", plain))
	testutil.NoError(t, a.Apply(t.Context(), "plain"))
	files, err := hashGeoFiles(t.Context(), live)
	if err != nil || len(files) != 0 {
		t.Fatalf("a profile without GEO rules installed databases: %v %v", files, err)
	}
	path := fixtureFile(t, "profile.yaml", []byte("proxy-groups: [{name: ROUTE, type: select, proxies: [DIRECT]}]\nrules: ['GEOSITE,cn,DIRECT', 'GEOIP,CN,DIRECT', 'MATCH,ROUTE']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "saved", path))
	testutil.NoError(t, a.Apply(t.Context(), "saved"))
	files, err = hashGeoFiles(t.Context(), live)
	if err != nil || files["GeoSite.dat"] == "" || files["geoip.metadb"] == "" || len(files) != 2 {
		t.Fatalf("missing bundled GEO data: %v %v", files, err)
	}
}
