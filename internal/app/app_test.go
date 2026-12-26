package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/testutil"
)

const testMihomoVersion = "v1.19.33"

func TestInstalledCoreOSReadsExecutableBuildInfo(t *testing.T) {
	binary, err := os.Executable()
	testutil.NoError(t, err)
	if got := installedCoreOS(binary); got != runtime.GOOS {
		t.Fatalf("test executable GOOS = %q, want %q", got, runtime.GOOS)
	}
	unknown := filepath.Join(t.TempDir(), "mihomo")
	testutil.NoError(t, os.WriteFile(unknown, []byte("no build information"), 0o700))
	if got := installedCoreOS(unknown); got != "" {
		t.Fatalf("executable without metadata reported GOOS %q", got)
	}
}

type fakeService struct {
	active                           bool
	installs, removes                int
	removed                          bool
	actions                          []string
	installErr, removeErr, verifyErr error
	installHook                      func()
	actionHook                       func(context.Context, string) error
}

func (s *fakeService) BackendName() string                     { return service.SystemdBackend }
func (s *fakeService) Check(ctx context.Context) error         { return ctx.Err() }
func (s *fakeService) Available(ctx context.Context) error     { return ctx.Err() }
func (s *fakeService) VerifyRemoved(ctx context.Context) error { return s.Available(ctx) }
func (s *fakeService) Registration() (service.Registration, error) {
	r := service.Registration{Path: "fixture"}
	if !s.removed {
		r.Identity = "installed"
	}
	return r, nil
}
func (s *fakeService) Inspect(ctx context.Context) (service.Status, error) {
	state := "inactive"
	if s.active {
		state = "active"
	}
	return service.Status{Active: s.active, State: state}, ctx.Err()
}
func (s *fakeService) Install(ctx context.Context, bin, config, data string) error {
	s.installs++
	s.removed = false
	if s.installHook != nil {
		s.installHook()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return s.installErr
}
func (s *fakeService) Verify(ctx context.Context, bin, config, data string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return s.verifyErr
}
func (s *fakeService) RemoveRegistered(ctx context.Context, bin, config, data string, registered service.Registration) error {
	if current, err := s.Registration(); err != nil || current != registered {
		return removalChanged()
	}
	return s.RemoveOwned(ctx, bin, config, data)
}
func (s *fakeService) RemoveOwned(ctx context.Context, bin, config, data string) error {
	s.removes++
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.removed = s.removeErr == nil
	return s.removeErr
}
func (s *fakeService) Action(ctx context.Context, action string) error {
	s.actions = append(s.actions, action)
	if s.actionHook != nil {
		if err := s.actionHook(ctx, action); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.active = action != "stop"
	return nil
}

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func testApp(t *testing.T) (*App, *fakeService) {
	t.Helper()
	a, err := New(t.TempDir(), "lazyclash-unit-test")
	testutil.NoError(t, err)
	s := &fakeService{}
	a.Service = s
	a.DiskSpace = func(string) (uint64, error) { return 1 << 30, nil }
	a.PlatformError = nil
	a.CheckPorts = func(string, int) error { return nil }
	a.ProbeProxy = func(context.Context, int) error { return nil }
	a.ProbeUDP = func(int, []int) bool { return true }
	a.controlClient = fixtureControlClient(a)
	a.DownloadRelease = func(ctx context.Context, dest string, _ release.Info, _ download.Config, _ func(download.Progress)) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return os.WriteFile(dest, []byte("fixture engine"), 0700)
	}
	a.Version = func(ctx context.Context, bin string) (string, error) { return testMihomoVersion, ctx.Err() }
	a.Validate = func(ctx context.Context, bin, config, data string) error { return ctx.Err() }
	a.DownloadGeo = func(context.Context, string, string, download.Config, func(download.Progress)) error {
		return errors.New("offline GEO fixture")
	}
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		body := `{"version":"v1.19.33","meta":true}`
		if r.URL.Path == "/proxies" {
			body = `{"proxies":{"PROXY":{"type":"Selector","now":"DIRECT","all":["DIRECT","REJECT"]}}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: r}, nil
	})}
	return a, s
}

func fixtureControlClient(a *App) func(manifest) controller.Client {
	return func(m manifest) controller.Client {
		return controller.Client{BaseURL: "http://" + fixtureControllerAddress(m), Secret: m.Secret, HTTP: a.HTTP}
	}
}

func fixtureControllerAddress(m manifest) string {
	if m.Controller != "" {
		return m.Controller
	}
	return "127.0.0.1:9097"
}
func installTestCore(ctx context.Context, a *App, local string) error {
	return installTestRelease(ctx, a, testMihomoVersion, local)
}

func installTestRelease(ctx context.Context, a *App, version, local string) error {
	plan, err := a.PrepareInstall(ctx, release.Info{Version: version}, local, false)
	if err != nil {
		return err
	}
	_, err = a.InstallCore(ctx, plan, download.Config{}, nil)
	return err
}

func installedApp(t *testing.T) (*App, *fakeService) {
	t.Helper()
	a, s := testApp(t)
	testutil.NoError(t, installTestCore(t.Context(), a, ""))
	return a, s
}

func runningApp(t *testing.T) (*App, *fakeService) {
	t.Helper()
	a, svc := installedApp(t)
	svc.active = true
	return a, svc
}

func fixtureFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), name)
	write(t, file, data)
	return file
}

func applyFixtureProfile(t *testing.T, a *App, name string) {
	t.Helper()
	addFixtureProfile(t, a, name)
	testutil.NoError(t, a.Apply(t.Context(), name))
}

func write(t *testing.T, path string, raw []byte) {
	t.Helper()
	testutil.NoError(t, os.WriteFile(path, raw, 0600))
}
func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	testutil.NoError(t, err)
	return b
}
func assertMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("path remains %s: %v", path, err)
	}
}
func fixtureProfileID(lib profile.Library, ref string) string {
	id, _ := lib.ResolveID(ref)
	return id
}

func testProfileID(t *testing.T, a *App, ref string) string {
	t.Helper()
	if ref == "default" {
		return ref
	}
	lib, _, err := a.library().Load()
	testutil.NoError(t, err)
	id, err := lib.ResolveID(ref)
	testutil.NoError(t, err)
	return id
}

func testProfileIDs(t *testing.T, a *App, refs ...string) []string {
	t.Helper()
	ids := make([]string, 0, len(refs))
	for _, ref := range refs {
		ids = append(ids, testProfileID(t, a, ref))
	}
	return ids
}

func savedSourcePath(t *testing.T, a *App, name string) string {
	t.Helper()
	return filepath.Join(a.Home, "profiles", testProfileID(t, a, name), "source.yaml")
}
func assertLibraryEntryMissing(t *testing.T, a *App, name string) {
	t.Helper()
	lib, _, err := a.library().Load()
	testutil.NoError(t, err)
	if id, _ := lib.ResolveID(name); id != "" {
		t.Fatal("rejected profile was published")
	}
}
func addFixtureProfile(t *testing.T, a *App, name string) {
	t.Helper()
	p := fixtureFile(t, "subscription.yaml", []byte("mode: rule\nproxies: []\nproxy-groups:\n  - name: custom\n    type: select\n    proxies: [DIRECT, REJECT]\nrules: ['MATCH,custom']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, name, p))
}

func TestInstallFailureRollsBackAndPreservesRollbackErrors(t *testing.T) {
	for _, rollbackFails := range []bool{false, true} {
		t.Run(map[bool]string{false: "restored", true: "recovery-pending"}[rollbackFails], func(t *testing.T) {
			a, s := testApp(t)
			s.installErr = errors.New("unit install failed")
			if rollbackFails {
				s.removeErr = errors.New("unit rollback failed")
			}
			err := installTestCore(t.Context(), a, "")
			if err == nil || !strings.Contains(err.Error(), "unit install failed") {
				t.Fatalf("missing install failure: %v", err)
			}
			if s.removes != 1 {
				t.Fatalf("rollback count=%d", s.removes)
			}
			if rollbackFails {
				if !strings.Contains(err.Error(), "unit rollback failed") {
					t.Fatalf("rollback failure hidden: %v", err)
				}
				if _, err := os.Stat(filepath.Join(a.Home, "install-pending.json")); err != nil {
					t.Fatal("recovery journal lost", err)
				}
				s.removeErr = nil
				if _, err := a.Snapshot(t.Context()); err != nil {
					t.Fatal("retry recovery", err)
				}
			}
			assertMissing(t, filepath.Join(a.Home, "installation"))
			assertMissing(t, filepath.Join(a.Home, "install-pending.json"))
			entries, _ := os.ReadDir(a.Home)
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), ".install-") {
					t.Fatal("installation stage leaked")
				}
			}
		})
	}
}

func TestInstallRefusesExistingFilesAndLeavesLocalSourceUntouched(t *testing.T) {
	a, s := testApp(t)
	existing := filepath.Join(a.Home, "installation")
	write(t, existing, []byte("user data"))
	if err := installTestCore(t.Context(), a, ""); err == nil {
		t.Fatal("existing installation was overwritten")
	}
	if string(read(t, existing)) != "user data" || s.installs != 0 {
		t.Fatal("foreign data or service changed")
	}
	testutil.NoError(t, os.Remove(existing))
	local := fixtureFile(t, "mihomo", []byte("local fixture engine"))
	testutil.NoError(t, installTestCore(t.Context(), a, local))
	if string(read(t, local)) != "local fixture engine" {
		t.Fatal("local source changed")
	}
	if s.active || len(s.actions) != 0 {
		t.Fatal("install unexpectedly started service")
	}
	bin, _, _ := a.paths()
	before, err := os.Stat(bin)
	testutil.NoError(t, err)
	testutil.NoError(t, installTestCore(t.Context(), a, local))
	after, err := os.Stat(bin)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("install of the same version replaced the managed binary", err)
	}
}

func TestInstallCancelledDuringPublicationCleansWithFreshContext(t *testing.T) {
	a, s := testApp(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.installHook = cancel
	if err := installTestCore(ctx, a, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
	if s.removes != 1 {
		t.Fatal("cancelled install was not rolled back")
	}
	assertMissing(t, filepath.Join(a.Home, "installation"))
	assertMissing(t, filepath.Join(a.Home, "install-pending.json"))
}

func TestInstallRecoveryPreservesNewUserFiles(t *testing.T) {
	a, s := testApp(t)
	s.installErr = errors.New("failed unit install")
	userFile := filepath.Join(a.Home, "installation", "user-notes")
	s.installHook = func() { write(t, userFile, []byte("do not delete")) }
	err := installTestCore(t.Context(), a, "")
	if err == nil || !strings.Contains(err.Error(), "additional files") {
		t.Fatalf("unsafe recovery result: %v", err)
	}
	if string(read(t, userFile)) != "do not delete" {
		t.Fatal("user file lost")
	}
	if s.removes != 0 {
		t.Fatal("service modified before checking installation tree")
	}
	if _, err := os.Stat(filepath.Join(a.Home, "install-pending.json")); err != nil {
		t.Fatal("journal lost")
	}
}

func TestAdditionalHTTPSubscriptionValidatesAndRetriesItsSavedSnapshot(t *testing.T) {
	a, s := installedApp(t)
	addFixtureProfile(t, a, "current")
	before := read(t, filepath.Join(a.Home, "installation", "current", "config.yaml"))
	valid := []byte("proxies: []\nproxy-groups: []\nrules: ['MATCH,DIRECT']\n")
	var fixture atomic.Value
	fixture.Store(valid)
	var downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		downloads.Add(1)
		_, _ = w.Write(fixture.Load().([]byte))
	}))
	defer server.Close()
	// Exercise a real local HTTP fixture rather than the readiness transport.
	a.HTTP = nil
	validations := 0
	reject := true
	a.Validate = func(ctx context.Context, bin, config, data string) error {
		validations++
		if reject && strings.Contains(string(read(t, config)), "reject-engine") {
			return diag.New("diagnostic.config.validationRule", "Mihomo could not parse rule %d", 1)
		}
		return ctx.Err()
	}
	testutil.NoError(t, addTestSubscription(t.Context(), a, "good", server.URL+"/private-token"))
	if !bytes.Equal(read(t, savedSourcePath(t, a, "good")), valid) {
		t.Fatal("source was not preserved")
	}
	if !bytes.Equal(before, read(t, filepath.Join(a.Home, "installation", "current", "config.yaml"))) || len(s.actions) != 0 {
		t.Fatal("add implicitly applied subscription")
	}
	fixture.Store([]byte("private-token: ["))
	if err := addTestSubscription(t.Context(), a, "bad-yaml", server.URL); err == nil || strings.Contains(err.Error(), "private-token") {
		t.Fatalf("unsafe invalid YAML error: %v", err)
	}
	assertLibraryEntryMissing(t, a, "bad-yaml")
	fixture.Store([]byte("x-test: reject-engine\nrules: ['MATCH,REJECT']"))
	if err := addTestSubscription(t.Context(), a, "bad-engine", server.URL); err == nil || validations != 2 {
		t.Fatalf("additional import error=%v validations=%d", err, validations)
	}
	info, err := a.ProfileDetails(t.Context(), "bad-engine")
	if err != nil || info.Validated || info.ValidationFailure.Entry != 1 || info.ValidationFailure.Code != "diagnostic.config.validationRule" {
		t.Fatalf("missing saved failure: %+v, %v", info, err)
	}
	// An interrupted retry must preserve the reason from the last completed check.
	retryCtx, cancel := context.WithCancel(t.Context())
	validate := a.Validate
	a.Validate = func(ctx context.Context, _, _, _ string) error {
		cancel()
		return ctx.Err()
	}
	if err := a.ValidateSavedProfile(retryCtx, info.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("retry cancellation: %v", err)
	}
	if interrupted, err := a.ProfileDetails(t.Context(), info.ID); err != nil || interrupted != info {
		t.Fatalf("cancelled retry changed the saved profile: %+v, %v", interrupted, err)
	}
	a.Validate = validate
	fixture.Store([]byte("rules: [")) // A retry must use the already downloaded bytes.
	reject = false
	if err := a.ValidateSavedProfile(t.Context(), info.ID); err != nil || validations != 3 {
		t.Fatalf("retry error=%v validations=%d", err, validations)
	}
	after, err := a.ProfileDetails(t.Context(), info.ID)
	if err != nil || !after.Validated || after.ValidationFailure.Code != "" || after.UpdatedAt != info.UpdatedAt ||
		!bytes.Equal(before, read(t, filepath.Join(a.Home, "installation", "current", "config.yaml"))) || len(s.actions) != 0 {
		t.Fatalf("retry changed the active configuration or left a failure: %+v, %v", after, err)
	}
	reject = true
	if err := a.Apply(t.Context(), info.ID); err == nil || validations != 4 || downloads.Load() != 3 {
		t.Fatalf("selection bypassed final validation or fetched the source: %v checks=%d downloads=%d", err, validations, downloads.Load())
	}
	if m, _, err := a.load(); err != nil || m.Applied != testProfileID(t, a, "current") {
		t.Fatalf("failed selection changed active profile to %q: %v", m.Applied, err)
	}
}

func TestAddCancellationAfterResponseHeadersIsPreserved(t *testing.T) {
	a, _ := installedApp(t)
	a.HTTP = nil
	headers := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		close(headers)
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- addTestSubscription(ctx, a, "cancelled", server.URL) }()
	<-headers
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("body cancellation lost: %v", err)
	}
	assertLibraryEntryMissing(t, a, "cancelled")
}

func TestApplyStoppedOnlyStagesAndActiveFailureRestoresConfigAndSelection(t *testing.T) {
	a, s := installedApp(t)
	applyFixtureProfile(t, a, "custom")
	m, target, err := a.load()
	testutil.NoError(t, err)
	if m.Applied != testProfileID(t, a, "custom") || len(s.actions) != 0 || s.active {
		t.Fatal("staged application started service")
	}
	old := read(t, filepath.Join(a.Home, "installation", target, "config.yaml"))
	s.active = true
	reloads := 0
	onProfileReload(t, a, func() int {
		reloads++
		if reloads == 1 {
			return http.StatusBadRequest
		}
		return http.StatusNoContent
	})
	if err := a.DeactivateProfile(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "previous configuration restored") {
		t.Fatalf("missing reload failure: %v", err)
	}
	restored, actual, err := a.load()
	testutil.NoError(t, err)
	if actual != target || restored.Applied != testProfileID(t, a, "custom") || !bytes.Equal(old, read(t, filepath.Join(a.Home, "installation", "current", "config.yaml"))) {
		t.Fatal("old generation and metadata were not restored")
	}
	if reloads != 2 || len(s.actions) != 0 || !s.active {
		t.Fatalf("old service not recovered: reloads=%d actions=%v active=%v", reloads, s.actions, s.active)
	}
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
}

func TestApplyRecoveryRetainsJournalUntilServiceCanBeRecovered(t *testing.T) {
	a, s := installedApp(t)
	addFixtureProfile(t, a, "original")
	addFixtureProfile(t, a, "custom")
	before, old, err := a.load()
	testutil.NoError(t, err)
	s.active = true
	code := http.StatusServiceUnavailable
	onProfileReload(t, a, func() int { return code })
	if err := a.Apply(t.Context(), "custom"); err == nil {
		t.Fatal("failed reload accepted")
	}
	m, current, err := a.load()
	testutil.NoError(t, err)
	if current != old || m.Applied != before.Applied {
		t.Fatal("old configuration not restored")
	}
	if _, err := os.Stat(filepath.Join(a.Home, "apply-pending.json")); err != nil {
		t.Fatal("recovery journal lost")
	}
	code = http.StatusNoContent
	snap, err := a.Snapshot(t.Context())
	if err != nil || !snap.Installed || snap.Applied != before.selectedProfile() {
		t.Fatalf("recovery failed: %+v %v", snap, err)
	}
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
}

func TestApplyRefusesUserModifiedConfigurationAndSymlinkedDirectories(t *testing.T) {
	a, s := installedApp(t)
	addFixtureProfile(t, a, "custom")
	_, target, err := a.load()
	testutil.NoError(t, err)
	cfg := filepath.Join(a.Home, "installation", target, "config.yaml")
	write(t, cfg, []byte("user: changed configuration\n"))
	if err := a.Apply(t.Context(), "custom"); err == nil || !strings.Contains(err.Error(), "modified") {
		t.Fatalf("user changes not detected: %v", err)
	}
	if string(read(t, cfg)) != "user: changed configuration\n" || len(s.actions) != 0 {
		t.Fatal("user changes overwritten")
	}
	a, s = installedApp(t)
	runtimePath := filepath.Join(a.Home, "installation", "runtime")
	testutil.NoError(t, os.Remove(runtimePath))
	external := t.TempDir()
	write(t, filepath.Join(external, "keep"), []byte("outside"))
	testutil.NoError(t, os.Symlink(external, runtimePath))
	if _, err := a.Snapshot(t.Context()); err == nil {
		t.Fatal("symlinked runtime accepted")
	}
	if string(read(t, filepath.Join(external, "keep"))) != "outside" || len(s.actions) != 0 {
		t.Fatal("external directory changed")
	}
}

func TestSnapshotDoesNotRepairIncompleteInstallation(t *testing.T) {
	a, _ := installedApp(t)
	runtimePath := filepath.Join(a.Home, "installation", "runtime")
	testutil.NoError(t, os.Remove(runtimePath))
	if _, err := a.Snapshot(t.Context()); err == nil {
		t.Fatal("incomplete installation presented as fresh")
	}
	assertMissing(t, runtimePath)
}

func TestPendingApplyFromInterruptedProcessRollsBackOnNextOperation(t *testing.T) {
	a, s := installedApp(t)
	m, old, err := a.load()
	testutil.NoError(t, err)
	source := fixtureFile(t, "profile.yaml", []byte("rules: ['MATCH,DIRECT']\n"))
	saved, err := a.SaveProfile(t.Context(), ProfileDraft{Name: "interrupted", Address: source})
	testutil.NoError(t, err)
	lib, _, err := a.library().Load()
	testutil.NoError(t, err)
	built, err := a.buildProfile(t.Context(), lib, saved.ID, m, false)
	testutil.NoError(t, err)
	m.Applied, m.Build = saved.ID, &built.recipe
	next, err := a.writeGeneration(filepath.Join(a.Home, "installation"), m, built.config)
	testutil.NoError(t, err)
	raw, _ := json.Marshal(pending{Old: old, New: next, Active: false})
	testutil.NoError(t, store.Replace(filepath.Join(a.Home, "apply-pending.json"), raw, nil, 0600))
	testutil.NoError(t, store.Switch(filepath.Join(a.Home, "installation", "current"), next, old))
	snap, err := a.Snapshot(t.Context())
	testutil.NoError(t, err)
	if snap.Applied != "" || len(s.actions) != 0 {
		t.Fatalf("unexpected recovered state: %+v", snap)
	}
	_, current, err := a.load()
	if err != nil || current != old {
		t.Fatalf("current=%s err=%v", current, err)
	}
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
}

func TestCancelledLockWaitDoesNotMutateState(t *testing.T) {
	a, _ := installedApp(t)
	unlock, err := store.Lock(t.Context(), a.Home)
	testutil.NoError(t, err)
	defer unlock()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := a.DeactivateProfile(ctx, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("lock cancellation lost: %v", err)
	}
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
}

func TestControlCancellationAfterAcceptedJobPreservesManagedService(t *testing.T) {
	for _, active := range []bool{false, true} {
		t.Run(map[bool]string{false: "stopped", true: "running"}[active], func(t *testing.T) {
			a, s := installedApp(t)
			s.active = active
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			s.actionHook = func(c context.Context, action string) error {
				if action == "start" {
					s.active = true
					cancel()
					return context.Canceled
				}
				if c.Err() != nil {
					t.Fatal("cleanup inherited cancelled context")
				}
				return nil
			}
			err := a.Control(ctx, "start")
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("cancellation lost: %v", err)
			}
			if !s.active || len(s.actions) != 1 || s.actions[0] != "start" {
				t.Fatalf("cancelled observer undid the managed start: active=%v actions=%v", s.active, s.actions)
			}
			m, _, err := a.load()
			testutil.NoError(t, err)
			r, _, err := a.loadRuntimeRecord(m)
			if err != nil || !r.Desired.Running || r.Operation.State != "pending" {
				t.Fatalf("lost submitted intent: %+v %v", r, err)
			}
		})
	}
}

func TestSnapshotRejectsChangedUnitBeforeUsingAPI(t *testing.T) {
	a, s := runningApp(t)
	s.verifyErr = errors.New("unit was modified")
	a.HTTP = &http.Client{Transport: fixtureTransport(func(*http.Request) (*http.Response, error) {
		t.Error("API must not be called")
		return nil, errors.New("unexpected API")
	})}
	snapshot, err := a.Snapshot(t.Context())
	testutil.NoError(t, err)
	if snapshot.ServiceError != "unit was modified" || snapshot.APIError == "" || len(snapshot.Groups) != 0 {
		t.Fatalf("%+v", snapshot)
	}
}
func addTestSubscription(ctx context.Context, a *App, name, address string) error {
	return createTestProfile(ctx, a, ProfileDraft{Name: name, Address: address})
}

func createTestProfile(ctx context.Context, a *App, draft ProfileDraft) error {
	_, err := a.ImportProfile(ctx, draft)
	return err
}

func setTestProfileAddress(ctx context.Context, a *App, ref, address string) error {
	return editTestProfile(ctx, a, ref, func(s *ProfileSettings) { s.Address = address })
}

func setTestProfileName(ctx context.Context, a *App, ref, name string) error {
	return editTestProfile(ctx, a, ref, func(s *ProfileSettings) { s.Name = name })
}

func setTestProfileDescription(ctx context.Context, a *App, ref, description string) error {
	return editTestProfile(ctx, a, ref, func(s *ProfileSettings) { s.Description = description })
}

func editTestProfile(ctx context.Context, a *App, ref string, edit func(*ProfileSettings)) error {
	info, err := a.ProfileDetails(ctx, ref)
	if err != nil {
		return err
	}
	settings, err := a.GetProfileSettings(ctx, info.ID)
	if err != nil {
		return err
	}
	edit(&settings)
	return a.SaveProfileSettings(ctx, settings)
}
