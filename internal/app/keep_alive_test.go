package app

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestKeepAliveChangeWithMixedPortDisabled(t *testing.T) {
	for _, name := range []string{"no proxy listeners", "HTTP", "SOCKS", "redir", "TProxy"} {
		t.Run(name, func(t *testing.T) {
			a, svc := installedApp(t)
			settings := availableSettings(t)
			port := settings.MixedPort
			settings.MixedPort = 0
			switch name {
			case "HTTP":
				settings.HTTPPort = port
			case "SOCKS":
				settings.SOCKSPort = port
			case "redir":
				settings.RedirPort = port
			case "TProxy":
				settings.TProxyPort = port
			}
			plan, err := a.PrepareRuntimeSettings(t.Context(), settings)
			testutil.NoError(t, err)
			applyFixtureSettings(t, t.Context(), a, plan)
			svc.active = true
			reloads := 0
			onProfileReload(t, a, func() int {
				reloads++
				return http.StatusNoContent
			})
			testutil.NoError(t, a.SetCoreSetting(t.Context(), "keep-alive-idle", "90"))
			if name == "HTTP" || name == "SOCKS" {
				if !slices.Equal(svc.actions, []string{"restart"}) || reloads != 0 {
					t.Fatalf("actions=%v reloads=%d", svc.actions, reloads)
				}
			} else if len(svc.actions) != 0 || reloads != 1 {
				t.Fatalf("actions=%v reloads=%d", svc.actions, reloads)
			}
		})
	}
}

func TestKeepAliveRestartsOnlyForEffectiveListenerChanges(t *testing.T) {
	a, svc := runningApp(t)
	for _, tc := range []struct {
		key, value string
		restart    bool
	}{
		{"keep-alive-idle", "15", false}, // Equivalent to Go's default.
		{"keep-alive-idle", "90", true},
		{"keep-alive-interval", "6", true},
		{"disable-keep-alive", "on", true},
		{"keep-alive-idle", "11", false},
		{"keep-alive-interval", "4", false},
		{"disable-keep-alive", "off", true},
	} {
		svc.actions = nil
		testutil.NoError(t, a.SetCoreSetting(t.Context(), tc.key, tc.value))
		var want []string
		if tc.restart {
			want = []string{"restart"}
		}
		if !slices.Equal(svc.actions, want) || !svc.active {
			t.Fatalf("%s=%s: actions %v, want %v; active=%t", tc.key, tc.value, svc.actions, want, svc.active)
		}
	}
}

func TestKeepAliveRestartFailureRestoresPreviousListenerPolicy(t *testing.T) {
	a, svc := installedApp(t)
	_, previous, err := a.load()
	testutil.NoError(t, err)
	svc.active = true
	rejected := errors.New("failed to restart the candidate")
	svc.actionHook = func(_ context.Context, action string) error {
		m, target, err := a.load()
		testutil.NoError(t, err)
		if action != "restart" {
			t.Fatalf("unexpected recovery action %s", action)
		}
		if len(svc.actions) == 1 && target != previous && m.CoreSettings.KeepAliveIdle == "90" {
			return rejected
		}
		if len(svc.actions) != 2 || target != previous || m.CoreSettings.KeepAliveIdle != "15" {
			t.Fatalf("restart used wrong generation: %v, idle=%s", svc.actions, m.CoreSettings.KeepAliveIdle)
		}
		return nil
	}
	proposal := requireKeepAliveReview(t, a, "keep-alive-idle", "90")
	if _, err := a.SaveCoreSettings(t.Context(), proposal.edit, proposal.confirmation); !errors.Is(err, rejected) {
		t.Fatalf("change returned %v, want original restart error", err)
	}
	if !svc.active || len(svc.actions) != 2 {
		t.Fatalf("previous listener was not restarted: actions=%v, active=%t", svc.actions, svc.active)
	}
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
}

type reviewedCoreEdit struct {
	edit         CoreSettingsEdit
	confirmation *CoreRestartConfirmation
}

func keepAliveEdit(t *testing.T, a *App, key, value string) CoreSettingsEdit {
	t.Helper()
	m, generation, err := a.load()
	testutil.NoError(t, err)
	next, err := m.CoreSettings.With(key, value)
	testutil.NoError(t, err)
	k := next.KeepAlive()
	return CoreSettingsEdit{Generation: generation, KeepAlive: &k}
}

func requireKeepAliveReview(t *testing.T, a *App, key, value string) reviewedCoreEdit {
	t.Helper()
	edit := keepAliveEdit(t, a, key, value)
	confirmation, err := a.SaveCoreSettings(t.Context(), edit, nil)
	if err != nil || confirmation == nil {
		t.Fatalf("%s=%s: expected restart confirmation, got %v", key, value, err)
	}
	return reviewedCoreEdit{edit, confirmation}
}

func requireStaleKeepAliveReview(t *testing.T, a *App, proposal reviewedCoreEdit) {
	t.Helper()
	_, err := a.SaveCoreSettings(t.Context(), proposal.edit, proposal.confirmation)
	if issue, ok := errors.AsType[*diag.Error](err); !ok || issue.Code != "diagnostic.settings.coreEditChanged" {
		t.Fatalf("expected stale confirmation, got %v", err)
	}
}

