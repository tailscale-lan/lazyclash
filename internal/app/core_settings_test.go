package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func appliedConfigFields(t *testing.T, a *App) map[string]any {
	t.Helper()
	_, path, _ := a.paths()
	var cfg map[string]any
	testutil.NoError(t, yaml.Unmarshal(read(t, path), &cfg))
	return cfg
}

func TestInstanceCoreSettingsSurviveProfileSwitchRefreshAndReopen(t *testing.T) {
	a, service := installedApp(t)
	ctx := t.Context()
	first, second := filepath.Join(t.TempDir(), "one.yaml"), filepath.Join(t.TempDir(), "two.yaml")
	source := []byte(`mode: direct
ipv6: false
unified-delay: true
log-level: error
tcp-concurrent: true
disable-keep-alive: true
find-process-mode: always
etag-support: false
keep-alive-idle: 34
keep-alive-interval: 9
geo-auto-update: true
geo-update-interval: 4
geodata-loader: standard
profile: {store-fake-ip: true}
rules: ['MATCH,DIRECT']
`)
	write(t, first, source)
	write(t, second, []byte("ipv6: false\nlog-level: info\nrules: ['MATCH,REJECT']\n"))
	testutil.NoError(t, addTestSubscription(ctx, a, "one", first))
	testutil.NoError(t, addTestSubscription(ctx, a, "two", second))
	wantDefaults := mihomo.DefaultGeneralSettings()
	assertInstanceSettings(t, a, wantDefaults)
	testutil.NoError(t, a.Apply(ctx, "one"))
	assertInstanceSettings(t, a, wantDefaults)
	for key, value := range map[string]string{
		"ipv6": "off", "unified-delay": "on", "log-level": "debug",
		"tcp-concurrent": "on", "disable-keep-alive": "on", "find-process-mode": "off", "etag-support": "off",
		"keep-alive-idle": "45", "keep-alive-interval": "15", "geo-auto-update": "on", "geo-update-interval": "8", "geodata-loader": "standard", "profile.store-fake-ip": "on", "bypass-china": "off",
	} {
		testutil.NoError(t, a.SetCoreSetting(ctx, key, value))
	}
	want := mihomo.GeneralSettings{
		IPv6: "off", UnifiedDelay: "on", LogLevel: "debug",
		TCPConcurrent: "on", DisableKeepAlive: "on", FindProcessMode: "off", ETagSupport: "off",
		KeepAliveIdle: "45", KeepAliveInterval: "15", GeoAutoUpdate: "on", GeoUpdateInterval: "8", GeodataLoader: "standard", StoreFakeIP: "on", BypassChina: "off",
	}
	assertInstanceSettings(t, a, want)
	otherInstance, _ := installedApp(t)
	assertInstanceSettings(t, otherInstance, wantDefaults)
	if !bytes.Equal(source, read(t, savedSourcePath(t, a, "one"))) {
		t.Fatal("editing settings changed the raw subscription")
	}
	overrides := []byte("{log-level: warning, tcp-concurrent: false, disable-keep-alive: false, find-process-mode: always, etag-support: true}\n")
	testutil.NoError(t, editProfileOverrides(t, a, "two", overrides))
	testutil.NoError(t, a.Apply(ctx, "two"))
	assertInstanceSettings(t, a, want)
	revision := []byte("ipv6: true\nunified-delay: false\nlog-level: info\nrules: ['MATCH,DIRECT']\n")
	write(t, second, revision)
	testutil.NoError(t, a.Refresh(ctx, "two"))
	assertInstanceSettings(t, a, want)
	if !bytes.Equal(revision, read(t, savedSourcePath(t, a, "two"))) {
		t.Fatal("refresh overwrote source fields with instance overrides")
	}
	reopened, err := New(a.Home, a.Name)
	testutil.NoError(t, err)
	reopened.Service, reopened.Validate = service, a.Validate
	snap, err := reopened.Snapshot(ctx)
	if err != nil || snap.CoreSettings != want {
		t.Fatalf("reopened settings = %+v, err = %v", snap.CoreSettings, err)
	}
	testutil.NoError(t, reopened.DeactivateProfile(ctx, testProfileID(t, reopened, "two")))
	assertInstanceSettings(t, reopened, want)
	testutil.NoError(t, reopened.SetMode(ctx, "global"))
	plan, err := reopened.PrepareRuntimeSettings(ctx, availableSettings(t))
	testutil.NoError(t, err)
	if _, err := reopened.ApplyRuntimeSettings(ctx, plan); err != nil {
		t.Fatal(err)
	}
	assertInstanceSettings(t, reopened, want)
	if len(service.actions) != 0 || service.active {
		t.Fatal("editing settings on a stopped service changed its state")
	}
}

