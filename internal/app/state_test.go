package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestRuntimeIntentSurvivesNewControllerAndShowsDrift(t *testing.T) {
	a, s := installedApp(t)
	testutil.NoError(t, a.Control(t.Context(), "start"))
	reopened, err := New(a.Home, a.Name)
	testutil.NoError(t, err)
	reopened.Service, reopened.HTTP = s, a.HTTP
	reopened.controlClient = fixtureControlClient(reopened)
	snap, err := reopened.Snapshot(t.Context())
	if err != nil || !snap.Desired.Known || !snap.Desired.Running || snap.Operation.State != "complete" || !snap.Service.Active {
		t.Fatalf("reopen: %+v %v", snap, err)
	}
	if len(s.actions) != 1 {
		t.Fatalf("observation changed lifecycle: %v", s.actions)
	}
	s.active = false // an actual runtime failure, not another controller's intent
	snap, err = reopened.Snapshot(t.Context())
	if err != nil || snap.Drift == "" || !snap.Desired.Running {
		t.Fatalf("drift hidden: %+v %v", snap, err)
	}
	if len(s.actions) != 1 {
		t.Fatal("observation implicitly restarted a service")
	}
	testutil.NoError(t, reopened.Control(t.Context(), "stop"))
	snap, err = reopened.Snapshot(t.Context())
	if err != nil || snap.Desired.Running || snap.Drift != "" || snap.Operation.State != "complete" {
		t.Fatalf("stop: %+v %v", snap, err)
	}
	info, err := os.Stat(filepath.Join(a.Home, "runtime-state.json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("private state permissions: %v %v", info, err)
	}
}

func TestStopSupersedesInterruptedApplyRecovery(t *testing.T) {
	a, s := installedApp(t)
	testutil.NoError(t, a.Control(t.Context(), "start"))
	m, old, err := a.load()
	testutil.NoError(t, err)
	_, cfg, _ := a.paths()
	next, err := a.writeGeneration(filepath.Join(a.Home, "installation"), m, read(t, cfg))
	testutil.NoError(t, err)
	raw, _ := json.Marshal(pending{Old: old, New: next, Active: true})
	testutil.NoError(t, store.Replace(filepath.Join(a.Home, "apply-pending.json"), raw, nil, 0600))
	testutil.NoError(t, store.Switch(filepath.Join(a.Home, "installation", "current"), next, old))
	s.actions = nil
	testutil.NoError(t, a.Control(t.Context(), "stop"))
	if s.active || len(s.actions) != 1 || s.actions[0] != "stop" {
		t.Fatalf("recovery resurrected the service: %v", s.actions)
	}
	_, target, err := a.load()
	if err != nil || target != old {
		t.Fatalf("configuration not recovered: %s %v", target, err)
	}
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
}

type preferenceService struct {
	*fakeService
	enabled                  bool
	persistentErr, enableErr error
}

func (s *preferenceService) CheckPersistent(context.Context) error { return s.persistentErr }
func (s *preferenceService) Inspect(ctx context.Context) (service.Status, error) {
	out, err := s.fakeService.Inspect(ctx)
	out.Enabled = s.enabled
	return out, err
}
func (s *preferenceService) SetEnabled(_ context.Context, enabled bool) error {
	if s.enableErr != nil {
		return s.enableErr
	}
	s.enabled = enabled
	return nil
}

func TestAutostartIsDurableIndependentOfCurrentProcess(t *testing.T) {
	a, s := installedApp(t)
	svc := &preferenceService{fakeService: s}
	a.Service = svc
	testutil.NoError(t, a.SetAutostart(t.Context(), true))
	snap, err := a.Snapshot(t.Context())
	if err != nil || !snap.Desired.Autostart || snap.Desired.Running || !snap.Service.Enabled || s.active || len(s.actions) != 0 {
		t.Fatalf("enable changed process: %+v %v", snap, err)
	}
	svc.enableErr = errors.New("authorization denied")
	if err := a.SetAutostart(t.Context(), false); err == nil {
		t.Fatal("denied disable succeeded")
	}
	snap, err = a.Snapshot(t.Context())
	if err != nil || snap.Desired.Autostart || !snap.Service.Enabled || snap.Drift == "" || snap.Operation.State != "failed" {
		t.Fatalf("failed preference hidden: %+v %v", snap, err)
	}
}

func TestManualControlDoesNotRequireLinger(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		a, s := installedApp(t)
		svc := &preferenceService{fakeService: s, enabled: enabled, persistentErr: errors.New("linger not confirmed")}
		a.Service = svc
		for i, action := range []string{"start", "restart", "stop"} {
			if err := a.Control(t.Context(), action); err != nil {
				t.Fatalf("%s with autostart=%v: %v", action, enabled, err)
			}
			if len(s.actions) != i+1 || s.actions[i] != action {
				t.Fatalf("unexpected service actions: %v", s.actions)
			}
			snap, err := a.Snapshot(t.Context())
			running := action != "stop"
			if err != nil || !snap.Desired.Known || snap.Desired.Running != running || snap.Service.Active != running ||
				snap.Desired.Autostart != enabled || snap.Service.Enabled != enabled || snap.Operation.State != "complete" {
				t.Fatalf("%s with autostart=%v: intent=%+v service=%+v err=%v", action, enabled, snap.Desired, snap.Service, err)
			}
		}
	}
}

