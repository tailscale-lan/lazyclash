package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestPreferencesPersistSafeSettingsAndKeepCredentialsSessionOnly(t *testing.T) {
	a, _ := testApp(t)
	saved, err := a.ReadPreferences(t.Context())
	if err != nil || saved.Network.Method != download.MethodDirect || saved.Theme != prefs.ThemeDark || saved.StartPage != prefs.StartPageOverview || saved.HasRun || saved.GuideDismissed {
		t.Fatalf("defaults=%+v err=%v", saved, err)
	}
	for _, cfg := range []download.Config{
		{Method: download.MethodAccelerated, Prefix: "https://mirror.example/?token=private-token"},
		{Method: download.MethodAccelerated, Prefix: "https://user:private-token@mirror.example/"},
		{Method: download.MethodAccelerated, Prefix: "https://mirror.example/private-token"},
		{Method: download.MethodAccelerated, Prefix: "https://mirror.example/#private-token"},
		{Method: download.MethodProxy, ProxyURL: "http://user:private-token@proxy.example"},
	} {
		if err := a.SaveNetworkPreferences(t.Context(), cfg); err == nil || strings.Contains(err.Error(), "private-token") {
			t.Fatalf("credential preference accepted or echoed: %v", err)
		}
	}
	assertMissing(t, filepath.Join(a.SettingsDir, "settings.json"))
	testutil.NoError(t, a.SaveNetworkPreferences(t.Context(), download.Config{Method: download.MethodDirect, Prefix: "https://private-token.example/access"}))
	if strings.Contains(string(read(t, filepath.Join(a.SettingsDir, "settings.json"))), "private-token") {
		t.Fatal("inactive connection setting leaked into preferences")
	}
	good := download.Config{Method: download.MethodAccelerated, Prefix: "https://mirror.example/proxy/"}
	testutil.NoError(t, a.SaveNetworkPreferences(t.Context(), good))
	testutil.NoError(t, a.SetGuideDismissed(t.Context(), true))
	info, err := os.Stat(filepath.Join(a.SettingsDir, "settings.json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("permissions=%v err=%v", info, err)
	}
	other, err := New(a.Home, a.Name)
	testutil.NoError(t, err)
	loaded, err := other.ReadPreferences(t.Context())
	if err != nil || loaded.Network != good || !loaded.GuideDismissed {
		t.Fatalf("loaded=%+v err=%v", loaded, err)
	}
}

func TestSavingDownloadRouteRemembersOnlySelectedAddress(t *testing.T) {
	a, _ := testApp(t)
	prefix := "https://accelerator.example/cache/"
	proxy := "socks5h://127.0.0.1:1080"
	for _, cfg := range []download.Config{
		{Method: download.MethodProxy, ProxyURL: proxy},
		{Method: download.MethodAccelerated, Prefix: prefix, ProxyURL: "http://stale.example"},
		{Method: download.MethodDirect, Prefix: "discarded", ProxyURL: "discarded"},
	} {
		testutil.NoError(t, a.SaveNetworkPreferences(t.Context(), cfg))
	}
	path := filepath.Join(a.SettingsDir, "settings.json")
	before := string(read(t, path))
	invalid := download.Config{Method: download.MethodProxy, ProxyURL: "socks5://user:private-password@localhost:1080"}
	if err := invalid.Validate(); err != nil {
		t.Fatalf("authenticated proxy was rejected for a connection test: %v", err)
	}
	if err := a.SaveNetworkPreferences(t.Context(), invalid); err == nil || strings.Contains(err.Error(), "private-") || string(read(t, path)) != before {
		t.Fatalf("failed save exposed credentials or changed settings: %v", err)
	}
	reopened, err := New(a.Home, a.Name)
	testutil.NoError(t, err)
	saved, err := reopened.ReadPreferences(t.Context())
	want := download.Config{Method: download.MethodDirect, Prefix: prefix, ProxyURL: proxy}
	if err != nil || saved.Network != want {
		t.Fatalf("reopened download settings = %+v, err = %v, want %+v", saved.Network, err, want)
	}
}

func TestThemePreferenceDefaultsAndPersists(t *testing.T) {
	a, _ := testApp(t)
	path := filepath.Join(a.SettingsDir, "settings.json")
	for _, raw := range []string{`{"Language":"zh-Hans"}`, `{"Language":"zh-Hans","Theme":"unknown"}`} {
		write(t, path, []byte(raw))
		saved, err := a.ReadPreferences(t.Context())
		if err != nil || saved.Theme != prefs.ThemeDark || string(read(t, path)) != raw {
			t.Fatalf("reading %s: prefs=%+v err=%v", raw, saved, err)
		}
	}
	for _, theme := range []string{prefs.ThemeLight, prefs.ThemeDark, prefs.ThemeAuto} {
		testutil.NoError(t, a.SaveThemePreference(t.Context(), theme))
		saved, err := a.ReadPreferences(t.Context())
		if err != nil || saved.Theme != theme || saved.Language != "zh-Hans" {
			t.Fatalf("saved %s: prefs=%+v err=%v", theme, saved, err)
		}
	}
	before := string(read(t, path))
	for _, invalid := range []string{"", "unknown"} {
		if err := a.SaveThemePreference(t.Context(), invalid); err == nil || string(read(t, path)) != before {
			t.Fatalf("invalid theme %q was saved", invalid)
		}
	}
}

func TestIconStylePreferenceDefaultsAndPersists(t *testing.T) {
	a, _ := testApp(t)
	path := filepath.Join(a.SettingsDir, "settings.json")
	for _, raw := range []string{`{"Language":"zh-Hans"}`, `{"Language":"zh-Hans","IconStyle":"unknown"}`, `{"Language":"zh-Hans","IconStyle":"auto"}`} {
		write(t, path, []byte(raw))
		saved, err := a.ReadPreferences(t.Context())
		if err != nil || saved.IconStyle != prefs.IconsBasic || string(read(t, path)) != raw {
			t.Fatalf("reading %s: prefs=%+v err=%v", raw, saved, err)
		}
	}
	for _, style := range []string{prefs.IconsNerd, prefs.IconsBasic} {
		testutil.NoError(t, a.SaveIconStylePreference(t.Context(), style))
		saved, err := a.ReadPreferences(t.Context())
		if err != nil || saved.IconStyle != style || saved.Language != "zh-Hans" {
			t.Fatalf("saved %s: prefs=%+v err=%v", style, saved, err)
		}
	}
	before := string(read(t, path))
	for _, invalid := range []string{"", "auto", "unknown"} {
		if err := a.SaveIconStylePreference(t.Context(), invalid); err == nil || string(read(t, path)) != before {
			t.Fatalf("invalid style %q was saved", invalid)
		}
	}
}

func TestStartPagePreferenceDefaultsAndPersists(t *testing.T) {
	a, _ := testApp(t)
	path := filepath.Join(a.SettingsDir, "settings.json")
	for _, raw := range []string{`{"Language":"zh-Hans"}`, `{"Language":"zh-Hans","StartPage":"unknown"}`} {
		write(t, path, []byte(raw))
		saved, err := a.ReadPreferences(t.Context())
		if err != nil || saved.StartPage != prefs.StartPageOverview || string(read(t, path)) != raw {
			t.Fatalf("reading %s: prefs=%+v err=%v", raw, saved, err)
		}
	}
	for _, page := range []string{"overview", "proxies", "profiles", "connections", "rules", "logs", "settings"} {
		testutil.NoError(t, a.SaveStartPagePreference(t.Context(), page))
		saved, err := a.ReadPreferences(t.Context())
		if err != nil || saved.StartPage != page || saved.Language != "zh-Hans" {
			t.Fatalf("saved %s: prefs=%+v err=%v", page, saved, err)
		}
	}
	before := string(read(t, path))
	for _, invalid := range []string{"", "unknown"} {
		if err := a.SaveStartPagePreference(t.Context(), invalid); err == nil || string(read(t, path)) != before {
			t.Fatalf("invalid start page %q was saved", invalid)
		}
	}
	testutil.NoError(t, a.SaveLanguagePreference(t.Context(), "en"))
	saved, err := a.ReadPreferences(t.Context())
	if err != nil || saved.StartPage != "settings" || saved.Language != "en" {
		t.Fatalf("language change lost startup page: prefs=%+v err=%v", saved, err)
	}
}

func TestSuccessfulFirstRunSurvivesStopAndLaterSessions(t *testing.T) {
	a, _ := installedApp(t)
	snapshot, err := a.Snapshot(t.Context())
	if err != nil || !snapshot.ConfigReady || snapshot.HasRun {
		t.Fatalf("before=%+v err=%v", snapshot, err)
	}
	testutil.NoError(t, a.Control(t.Context(), "start"))
	testutil.NoError(t, a.Control(t.Context(), "stop"))
	snapshot, err = a.Snapshot(t.Context())
	if err != nil || !snapshot.HasRun || snapshot.Service.Active {
		t.Fatalf("after stop=%+v err=%v", snapshot, err)
	}
	loaded, err := a.ReadPreferences(t.Context())
	if err != nil || !loaded.HasRun {
		t.Fatalf("persisted=%+v err=%v", loaded, err)
	}
}

func TestFirstImportedProfileIsPrivateValidatedAndSelected(t *testing.T) {
	a, _ := installedApp(t)
	source := fixtureFile(t, "import.yaml", []byte("proxies: []\nrules: ['MATCH,DIRECT']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "imported", source))
	write(t, source, []byte("proxies: private-token-scalar\n"))
	if err := addTestSubscription(t.Context(), a, "bad-structure", source); err == nil || strings.Contains(err.Error(), "private-token") {
		t.Fatalf("invalid Mihomo structure accepted or echoed: %v", err)
	}
	snapshot, err := a.Snapshot(t.Context())
	if err != nil || snapshot.Applied != testProfileID(t, a, "imported") || snapshot.Service.Active || !snapshot.ConfigReady || len(snapshot.UnvalidatedProfiles) != 0 {
		t.Fatalf("after import=%+v err=%v", snapshot, err)
	}
	info, err := os.Stat(savedSourcePath(t, a, "imported"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("permissions=%v err=%v", info, err)
	}
	write(t, source, []byte("secret-token: [malformed"))
	if err := addTestSubscription(t.Context(), a, "invalid", source); err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("invalid import: %v", err)
	}
}

func TestInvalidPreferencesArePreserved(t *testing.T) {
	a, _ := testApp(t)
	path := filepath.Join(a.SettingsDir, "settings.json")
	testutil.NoError(t, os.MkdirAll(a.Home, 0700))
	write(t, path, []byte("user edited not JSON"))
	if err := a.SetGuideDismissed(t.Context(), true); err == nil {
		t.Fatal("invalid existing preferences overwritten")
	}
	if string(read(t, path)) != "user edited not JSON" {
		t.Fatal("user preferences changed")
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		t.Fatal("user preferences removed")
	}
}

func TestObservedOwnedRunningEngineKeepsHistoryAfterAnIntentionalStop(t *testing.T) {
	a, svc := installedApp(t)
	// Model an existing installation started with systemctl rather than Control.
	svc.active = true
	snapshot, err := a.Snapshot(t.Context())
	if err != nil || !snapshot.Service.Active || !snapshot.HasRun {
		t.Fatalf("observed running engine=%+v err=%v", snapshot, err)
	}
	testutil.NoError(t, a.Control(t.Context(), "stop"))
	snapshot, err = a.Snapshot(t.Context())
	if err != nil || snapshot.Service.Active || !snapshot.HasRun {
		t.Fatalf("history disappeared after stop: %+v err=%v", snapshot, err)
	}
	saved, err := a.ReadPreferences(t.Context())
	if err != nil || !saved.HasRun {
		t.Fatalf("history was not persisted: %+v err=%v", saved, err)
	}
}

func TestUnsupportedNetworkPreferencesNeverSilentlyBecomeDirectOrGetOverwritten(t *testing.T) {
	for _, raw := range []string{
		`{"Network":{"source":"prefix","prefix":"https://accelerator.example/","proxy_mode":"environment"}}`,
		`{"Network":{"source":"mirror","mirror":"https://mirror.example/{version}/{asset}","proxy_mode":"none"}}`,
		`{"Network":{"source":"official","proxy_mode":"custom","proxy_url":"http://user:private-token@proxy.example"}}`,
		`{"Network":{"source":"official","proxy_mode":"none","future_setting":"private-token"}}`,
		`{"Network":{"method":"direct","source":"official","proxy_mode":"none"}}`,
		`{"Network":{"source":null,"proxy_mode":null}}`,
		`{"Network":{"method":"unknown"}}`,
		`{"Network":{"method":"accelerated","prefix":"https://user:private-token@accelerator.example/"}}`,
		`{"Network":{"method":"proxy","proxy_url":""}}`,
		`{"Network":{"method":"direct","proxy_url":"https://user:private-token@proxy.example"}}`,
	} {
		a, _ := testApp(t)
		path := filepath.Join(a.SettingsDir, "settings.json")
		write(t, path, []byte(raw))
		if _, err := a.ReadPreferences(t.Context()); err == nil || strings.Contains(err.Error(), "private-") {
			t.Fatalf("unsupported stored settings were accepted or exposed: %v", err)
		}
		if err := a.SaveNetworkPreferences(t.Context(), download.Config{Method: download.MethodDirect}); err == nil {
			t.Fatal("save overwrote unsupported stored settings")
		}
		if string(read(t, path)) != raw {
			t.Fatal("unsupported preference file was changed")
		}
	}
}

func TestFirstInstallMirrorHonorsSavedRoutesAndRejectsSecrets(t *testing.T) {
	ctx := t.Context()
	a, _ := testApp(t)
	path := filepath.Join(a.SettingsDir, prefs.Filename)
	testutil.NoError(t, a.SetFirstInstallMirror(ctx, ""))
	for _, bad := range []string{"http://mirror.example/", "https://user:secret@example.org/", "https://example.org/secret/", "https://example.org/?token=secret"} {
		if err := a.SetFirstInstallMirror(ctx, bad); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unsafe mirror accepted or exposed: %v", err)
		}
	}
	assertMissing(t, path)
	const prefix = "https://mirror.example/"
	testutil.NoError(t, a.SetFirstInstallMirror(ctx, "https://first.example/"))
	testutil.NoError(t, a.SetFirstInstallMirror(ctx, prefix))
	testutil.NoError(t, a.SaveLanguagePreference(ctx, "en"))
	p, err := a.ReadPreferences(ctx)
	testutil.NoError(t, err)
	if p.FirstInstallMirror != prefix || p.Network.Method != download.MethodDirect {
		t.Fatal("bootstrap mirror lost or persisted as global download method")
	}
	for _, saved := range []download.Config{
		{Method: download.MethodDirect},
		{Method: download.MethodProxy, ProxyURL: "http://localhost:7890"},
		{Method: download.MethodAccelerated, Prefix: "https://saved.example/"},
	} {
		testutil.NoError(t, a.SaveNetworkPreferences(ctx, saved))
		before := string(read(t, path))
		testutil.NoError(t, a.SetFirstInstallMirror(ctx, prefix))
		p, err := a.ReadPreferences(ctx)
		testutil.NoError(t, err)
		if string(read(t, path)) != before || (download.Config{}).WithRoute(p.Network) != saved || p.FirstInstallMirror != "" {
			t.Fatal("installer overrode a saved download choice")
		}
	}
}