func TestCoreSettingsChangeOnRunningServiceCommitsOnlyAfterReload(t *testing.T) {
	for _, reject := range []bool{false, true} {
		a, svc := runningApp(t)
		_, old, err := a.load()
		testutil.NoError(t, err)
		requests := 0
		a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
			code := http.StatusOK
			if r.Method == http.MethodPut && r.URL.Path == "/configs" {
				requests++
				if reject && requests == 1 {
					code = http.StatusBadRequest
				}
			}
			return &http.Response{StatusCode: code, Header: make(http.Header), Request: r, Body: io.NopCloser(strings.NewReader(`{"version":"v1.19.33"}`))}, nil
		})}
		err = a.SetCoreSetting(t.Context(), "ipv6", "off")
		m, current, loadErr := a.load()
		if loadErr != nil || !svc.active || len(svc.actions) != 0 {
			t.Fatal("reload should preserve the service process", loadErr)
		}
		if reject {
			if err == nil || current != old || m.CoreSettings != mihomo.DefaultGeneralSettings() || requests != 2 {
				t.Fatal("rejected reload failed to restore the old generation", err, requests)
			}
		} else if err != nil || current == old || m.CoreSettings.IPv6 != "off" || requests != 1 {
			t.Fatal("successful hot reload failed to commit the new generation", err, requests)
		}
	}
}

func TestCoreSettingPatchConfirmsLiveValue(t *testing.T) {
	a, svc := runningApp(t)
	for _, tc := range []struct {
		key, value string
		want       any
	}{
		{"log-level", "debug", "debug"},
		{"tcp-concurrent", "on", true}, {"tcp-concurrent", "off", false},
		{"find-process-mode", "always", "always"}, {"find-process-mode", "strict", "strict"},
	} {
		t.Run(tc.key+"-"+tc.value, func(t *testing.T) {
			var methods []string
			a.HTTP = &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path == "/version" {
					return proxyTestResponse(req, `{"version":"v1.19.33"}`), nil
				}
				if req.URL.Path != "/configs" {
					t.Fatalf("unexpected %s %s", req.Method, req.URL.Path)
				}
				methods = append(methods, req.Method)
				want := map[string]any{tc.key: tc.want}
				if req.Method == http.MethodPatch {
					var body map[string]any
					if err := json.NewDecoder(req.Body).Decode(&body); err != nil || !reflect.DeepEqual(want, body) {
						t.Fatalf("PATCH body = %v, want %v (%v)", body, want, err)
					}
				}
				raw, _ := json.Marshal(want)
				return proxyTestResponse(req, string(raw)), nil
			})}
			testutil.NoError(t, a.SetCoreSetting(t.Context(), tc.key, tc.value))
			if !slices.Equal(methods, []string{"PATCH", "GET"}) || len(svc.actions) != 0 {
				t.Fatalf("controller methods %v, service actions %v", methods, svc.actions)
			}
			m, _, err := a.load()
			testutil.NoError(t, err)
			switch tc.key {
			case "log-level":
				if m.CoreSettings.LogLevel != tc.value {
					t.Fatal(m.CoreSettings)
				}
			case "tcp-concurrent":
				if m.CoreSettings.TCPConcurrent != tc.value {
					t.Fatal(m.CoreSettings)
				}
			case "find-process-mode":
				if m.CoreSettings.FindProcessMode != tc.value {
					t.Fatal(m.CoreSettings)
				}
			}
		})
	}
}

func TestCoreSettingPatchFallbackAndRollback(t *testing.T) {
	for _, tc := range []struct {
		name     string
		code     int
		readback string
		success  bool
		methods  []string
	}{
		{"unsupported", 405, `{"log-level":"debug"}`, true, []string{"PATCH", "PUT", "GET"}},
		{"rejected", 400, "", false, []string{"PATCH", "PUT"}},
		{"ignored", 204, `{"log-level":"info"}`, false, []string{"PATCH", "GET", "PUT"}},
		{"unreported", 204, `{}`, false, []string{"PATCH", "GET", "PUT"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, svc := runningApp(t)
			_, old, err := a.load()
			testutil.NoError(t, err)
			var methods []string
			a.HTTP = &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path == "/version" {
					return proxyTestResponse(req, `{"version":"v1.19.33"}`), nil
				}
				methods = append(methods, req.Method)
				resp := proxyTestResponse(req, tc.readback)
				switch req.Method {
				case http.MethodPatch:
					resp.StatusCode = tc.code
				case http.MethodPut:
					_, current, err := a.load()
					if err != nil || (current != old) != tc.success {
						t.Fatalf("full reload used wrong generation %q (%v)", current, err)
					}
				}
				return resp, nil
			})}
			err = a.SetCoreSetting(t.Context(), "log-level", "debug")
			m, current, loadErr := a.load()
			if (err == nil) != tc.success || loadErr != nil || (current != old) != tc.success || (m.CoreSettings.LogLevel == "debug") != tc.success {
				t.Fatalf("publication: generation=%q, level=%q, errors=%v/%v", current, m.CoreSettings.LogLevel, err, loadErr)
			}
			if !slices.Equal(methods, tc.methods) || len(svc.actions) != 0 {
				t.Fatalf("controller methods %v, service actions %v", methods, svc.actions)
			}
			assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
		})
	}
}