type manualStartService struct {
	*upgradeStartLimitService
}

func (s manualStartService) Inspect(ctx context.Context) (service.Status, error) {
	if s.blocked {
		if len(s.actions) == 0 {
			return service.Status{State: "failed", Result: "signal", Restarts: 6}, ctx.Err()
		}
		return service.Status{State: "failed", Result: "start-limit-hit"}, ctx.Err()
	}
	return s.fakeService.Inspect(ctx)
}

func TestManualStartClearsOnlyOwnedLaunchCounters(t *testing.T) {
	a, fake := installedApp(t)
	bin, config, data := a.paths()
	s := manualStartService{&upgradeStartLimitService{fakeService: fake, bin: bin, blocked: true}}
	a.Service = s
	for _, step := range []struct {
		action        string
		calls, resets int
	}{
		{"start", 1, 2}, // Failed after repeated crashes, then ready.
		{"start", 2, 2}, // Already running.
		{"restart", 3, 3},
		{"stop", 4, 3},
		{"start", 5, 4},
	} {
		testutil.NoError(t, a.Control(t.Context(), step.action))
		if len(s.actions) != step.calls || s.resets != step.resets || s.resetArgs != [3]string{bin, config, data} {
			t.Fatalf("%s: actions=%v resets=%d args=%v", step.action, s.actions, s.resets, s.resetArgs)
		}
	}
}

func TestManualStartDoesNotLoopOrResetUnrelatedFailures(t *testing.T) {
	for _, scenario := range []string{"preflight", "ordinary failure", "reset failed", "still limited"} {
		t.Run(scenario, func(t *testing.T) {
			a, fake := installedApp(t)
			bin, _, _ := a.paths()
			s := manualStartService{&upgradeStartLimitService{fakeService: fake, bin: bin}}
			a.Service = s
			wantCalls, wantResets := 0, 0
			switch scenario {
			case "preflight":
				s.blocked = true
				a.Validate = func(context.Context, string, string, string) error { return errors.New("invalid config") }
			case "ordinary failure":
				s.actionHook = func(context.Context, string) error { return errors.New("start failed") }
				wantCalls = 1
			case "reset failed":
				s.blocked, s.resetErr = true, errors.New("reset refused")
				wantCalls, wantResets = 0, 1
			case "still limited":
				s.actionHook = func(context.Context, string) error {
					s.blocked = true
					return errors.New("start rejected")
				}
				wantCalls, wantResets = 2, 1
			}
			err := a.Control(t.Context(), "start")
			if err == nil || len(s.actions) != wantCalls || s.resets != wantResets || s.resetErr != nil && !errors.Is(err, s.resetErr) {
				t.Fatalf("unexpected recovery: actions=%v resets=%d error=%v", s.actions, s.resets, err)
			}
		})
	}
}

func TestStartRevalidatesConfigurationBeforeChangingIntent(t *testing.T) {
	a, s := installedApp(t)
	a.Validate = func(context.Context, string, string, string) error { return errors.New("configuration invalid") }
	if err := a.Control(t.Context(), "start"); err == nil {
		t.Fatal("invalid config started")
	}
	if len(s.actions) != 0 {
		t.Fatalf("unexpected action: %v", s.actions)
	}
	assertMissing(t, filepath.Join(a.Home, "runtime-state.json"))
}

func TestUnsupportedLocalPreflightNeverExecutesBinary(t *testing.T) {
	a, _ := testApp(t)
	a.Service = nil
	a.PlatformError = errors.New("unprivileged Linux service required")
	a.Version = func(context.Context, string) (string, error) { t.Fatal("unauthorized binary executed"); return "", nil }
	plan, err := a.PrepareInstall(t.Context(), release.Info{}, "/some/local/binary", false)
	if err != nil || plan.BlockedReason == "" {
		t.Fatalf("missing platform block: %+v %v", plan, err)
	}
}

