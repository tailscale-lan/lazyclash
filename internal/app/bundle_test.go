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
	"testing"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/bundle"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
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

func TestBypassChinaSettingRebuildsAppliedRules(t *testing.T) {
	a, _ := installedApp(t)
	path := fixtureFile(t, "profile.yaml", []byte("proxy-groups: [{name: ROUTE, type: select, proxies: [DIRECT]}]\nrules: ['GEOIP,CN,DIRECT', 'MATCH,ROUTE']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "saved", path))
	testutil.NoError(t, a.Apply(t.Context(), "saved"))
	count := func() int { return len(generatedDocument(t, a)["rules"].([]any)) }
	if count() != 5 {
		t.Fatal("a new installation does not bypass China")
	}
	for value, want := range map[string]int{"off": 2, "on": 5} {
		testutil.NoError(t, a.SetCoreSetting(t.Context(), "bypass-china", value))
		if count() != want {
			t.Fatalf("%s left %d rules, want %d", value, count(), want)
		}
	}
}

// Local installations skip GEO preparation, but their first profile still
// needs the databases that the China rules refer to.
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
	path := fixtureFile(t, "profile.yaml", []byte("proxy-groups: [{name: ROUTE, type: select, proxies: [DIRECT]}]\nrules: ['MATCH,ROUTE']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "saved", path))
	testutil.NoError(t, a.Apply(t.Context(), "saved"))
	files, err = hashGeoFiles(t.Context(), live)
	if err != nil || files["GeoSite.dat"] == "" || files["geoip.metadb"] == "" || len(files) != 2 {
		t.Fatalf("missing bundled GEO data: %v %v", files, err)
	}
}