func TestCoreSettingEditsDeployedConfigWithMissingProfileSource(t *testing.T) {
	a, _ := installedApp(t)
	source := fixtureFile(t, "source.yaml", []byte("keep-alive-idle: 30\nkeep-alive-interval: 10\nrules: ['MATCH,DIRECT']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "source", source))
	testutil.NoError(t, a.Apply(t.Context(), "source"))
	testutil.NoError(t, os.Remove(savedSourcePath(t, a, "source")))
	want := appliedConfigFields(t, a)
	want["disable-keep-alive"] = true
	testutil.NoError(t, a.SetCoreSetting(t.Context(), "disable-keep-alive", "on"))
	if !reflect.DeepEqual(appliedConfigFields(t, a), want) {
		t.Fatal("setting edit changed unrelated deployed configuration")
	}
	settings := mihomo.DefaultGeneralSettings()
	settings.DisableKeepAlive = "on"
	assertInstanceSettings(t, a, settings)
}

// Read the raw manifest so load's defaults cannot mask a missing write.
func assertInstanceSettings(t *testing.T, a *App, want mihomo.GeneralSettings) {
	t.Helper()
	var m manifest
	path := filepath.Join(a.Home, "installation", "current", "manifest.json")
	testutil.NoError(t, json.Unmarshal(read(t, path), &m))
	if m.CoreSettings != want {
		t.Fatalf("stored settings = %+v, want %+v", m.CoreSettings, want)
	}
	cfg := appliedConfigFields(t, a)
	for key, value := range map[string]string{"keep-alive-idle": want.KeepAliveIdle, "keep-alive-interval": want.KeepAliveInterval} {
		if fmt.Sprint(cfg[key]) != value {
			t.Fatalf("applied %s = %v, want %v", key, cfg[key], value)
		}
	}
	profile, _ := cfg["profile"].(map[string]any)
	if _, selected := profile["store-selected"]; selected || profile["store-fake-ip"] != (want.StoreFakeIP == "on") {
		t.Fatal("unexpected profile cache settings", profile)
	}
	if cfg["geodata-loader"] != want.GeodataLoader {
		t.Fatalf("effective loader = %v, want %s", cfg["geodata-loader"], want.GeodataLoader)
	}
	interval, _ := strconv.Atoi(want.GeoUpdateInterval)
	if cfg["geo-update-interval"] != interval {
		t.Fatalf("geo-update-interval = %v, want %d", cfg["geo-update-interval"], interval)
	}
	for key, selection := range map[string]string{
		"geo-auto-update": want.GeoAutoUpdate, "ipv6": want.IPv6, "unified-delay": want.UnifiedDelay, "log-level": want.LogLevel,
		"tcp-concurrent": want.TCPConcurrent, "disable-keep-alive": want.DisableKeepAlive, "find-process-mode": want.FindProcessMode, "etag-support": want.ETagSupport,
	} {
		if key == "ipv6" && m.TUN {
			selection = "on"
		}
		var value any = selection
		if key != "find-process-mode" && (selection == "on" || selection == "off") {
			value = selection == "on"
		}
		if cfg[key] != value {
			t.Fatalf("applied %s = %v, want %v", key, cfg[key], value)
		}
	}
}

func TestUnsetCoreSettingsUseDeployedGenerationUntilNextWrite(t *testing.T) {
	omitted := mihomo.DefaultGeneralSettings()
	omitted.LogLevel, omitted.BypassChina = "warning", "off"
	pinned := mihomo.GeneralSettings{
		IPv6: "off", UnifiedDelay: "on", LogLevel: "debug",
		TCPConcurrent: "on", DisableKeepAlive: "on", FindProcessMode: "always", ETagSupport: "off",
		KeepAliveIdle: "55", KeepAliveInterval: "18", GeoAutoUpdate: "on", GeoUpdateInterval: "48", GeodataLoader: "standard", StoreFakeIP: "on", BypassChina: "off",
	}
	applied := map[string]any{
		"ipv6": false, "unified-delay": true, "log-level": "debug",
		"tcp-concurrent": true, "disable-keep-alive": true, "find-process-mode": "always", "etag-support": false,
		"keep-alive-idle": 55, "keep-alive-interval": 18, "geo-auto-update": true, "geo-update-interval": 48, "geodata-loader": "standard", "profile": map[string]any{"store-selected": true, "store-fake-ip": true},
	}
	for _, tc := range []struct {
		name    string
		saved   map[string]string
		applied map[string]any
		want    mihomo.GeneralSettings
	}{
		{"omitted fields", nil, map[string]any{"log-level": "warning"}, omitted},
		{"applied loader alias and inactive schedule", nil, map[string]any{"log-level": "warning", "geodata-loader": "memc", "geo-auto-update": true, "geo-update-interval": 0}, omitted},
		{"profile selections", map[string]string{"ipv6": "inherit", "keep_alive_idle": "inherit", "find_process_mode": "inherit", "geodata_loader": "inherit"}, applied, pinned},
		{"core default timers", map[string]string{"keep_alive_idle": "default", "keep_alive_interval": "default"}, map[string]any{"log-level": "warning"}, omitted},
		{"nonpositive timers", nil, map[string]any{"log-level": "warning", "keep-alive-idle": -1, "keep-alive-interval": 0}, omitted},
		{"partly pinned", map[string]string{"log_level": "debug"}, applied, pinned},
		{"three saved fields", map[string]string{"ipv6": "off", "unified_delay": "on", "log_level": "debug"}, applied, pinned},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := installedApp(t)
			addFixtureProfile(t, a, "source")
			_, current, err := a.load()
			testutil.NoError(t, err)
			dir := filepath.Join(a.Home, "installation", current)
			manifestPath := filepath.Join(dir, "manifest.json")
			cfg := appliedConfigFields(t, a)
			for _, key := range []string{"ipv6", "unified-delay", "log-level", "tcp-concurrent", "disable-keep-alive", "find-process-mode", "etag-support", "keep-alive-idle", "keep-alive-interval", "geo-auto-update", "geo-update-interval", "geodata-loader", "profile"} {
				delete(cfg, key)
				if value, ok := tc.applied[key]; ok {
					cfg[key] = value
				}
			}
			cfg["mode"] = "direct"
			cfgBytes, err := yaml.Marshal(cfg)
			testutil.NoError(t, err)
			write(t, filepath.Join(dir, "config.yaml"), cfgBytes)
			var disk map[string]any
			testutil.NoError(t, json.Unmarshal(read(t, manifestPath), &disk))
			delete(disk, "mode")
			disk["config_sha256"] = digest(cfgBytes)
			if tc.saved == nil {
				delete(disk, "core_settings")
			} else {
				disk["core_settings"] = tc.saved
			}
			rawManifest, err := json.Marshal(disk)
			testutil.NoError(t, err)
			write(t, manifestPath, rawManifest)
			snap, err := a.Snapshot(t.Context())
			if err != nil || snap.CoreSettings != tc.want || snap.Mode.Desired != "direct" {
				t.Fatalf("resolved settings = %+v, want %+v, err = %v", snap.CoreSettings, tc.want, err)
			}
			if _, target, err := a.load(); err != nil || target != current || !bytes.Equal(rawManifest, read(t, manifestPath)) {
				t.Fatal("reading settings changed the generation", err)
			}
			testutil.NoError(t, a.Apply(t.Context(), "source"))
			assertInstanceSettings(t, a, tc.want)
			if mode := appliedConfigFields(t, a)["mode"]; mode != "direct" {
				t.Fatalf("switch lost the deployed mode: %v", mode)
			}
		})
	}
}