func TestStopStillStopsOwnedServiceWhenRecoveryOrConfigIsBroken(t *testing.T) {
	for _, broken := range []string{"journal", "config", "runtime-state"} {
		t.Run(broken, func(t *testing.T) {
			a, s := installedApp(t)
			testutil.NoError(t, a.Control(t.Context(), "start"))
			switch broken {
			case "journal":
				write(t, filepath.Join(a.Home, "apply-pending.json"), []byte("invalid journal"))
			case "config":
				_, config, _ := a.paths()
				write(t, config, []byte("user modified config"))
			case "runtime-state":
				write(t, filepath.Join(a.Home, "runtime-state.json"), []byte("invalid runtime intent"))
			}
			s.actions = nil
			if err := a.Control(t.Context(), "stop"); err == nil {
				t.Fatal("lost corruption diagnostic")
			}
			if s.active || len(s.actions) != 1 || s.actions[0] != "stop" {
				t.Fatalf("damaged state prevented stop: active=%v actions=%v", s.active, s.actions)
			}
		})
	}
}

func TestStopMarkerSurvivesDamagedStateAndLaterRecovery(t *testing.T) {
	for _, broken := range []string{"config", "runtime-state"} {
		t.Run(broken, func(t *testing.T) {
			a, s := installedApp(t)
			testutil.NoError(t, a.Control(t.Context(), "start"))
			m, old, err := a.load()
			testutil.NoError(t, err)
			_, config, _ := a.paths()
			originalConfig := read(t, config)
			runtimePath := filepath.Join(a.Home, "runtime-state.json")
			originalState := read(t, runtimePath)
			next, err := a.writeGeneration(filepath.Join(a.Home, "installation"), m, originalConfig)
			testutil.NoError(t, err)
			raw, _ := json.Marshal(pending{Old: old, New: next, Active: true})
			write(t, filepath.Join(a.Home, "apply-pending.json"), raw)
			testutil.NoError(t, store.Switch(filepath.Join(a.Home, "installation", "current"), next, old))
			if broken == "config" {
				write(t, config, []byte("damaged"))
			} else {
				write(t, runtimePath, []byte("damaged"))
			}
			s.actions = nil
			if err := a.Control(t.Context(), "stop"); err == nil {
				t.Fatal("missing damaged-state error")
			}
			if broken == "config" {
				write(t, config, originalConfig)
			} else {
				write(t, runtimePath, originalState)
			}
			snapshot, err := a.Snapshot(t.Context())
			if err != nil || s.active || snapshot.Desired.Running || len(s.actions) != 1 || s.actions[0] != "stop" {
				t.Fatalf("repair revived explicitly stopped core: %+v %v actions=%v", snapshot, err, s.actions)
			}
			assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
			testutil.NoError(t, a.Control(t.Context(), "start"))
			assertMissing(t, filepath.Join(a.Home, "stop-intent.json"))
			snapshot, err = a.Snapshot(t.Context())
			if err != nil || !snapshot.Desired.Running || !s.active {
				t.Fatalf("explicit start did not supersede stop: %+v %v", snapshot, err)
			}
		})
	}
}

func TestStartWaitsForProxyListenerAfterAPIBecomesReady(t *testing.T) {
	a, s := installedApp(t)
	attempts := 0
	a.ProbeProxy = func(context.Context, int) error {
		attempts++
		if attempts == 1 {
			return errors.New("listener still starting")
		}
		return nil
	}
	testutil.NoError(t, a.Control(t.Context(), "start"))
	if attempts < 2 || !s.active {
		t.Fatal("API availability was mistaken for proxy readiness")
	}
}

func TestAutostartRechecksLingerBeforeSavingIntent(t *testing.T) {
	a, s := installedApp(t)
	svc := &preferenceService{fakeService: s, persistentErr: errors.New("linger not confirmed")}
	a.Service = svc
	if err := a.SetAutostart(t.Context(), true); !errors.Is(err, svc.persistentErr) || svc.enabled {
		t.Fatalf("enabled without persistence: %v", err)
	}
	assertMissing(t, filepath.Join(a.Home, "runtime-state.json"))
	svc.enabled = true
	if err := a.SetAutostart(t.Context(), false); err != nil || svc.enabled {
		t.Fatalf("disable should not require linger: %v", err)
	}
}
