package app

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func stagedRemoval(t *testing.T, a *App) (removalJournal, []byte) {
	t.Helper()
	a.userBinding = t.TempDir()
	testutil.NoError(t, a.bindUserInstance())
	removalRecord(t, a)
	testutil.NoError(t, a.rememberStop())
	m, _, err := a.load()
	testutil.NoError(t, err)
	registration, err := a.Service.Registration()
	testutil.NoError(t, err)
	j, err := a.prepareRemoval(t.Context(), m, registration)
	testutil.NoError(t, err)
	raw, err := a.saveRemoval(j, nil)
	testutil.NoError(t, err)
	return j, raw
}

func TestRemovalResumesAtEachFileBoundary(t *testing.T) {
	for i, stage := range []string{"unlinked", "reloaded", "renamed", "verified", "stop removed", "runtime removed", "partial tree", "tree removed", "binding released"} {
		t.Run(stage, func(t *testing.T) {
			a, s := installedApp(t)
			j, raw := stagedRemoval(t, a)
			s.removed = true
			base := filepath.Join(a.Home, "installation")
			advance := func(phase string) error {
				j.Phase = phase
				var err error
				raw, err = a.saveRemoval(j, raw)
				return err
			}
			steps := []func() error{
				func() error { return advance(detachingFiles) },
				func() error { return os.Rename(base, j.retiredPath()) },
				func() error { return advance(removingFiles) },
				a.clearStop,
				func() error { return os.Remove(filepath.Join(a.Home, "runtime-state.json")) },
				func() error { return os.Remove(filepath.Join(j.retiredPath(), service.InstanceFile)) },
				func() error { return os.RemoveAll(j.retiredPath()) },
				a.releaseUserInstance,
			}
			for _, step := range steps[:i] {
				testutil.NoError(t, step())
			}
			next, nextService := testApp(t)
			next.Home, next.userBinding = a.Home, a.userBinding
			nextService.removed = true
			testutil.NoError(t, next.RemoveCore(t.Context()))
			if nextService.removes != 0 || len(nextService.actions) != 0 {
				t.Fatal("replayed service mutation")
			}
			for _, path := range []string{base, j.retiredPath(), a.userBindingPath(), filepath.Join(a.Home, "stop-intent.json"),
				filepath.Join(a.Home, "runtime-state.json"), filepath.Join(a.Home, removalJournalName)} {
				assertMissing(t, path)
			}
		})
	}
}

type afterRetirementService struct {
	*fakeService
	check func()
}

func (s afterRetirementService) Registration() (service.Registration, error) {
	s.check()
	return s.fakeService.Registration()
}

func TestRemovalRechecksFilesAfterRetiringState(t *testing.T) {
	for _, change := range []string{"symlink", "directory", "edited", "extra file"} {
		t.Run(change, func(t *testing.T) {
			a, s := installedApp(t)
			const original = "original"
			const replacement = "modified"
			write(t, filepath.Join(a.Home, "installation", "runtime", "cached"), []byte(original))
			j, _ := stagedRemoval(t, a)
			s.removed = true
			dir := j.retiredPath()
			path := filepath.Join(dir, "runtime", "cached")
			want := replacement
			changed := false
			// The first scan has finished. Registration is checked again
			// after the stop and runtime records have been removed.
			a.Service = afterRetirementService{s, func() {
				if _, err := os.Lstat(filepath.Join(a.Home, "runtime-state.json")); changed || !errors.Is(err, os.ErrNotExist) {
					return
				}
				changed = true
				switch change {
				case "symlink", "directory":
					testutil.NoError(t, os.Rename(dir, dir+".saved"))
					other := dir
					if change == "symlink" {
						other = t.TempDir()
						testutil.NoError(t, os.Symlink(other, dir))
					}
					testutil.NoError(t, os.MkdirAll(filepath.Join(other, "runtime"), 0700))
					path = filepath.Join(other, "runtime", "cached")
					// Even identical file bytes do not identify the directory.
					want = original
					write(t, path, []byte(want))
				case "edited":
					write(t, path, []byte(replacement))
				case "extra file":
					want = original
					write(t, filepath.Join(dir, "local"), []byte("keep"))
				}
			}}
			err := a.RemoveCore(t.Context())
			if !changed {
				t.Fatalf("did not reach final file verification: %v", err)
			}
			if got := string(read(t, path)); got != want {
				t.Fatalf("changed file lost: %q", got)
			}
			if err == nil {
				t.Fatal("accepted replaced cleanup inputs")
			}
			read(t, filepath.Join(a.Home, removalJournalName))
			read(t, a.userBindingPath())
		})
	}
}

func TestRemovalInterruptedBeforeUnlinkLeavesServiceManageable(t *testing.T) {
	for _, action := range []string{"snapshot", "stop"} {
		t.Run(action, func(t *testing.T) {
			a, s := installedApp(t)
			stagedRemoval(t, a)
			// An administrator started the still-registered service.
			s.active = true
			testutil.NoError(t, a.clearStop())
			m, _, err := a.load()
			testutil.NoError(t, err)
			state, old, err := a.loadRuntimeRecord(m)
			testutil.NoError(t, err)
			state.Desired.Running = true
			if _, err := a.saveRuntimeRecord(state, old); err != nil {
				t.Fatal(err)
			}
			cache := filepath.Join(a.Home, "installation", "runtime", "cache.db")
			write(t, cache, []byte("later runtime data"))
			if action == "snapshot" {
				if snap, err := a.Snapshot(t.Context()); err != nil || !snap.Installed || !s.active {
					t.Fatalf("could not observe registered service: %v", err)
				}
			} else {
				if err := a.Control(t.Context(), "stop"); err != nil || s.active {
					t.Fatalf("stop failed: %v", err)
				}
				if state, _, err := a.loadRuntimeRecord(m); err != nil || state.Desired.Running || state.Operation.State != "complete" {
					t.Fatalf("stop intent was lost: %v", err)
				}
			}
			if s.removes != 0 || string(read(t, cache)) != "later runtime data" {
				t.Fatal("recovery unregistered the service or erased later edits")
			}
			assertMissing(t, filepath.Join(a.Home, removalJournalName))
		})
	}
}

