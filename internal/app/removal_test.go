package app

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

type removalService struct {
	*fakeService
	status     service.Status
	removeHook func()
}

func (s removalService) Inspect(ctx context.Context) (service.Status, error) {
	return s.status, ctx.Err()
}
func (s removalService) RemoveRegistered(ctx context.Context, bin, config, data string, registered service.Registration) error {
	if err := s.fakeService.RemoveRegistered(ctx, bin, config, data, registered); err != nil {
		return err
	}
	if s.removeHook != nil {
		s.removeHook()
	}
	return nil
}

func removalRecord(t *testing.T, a *App) {
	t.Helper()
	m, _, err := a.load()
	testutil.NoError(t, err)
	if _, err := a.saveRuntimeRecord(runtimeRecord{Installation: m.ID, Service: a.Name, Desired: DesiredState{Known: true}, Operation: OperationState{Action: "stop", State: "complete"}}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestRemoveInstalledCoreRequiresObservedInstallation(t *testing.T) {
	a, svc := installedApp(t)
	ctx := t.Context()
	old, err := a.Snapshot(ctx)
	testutil.NoError(t, err)
	if old.ServiceName != a.Name || old.ServiceName == "" {
		t.Fatal("uninstall confirmation missing the installed service name")
	}
	raw, err := json.Marshal(old)
	if err != nil || strings.Contains(string(raw), `"ServiceName"`) {
		t.Fatal("service name changed status JSON", err)
	}
	testutil.NoError(t, a.RemoveCore(ctx))
	testutil.NoError(t, installTestCore(ctx, a, ""))
	current, err := a.Snapshot(ctx)
	testutil.NoError(t, err)
	for _, observed := range []RuntimeSettings{{}, old.RuntimeSettings} {
		err := a.RemoveInstalledCore(ctx, observed)
		if issue, ok := errors.AsType[*diag.Error](err); !ok || issue.Code != "diagnostic.removal.installationChanged" {
			t.Fatalf("expected a changed-installation diagnostic, got %v", err)
		}
		if svc.removes != 1 {
			t.Fatal("uninstall removed the replacement registration")
		}
		if m, _, err := a.load(); err != nil || m.ID != current.RuntimeSettings.installationID {
			t.Fatal("uninstall changed the replacement installation", err)
		}
	}
	svc.active = true
	testutil.NoError(t, a.RemoveInstalledCore(ctx, current.RuntimeSettings))
	if svc.removes != 2 || svc.active || len(svc.actions) != 1 || svc.actions[0] != "stop" {
		t.Fatal("uninstall did not stop and remove the confirmed installation")
	}
	assertMissing(t, filepath.Join(a.Home, "installation"))
}

func TestRemoveCorePreservesProfilesSourcesAndPreferences(t *testing.T) {
	a, s := installedApp(t)
	addFixtureProfile(t, a, "saved")
	source := fixtureFile(t, "subscription.yaml", []byte("mode: rule\nproxies: []\nproxy-groups: []\nrules: ['MATCH,DIRECT']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "subscription", source))
	removalRecord(t, a)
	write(t, filepath.Join(a.SettingsDir, "settings.json"), []byte(`{"Network":{"method":"direct"}}`))
	profilePath := savedSourcePath(t, a, "saved")
	profile := read(t, profilePath)
	metadataPath := filepath.Join(a.Home, "profiles.json")
	metadata := read(t, metadataPath)
	subscriptionPath := savedSourcePath(t, a, "subscription")
	subscription := read(t, subscriptionPath)
	testutil.NoError(t, a.RemoveCore(t.Context()))
	assertMissing(t, filepath.Join(a.Home, "installation"))
	assertMissing(t, filepath.Join(a.Home, "runtime-state.json"))
	if s.removes != 1 || len(s.actions) != 0 {
		t.Fatal("uninstall changed lifecycle or failed to remove the owned unit")
	}
	if string(read(t, profilePath)) != string(profile) {
		t.Fatal("profile was changed")
	}
	if string(read(t, metadataPath)) != string(metadata) || string(read(t, subscriptionPath)) != string(subscription) {
		t.Fatal("subscription source was changed")
	}
	if _, err := os.Stat(filepath.Join(a.SettingsDir, "settings.json")); err != nil {
		t.Fatal("user preferences were removed", err)
	}
}

func TestRemoveCoreStopsAndDisablesOwnedService(t *testing.T) {
	for _, fail := range []string{"", "stop", "disable", "foreign"} {
		t.Run(fail, func(t *testing.T) {
			a, s := installedApp(t)
			s.active = true
			svc := &preferenceService{fakeService: s, enabled: true}
			a.Service = svc
			failure := errors.New("service rejected operation")
			switch fail {
			case "stop":
				s.actionHook = func(context.Context, string) error { return failure }
			case "disable":
				svc.enableErr = failure
			case "foreign":
				s.verifyErr = failure
			}
			err := a.RemoveCore(t.Context())
			if fail == "" {
				testutil.NoError(t, err)
				if svc.enabled || s.active || s.removes != 1 {
					t.Fatal("service still registered or enabled")
				}
				for _, name := range []string{"installation", "runtime-state.json", "stop-intent.json", removalJournalName} {
					assertMissing(t, filepath.Join(a.Home, name))
				}
				return
			}
			if !errors.Is(err, failure) || !svc.enabled || s.removes != 0 || fail == "foreign" && len(s.actions) != 0 {
				t.Fatalf("uninstall continued after %s: %v", fail, err)
			}
			_, _, err = a.load()
			testutil.NoError(t, err)
		})
	}
}

func TestRemoveCoreRequiresStoppedAndDisabledOwnedService(t *testing.T) {
	for _, status := range []service.Status{{State: "active", Active: true}, {State: "activating"}, {State: "deactivating"}, {State: "inactive", PID: 42}, {State: "inactive", Enabled: true}, {State: "failed", EnableState: "enabled-runtime"}} {
		a, s := installedApp(t)
		a.Service = removalService{fakeService: s, status: status}
		if err := a.RemoveCore(t.Context()); err == nil {
			t.Fatalf("uninstall accepted unsafe state: %+v", status)
		}
		if s.removes != 0 {
			t.Fatal("unsafe uninstall removed its unit")
		}
		if _, _, err := a.load(); err != nil {
			t.Fatal("unsafe uninstall changed installation", err)
		}
	}
	a, s := installedApp(t)
	s.verifyErr = errors.New("foreign unit")
	if err := a.RemoveCore(t.Context()); err == nil || s.removes != 0 {
		t.Fatal("uninstall accepted a foreign unit")
	}
}

func TestRemoveCorePreservesForeignOrChangedData(t *testing.T) {
	for _, mutation := range []string{"runtime-state", "unexpected-file", "symlink", "foreign-generation"} {
		t.Run(mutation, func(t *testing.T) {
			a, s := installedApp(t)
			switch mutation {
			case "runtime-state":
				write(t, filepath.Join(a.Home, "runtime-state.json"), []byte(`{"installation":"someone-else"}`))
			case "unexpected-file":
				write(t, filepath.Join(a.Home, "installation", "my-data"), []byte("preserve"))
			case "symlink":
				testutil.NoError(t, os.Symlink(t.TempDir(), filepath.Join(a.Home, "installation", "runtime", "foreign")))
			case "foreign-generation":
				m, _, _ := a.load()
				m.ID = "other-installation"
				if _, err := a.writeGeneration(filepath.Join(a.Home, "installation"), m, read(t, filepath.Join(a.Home, "installation", "current", "config.yaml"))); err != nil {
					t.Fatal(err)
				}
			}
			if err := a.RemoveCore(t.Context()); err == nil || s.removes != 0 {
				t.Fatal("uninstall removed unverified data")
			}
			if _, err := os.Stat(filepath.Join(a.Home, "installation")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRemoveCoreRequiresTheControlSocketToBeStale(t *testing.T) {
	a, svc := testApp(t)
	var err error
	a.Home, err = os.MkdirTemp("/tmp", "lc-remove-")
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(a.Home) })
	testutil.NoError(t, installTestCore(t.Context(), a, ""))
	path := a.controlSocket()
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	testutil.NoError(t, err)
	listener.SetUnlinkOnClose(false)
	defer listener.Close()
	if err := a.RemoveCore(t.Context()); err == nil || svc.removes != 0 {
		t.Fatal("uninstall accepted a live socket", err)
	}
	testutil.NoError(t, listener.Close())
	testutil.NoError(t, a.RemoveCore(t.Context()))
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("uninstall left the owned stale socket", err)
	}
}

func TestRemoveCoreFailureAndConcurrentChangesAreExplicit(t *testing.T) {
	a, s := installedApp(t)
	removalRecord(t, a)
	s.removeErr = errors.New("unit removal failed")
	if err := a.RemoveCore(t.Context()); !errors.Is(err, s.removeErr) {
		t.Fatal("unit failure hidden", err)
	}
	if _, _, err := a.load(); err != nil {
		t.Fatal("unit failure deleted installation", err)
	}
	s.removeErr = nil
	a.Service = removalService{fakeService: s, status: service.Status{State: "inactive"}, removeHook: func() { write(t, filepath.Join(a.Home, "runtime-state.json"), []byte("changed after unit removal")) }}
	if err := a.RemoveCore(t.Context()); err == nil || !strings.Contains(err.Error(), "core manager registration removed") || !strings.Contains(err.Error(), "manual cleanup") {
		t.Fatal("partial cleanup was reported as success", err)
	}
	if _, _, err := a.load(); err != nil {
		t.Fatal("concurrent runtime mutation deleted installation", err)
	}
}
