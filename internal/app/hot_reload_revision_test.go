package app

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHotReloadRejectsForeignRevisionBeforeJournal(t *testing.T) {
	for _, operation := range []string{"profile", "listeners"} {
		t.Run(operation, func(t *testing.T) {
			a, s := installedApp(t)
			addFixtureProfile(t, a, "one")
			id := testProfileID(t, a, "one")
			s.active = true
			m, old, err := a.load()
			testutil.NoError(t, err)
			generations := profileGenerationNames(t, a)
			apply := func() error { return a.Apply(t.Context(), "one") }
			if operation == "listeners" {
				next := manifestSettings(m)
				next.MixedPort = 0
				if m.Port == 0 {
					next.MixedPort = availableSettings(t).MixedPort
				}
				plan, err := a.PrepareRuntimeSettingsEdit(t.Context(), manifestSettings(m), next)
				if err != nil || !plan.Active || !plan.Changed || plan.RestartRequired {
					t.Fatalf("expected live listener edit: %v", err)
				}
				apply = func() error {
					_, err := a.ApplyRuntimeSettings(t.Context(), plan)
					return err
				}
			}
			path := filepath.Join(a.Home, controllerRevisionFile)
			write(t, path, []byte("unrelated"))
			transport := a.HTTP.Transport
			a.HTTP.Transport = fixtureTransport(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodGet {
					t.Fatalf("unexpected controller write: %s", req.Method)
				}
				return transport.RoundTrip(req)
			})
			if err := apply(); err == nil || !strings.Contains(err.Error(), "invalid controller revision") {
				t.Fatalf("unexpected apply result: %v", err)
			}
			if string(read(t, path)) != "unrelated" {
				t.Fatal("overwrote foreign revision")
			}
			if _, err := a.GetProfileSettings(t.Context(), id); err != nil {
				t.Errorf("rejected change blocked unrelated reads: %v", err)
			}
			assertProfileApplyUntouched(t, a, s, old, generations)
			s.active = false
			if err := a.Apply(t.Context(), "one"); err != nil {
				t.Fatal("stopped profile change required a controller revision", err)
			}
			if string(read(t, path)) != "unrelated" {
				t.Fatal("stopped change overwrote foreign revision")
			}
		})
	}
}

func TestHotReloadRevisionSyncFailureLeavesNoJournal(t *testing.T) {
	a, _ := runningApp(t)
	tx := stageFixtureGeneration(t, a)
	tx.Active, tx.HotReload = true, true
	denyJournalSync(t, a.Home)
	if err := tx.begin(); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("expected sync error, got %v", err)
	}
	assertMissing(t, tx.journal())
	tx.discard()
	assertMissing(t, filepath.Join(a.Home, "installation", tx.New))
}

func TestHotReloadPinsRevisionUntilDispatchAndRenewsOnRecovery(t *testing.T) {
	for _, change := range []string{"unchanged", "replaced", "removed"} {
		t.Run(change, func(t *testing.T) {
			a, s := runningApp(t)
			status, err := s.Inspect(t.Context())
			testutil.NoError(t, err)
			tx := stageFixtureGeneration(t, a)
			tx.Active, tx.HotReload = true, true
			testutil.NoError(t, tx.begin())
			testutil.NoError(t, tx.publish())
			path := filepath.Join(a.Home, controllerRevisionFile)
			token := string(read(t, path))
			if strings.Contains(string(tx.raw), token) {
				t.Fatal("persisted a revision that recovery must not reuse")
			}
			switch change {
			case "replaced":
				write(t, path, []byte("lazyclash-"+randomID()))
			case "removed":
				testutil.NoError(t, os.Remove(path))
			}
			sent := false
			err = a.trackedReload(t.Context(), status, &tx.pending, &tx.raw, func() (bool, error) {
				sent = true
				if string(read(t, path)) != token {
					t.Fatal("advanced revision twice before dispatch")
				}
				return true, nil
			})
			want := change == "unchanged"
			if sent != want || (err == nil) != want {
				t.Fatalf("sent=%v err=%v", sent, err)
			}
			recovered := false
			onProfileReload(t, a, func() int {
				recovered = true
				if string(read(t, path)) == token {
					t.Fatal("rollback reused the original revision")
				}
				return http.StatusNoContent
			})
			if err := tx.restore(t.Context()); err != nil || !recovered {
				t.Fatalf("rollback=%v err=%v", recovered, err)
			}
			assertMissing(t, tx.journal())
		})
	}
}