func TestCoreSettingsValidationAndNoopPreserveGeneration(t *testing.T) {
	a, _ := installedApp(t)
	_, old, err := a.load()
	testutil.NoError(t, err)
	for key, value := range map[string]string{
		"log-level": "verbose", "ipv6": "auto", "allow-lan": "on", "unified-delay": "invalid",
		"tcp-concurrent": "true", "disable-keep-alive": "auto", "find-process-mode": "on", "etag-support": "true",
		"keep-alive-idle": "0", "keep-alive-interval": "-2", "geo-update-interval": "999999999999999999", "geo-auto-update": "auto", "geodata-loader": "fast", "profile.store-fake-ip": "yes",
	} {
		if err := a.SetCoreSetting(t.Context(), key, value); err == nil {
			t.Fatalf("accepted %s=%s", key, value)
		}
	}
	for _, key := range []string{"ipv6", "unified-delay", "log-level", "tcp-concurrent", "disable-keep-alive", "find-process-mode", "etag-support", "keep-alive-idle", "keep-alive-interval", "geodata-loader"} {
		for _, value := range []string{"", "inherit", "default"} {
			if err := a.SetCoreSetting(t.Context(), key, value); err == nil {
				t.Fatalf("accepted %s=%q", key, value)
			}
		}
	}
	a.Validate = func(context.Context, string, string, string) error { return errors.New("core rejected settings") }
	if err := a.SetCoreSetting(t.Context(), "unified-delay", "on"); err == nil {
		t.Fatal("published a setting after the core rejected the configuration")
	}
	if err := a.SetCoreSetting(t.Context(), "log-level", "info"); err != nil {
		t.Fatal("unchanged settings should succeed without validation", err)
	}
	if _, current, err := a.load(); current != old || err != nil {
		t.Fatal("invalid and unchanged edits should leave the original generation intact", err)
	}
}