func TestKeepAliveSaveOnlyAsksBeforeRestart(t *testing.T) {
	a, svc := installedApp(t)
	save := func(key, value string) {
		t.Helper()
		if proposal, err := a.SaveCoreSettings(t.Context(), keepAliveEdit(t, a, key, value), nil); err != nil || proposal != nil {
			t.Fatalf("%s=%s: expected immediate save, got proposal=%v error=%v", key, value, proposal != nil, err)
		}
	}
	save("keep-alive-interval", "60") // Stopped core.
	svc.active = true
	save("keep-alive-idle", "15") // Effective listener default.
	save("keep-alive-idle", "15") // No change.
	m, old, err := a.load()
	if err != nil || m.CoreSettings.KeepAliveInterval != "60" || m.CoreSettings.KeepAliveIdle != "15" {
		t.Fatalf("safe edits were not saved: %v", err)
	}
	dir := filepath.Join(a.Home, "installation", "generations")
	before, err := os.ReadDir(dir)
	testutil.NoError(t, err)
	proposal := requireKeepAliveReview(t, a, "disable-keep-alive", "on")
	after, err := os.ReadDir(dir)
	if err != nil || len(after) != len(before) {
		t.Fatalf("preview staged a generation: %v", err)
	}
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
	if _, target, err := a.load(); err != nil || target != old || len(svc.actions) > 0 {
		t.Fatalf("preview changed live generation or restarted: actions=%v error=%v", svc.actions, err)
	}
	if _, err := a.SaveCoreSettings(t.Context(), proposal.edit, proposal.confirmation); err != nil {
		t.Fatal(err)
	}
	requireStaleKeepAliveReview(t, a, proposal)
	save("keep-alive-idle", "90") // Disabled keepalive ignores listener timing.
	m, _, err = a.load()
	if err != nil || m.CoreSettings.DisableKeepAlive != "on" || m.CoreSettings.KeepAliveIdle != "15" || !slices.Equal(svc.actions, []string{"restart"}) {
		t.Fatalf("confirmed edit or subsequent safe save failed: actions=%v err=%v", svc.actions, err)
	}
}

func TestKeepAliveConfirmationRejectsChangedReview(t *testing.T) {
	for _, name := range []string{"setting", "value", "missing setting", "generation", "reinstalled", "PID", "reused PID", "stopped", "zero"} {
		t.Run(name, func(t *testing.T) {
			a, svc := runningApp(t)
			status := service.Status{Active: true, State: "active", PID: 55, StartTimestampMonotonic: 100}
			a.Service = monitorService{Services: svc, inspect: func(ctx context.Context) (service.Status, error) { return status, ctx.Err() }}
			proposal := requireKeepAliveReview(t, a, "keep-alive-idle", "90")
			switch name {
			case "setting":
				proposal.edit.KeepAlive.Interval = "90"
			case "value":
				proposal.edit.KeepAlive.Idle = "120"
			case "missing setting":
				proposal.edit.KeepAlive = nil
			case "generation":
				testutil.NoError(t, a.SetCoreSetting(t.Context(), "profile.store-fake-ip", "on"))
			case "reinstalled":
				a.Service = svc
				svc.active = false
				testutil.NoError(t, a.RemoveCore(t.Context()))
				testutil.NoError(t, installTestCore(t.Context(), a, ""))
				svc.active = true
				a.Service = monitorService{Services: svc, inspect: func(ctx context.Context) (service.Status, error) { return status, ctx.Err() }}
			case "PID":
				status.PID++
			case "reused PID":
				status.StartTimestampMonotonic++
			case "stopped":
				status = service.Status{State: "inactive"}
			case "zero":
				proposal.confirmation = &CoreRestartConfirmation{}
			}
			_, old, err := a.load()
			testutil.NoError(t, err)
			requireStaleKeepAliveReview(t, a, proposal)
			if _, actual, err := a.load(); err != nil || actual != old || len(svc.actions) != 0 {
				t.Fatalf("stale review changed generation or service: actions=%v error=%v", svc.actions, err)
			}
		})
	}
}

func TestKeepAliveReviewIncludesGeoRestart(t *testing.T) {
	a, svc := installedApp(t)
	settings := availableSettings(t)
	settings.MixedPort = 0
	plan, err := a.PrepareRuntimeSettings(t.Context(), settings)
	testutil.NoError(t, err)
	applyFixtureSettings(t, t.Context(), a, plan)
	svc.active = true
	_, _, data := a.paths()
	live := filepath.Join(data, "GeoSite.dat")
	original := geotest.GeoSite()
	write(t, live, original)
	updated := bytes.ReplaceAll(original, []byte("example.com"), []byte("example.org"))
	validated := updated
	a.Validate = func(ctx context.Context, _, _, dir string) error {
		return os.WriteFile(filepath.Join(dir, "GeoSite.dat"), validated, 0600)
	}
	// Without managed listeners, changing a timer only needs a restart for the GEO change.
	proposal := requireKeepAliveReview(t, a, "keep-alive-idle", "30")
	validated = bytes.ReplaceAll(original, []byte("example.com"), []byte("example.net"))
	requireStaleKeepAliveReview(t, a, proposal)
	validated = original // The same edit now only needs a reload.
	requireStaleKeepAliveReview(t, a, proposal)
	if !bytes.Equal(read(t, live), original) || len(svc.actions) != 0 {
		t.Fatal("preview or stale review touched the live files or service")
	}
	validated = updated
	if _, err := a.SaveCoreSettings(t.Context(), proposal.edit, proposal.confirmation); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read(t, live), updated) || !slices.Equal(svc.actions, []string{"stop", "restart"}) {
		t.Fatalf("GEO changes did not follow the confirmed restart transaction: %v", svc.actions)
	}
}