func TestRemovalPreservesUnexpectedChanges(t *testing.T) {
	for _, change := range []string{"missing stop", "missing runtime", "missing tree", "invalid journal", "other journal", "out of order", "missing binding", "new file", "new installation", "new registration", "edited file"} {
		t.Run(change, func(t *testing.T) {
			a, s := installedApp(t)
			j, raw := stagedRemoval(t, a)
			s.removed = true
			j.Phase = detachingFiles
			base := filepath.Join(a.Home, "installation")
			var err error
			switch change {
			case "missing stop":
				err = a.clearStop()
			case "missing runtime":
				err = os.Remove(filepath.Join(a.Home, "runtime-state.json"))
			case "missing tree":
				err = os.RemoveAll(base)
			case "other journal":
				write(t, filepath.Join(a.Home, "apply-pending.json"), []byte("{}"))
			case "missing binding":
				err = a.releaseUserInstance()
			default:
				testutil.NoError(t, os.Rename(base, j.retiredPath()))
				j.Phase = removingFiles
				switch change {
				case "invalid journal":
					j.Service = "different"
				case "out of order":
					err = os.Remove(filepath.Join(a.Home, "runtime-state.json"))
				case "new installation":
					err = os.Mkdir(base, 0700)
				case "new registration":
					s.removed = false
				case "new file":
					write(t, filepath.Join(j.retiredPath(), "keep"), []byte("user data"))
				case "edited file":
					write(t, filepath.Join(j.retiredPath(), service.InstanceFile), []byte("replacement"))
				}
			}
			testutil.NoError(t, err)
			if _, err := a.saveRemoval(j, raw); err != nil {
				t.Fatal(err)
			}
			before := updateTree(t, a.Home)
			if err := a.Control(t.Context(), "start"); err == nil || len(s.actions) != 0 {
				t.Fatal("started during an incomplete removal")
			}
			if err := a.RemoveCore(t.Context()); err == nil || s.removes != 0 || !maps.Equal(before, updateTree(t, a.Home)) {
				t.Fatalf("recovery changed unverified files: %v", err)
			}
		})
	}
}

func TestRemovalRechecksDetachedSocketListener(t *testing.T) {
	a, s := testApp(t)
	var err error
	a.Home, err = os.MkdirTemp("/tmp", "lc-remove-")
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(a.Home) })
	testutil.NoError(t, installTestCore(t.Context(), a, ""))
	fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	testutil.NoError(t, err)
	defer unix.Close(fd)
	testutil.NoError(t, unix.Bind(fd, &unix.SockaddrUnix{Name: a.controlSocket()}))
	j, raw := stagedRemoval(t, a)
	s.removed = true
	j.Phase = detachingFiles
	if _, err := a.saveRemoval(j, raw); err != nil {
		t.Fatal(err)
	}
	testutil.NoError(t, os.Rename(filepath.Join(a.Home, "installation"), j.retiredPath()))
	testutil.NoError(t, unix.Listen(fd, 1))
	if err := a.RemoveCore(t.Context()); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatal("detached listener was not protected", err)
	}
	if _, err := os.Lstat(filepath.Join(j.retiredPath(), service.InstanceFile)); err != nil {
		t.Fatal(err)
	}
}

type removalBuiltinService struct {
	*fakeService
	home, name string
}

func (s removalBuiltinService) BackendName() string { return service.BuiltinBackend }
func (s removalBuiltinService) Registration() (service.Registration, error) {
	r, err := service.NewBuiltin(s.home, s.name).Registration()
	r.Identity = "installed"
	return r, err
}

func TestRemovalUsesRegisteredBackendAfterDetach(t *testing.T) {
	if runtime.GOOS != "linux" || service.CurrentScope() != service.User {
		t.Skip("Linux user builtin manager required")
	}
	a, s := testApp(t)
	a.Service = removalBuiltinService{s, a.Home, a.Name}
	testutil.NoError(t, installTestCore(t.Context(), a, ""))
	j, raw := stagedRemoval(t, a)
	j.Phase = detachingFiles
	if _, err := a.saveRemoval(j, raw); err != nil {
		t.Fatal(err)
	}
	testutil.NoError(t, os.Rename(filepath.Join(a.Home, "installation"), j.retiredPath()))
	// New now sees a systemd host without an installation.
	next, systemd := testApp(t)
	next.Home, next.userBinding = a.Home, a.userBinding
	systemd.removed = true
	testutil.NoError(t, next.RemoveCore(t.Context()))
	if next.Service != systemd || systemd.removes != 0 {
		t.Fatal("cleanup replaced or mutated the new manager")
	}
	assertMissing(t, j.retiredPath())
	assertMissing(t, a.userBindingPath())
}

func TestRemovalDamagedJournalAllowsStopAndReportsMissingIntent(t *testing.T) {
	a, s := runningApp(t)
	path := filepath.Join(a.Home, removalJournalName)
	write(t, path, []byte("{"))
	if err := a.Control(t.Context(), "stop"); err == nil || s.active {
		t.Fatalf("expected a verified stop with an explicit state error: %v", err)
	}
	if string(read(t, path)) != "{" {
		t.Fatal("damaged journal was rewritten")
	}
	assertMissing(t, filepath.Join(a.Home, "stop-intent.json"))
}