func TestTUNTemporarilyOverridesSavedIPv6(t *testing.T) {
	a, svc := installedApp(t)
	attachTUN(t, a, svc)
	testutil.NoError(t, a.SetTUN(t.Context(), true))
	testutil.NoError(t, a.SetCoreSetting(t.Context(), "ipv6", "off"))
	if cfg := appliedConfigFields(t, a); cfg["ipv6"] != true {
		t.Fatal("active TUN lost required IPv6")
	}
	testutil.NoError(t, a.SetTUN(t.Context(), false))
	if cfg := appliedConfigFields(t, a); cfg["ipv6"] != false {
		t.Fatal("saved IPv6 preference lost when TUN turned off")
	}
}

func TestTUNCanBeDisabledWithoutPinnedInputs(t *testing.T) {
	for _, missing := range []string{"source", "recipe"} {
		t.Run(missing, func(t *testing.T) {
			a, svc := installedApp(t)
			attachTUN(t, a, svc)
			applyFixtureProfile(t, a, "profile")
			testutil.NoError(t, a.SetCoreSetting(t.Context(), "ipv6", "off"))
			if missing == "source" {
				testutil.NoError(t, os.Remove(savedSourcePath(t, a, "profile")))
			} else {
				m, current, err := a.load()
				testutil.NoError(t, err)
				m.Build = nil
				raw, err := json.Marshal(m)
				testutil.NoError(t, err)
				write(t, filepath.Join(a.Home, "installation", current, "manifest.json"), raw)
			}
			if err := a.SetTUN(t.Context(), true); err != nil {
				t.Fatal("enable from deployed config", err)
			}
			if err := a.SetTUN(t.Context(), false); err != nil {
				t.Fatal("disable from deployed config", err)
			}
			m, _, err := a.load()
			if err != nil || m.TUN || m.CoreSettings.IPv6 != "off" || appliedConfigFields(t, a)["ipv6"] != false {
				t.Fatal("failed to restore saved IPv6 when disabling TUN without pinned inputs", err)
			}
		})
	}
}

func TestGeoScheduleTracksRunningProcessAndRevertedEdits(t *testing.T) {
	a, svc := installedApp(t)
	manager := &profileLifecycleService{Services: svc, status: service.Status{Active: true, State: "active", PID: 1711, StartTimestampMonotonic: 100}}
	a.Service = manager
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Request: r, Body: io.NopCloser(strings.NewReader(`{"version":"v1.19.33","mode":"rule"}`))}, nil
	})}
	check := func(key, value string, pending bool) {
		t.Helper()
		if key != "" {
			testutil.NoError(t, a.SetCoreSetting(t.Context(), key, value))
		}
		snap, err := a.Snapshot(t.Context())
		if err != nil || snap.GeoRestartPending != pending {
			t.Fatalf("%s=%s pending=%t, want %t: %v", key, value, snap.GeoRestartPending, pending, err)
		}
	}
	check("geo-update-interval", "3", false)
	check("geo-auto-update", "on", true)
	check("geo-update-interval", "4", true)
	check("geo-auto-update", "off", false)
	check("geo-auto-update", "on", true)
	manager.status.StartTimestampMonotonic++
	check("", "", false)
	check("geo-update-interval", "6", true)
	check("geo-update-interval", "4", false)
	check("geo-auto-update", "off", true)
	manager.status.Active, manager.status.State = false, "inactive"
	check("", "", false)
}
