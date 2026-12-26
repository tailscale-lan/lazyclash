package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestInstallRejectsChangedJournal(t *testing.T) {
	for _, phase := range []string{"commit", "rollback", "missing"} {
		t.Run(phase, func(t *testing.T) {
			a, svc := testApp(t)
			file := filepath.Join(a.Home, "install-pending.json")
			var changed []byte
			svc.installHook = func() {
				if phase == "missing" {
					testutil.NoError(t, os.Remove(file))
					return
				}
				// Different bytes, still a valid journal for exactly this installation.
				changed = append(read(t, file), '\n')
				write(t, file, changed)
			}
			if phase == "rollback" {
				svc.installErr = errors.New("registration interrupted")
			}
			if err := installTestCore(t.Context(), a, ""); err == nil || svc.removes != 0 {
				t.Fatalf("accepted a replaced record or rolled back a foreign transaction: %v removals=%d", err, svc.removes)
			}
			if phase == "missing" {
				assertMissing(t, file)
			} else if !bytes.Equal(read(t, file), changed) {
				t.Fatal("changed journal lost")
			}
			if _, _, err := a.load(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestUpgradeRejectsChangedJournal(t *testing.T) {
	a, svc := updateFixture(t, testMihomoVersion)
	svc.active = true
	file := filepath.Join(a.Home, "core-pending.json")
	var changed []byte
	svc.actionHook = func(_ context.Context, action string) error {
		if action == "restart" && changed == nil {
			changed = append(read(t, file), '\n')
			write(t, file, changed)
		}
		return nil
	}
	_, err := a.UpgradeCore(t.Context(), checkedUpgrade(t, a), download.Config{}, nil)
	if err == nil || len(svc.actions) != 1 || changed == nil || !bytes.Equal(read(t, file), changed) {
		t.Fatalf("replayed a replaced journal: %v actions=%v", err, svc.actions)
	}
	var j coreJournal
	testutil.NoError(t, json.Unmarshal(changed, &j))
	if _, err := os.Stat(filepath.Join(a.Home, "installation", j.Backup)); err != nil {
		t.Fatal(err)
	}
	if _, g, err := a.load(); err != nil || g != j.New {
		t.Fatalf("unconfirmed generation replaced: %s %v", g, err)
	}
}

// Search/write permission allows unlink or link while denying the following
// open for directory sync. Read/search allows reading the journal but not unlink.
func TestInstallJournalCleanupErrors(t *testing.T) {
	for _, phase := range []string{"unlink", "sync"} {
		t.Run(phase, func(t *testing.T) {
			a, svc := testApp(t)
			journal := filepath.Join(a.Home, "install-pending.json")
			a.userBinding = t.TempDir()
			svc.installHook = func() {
				if phase == "sync" {
					denyJournalSync(t, a.Home)
					return
				}
				svc.removeErr = errors.New("rollback unavailable")
				testutil.NoError(t, os.Chmod(a.Home, 0500))
				t.Cleanup(func() { _ = os.Chmod(a.Home, 0700) })
				if f, err := os.CreateTemp(a.Home, "probe"); err == nil {
					f.Close()
					t.Skip("cannot deny unlink as this user")
				}
			}
			err := installTestCore(t.Context(), a, "")
			if e := os.Chmod(a.Home, 0700); e != nil {
				t.Fatal(e)
			}
			if !errors.Is(err, os.ErrPermission) {
				t.Fatalf("want cleanup error, got %v", err)
			}
			if phase == "sync" {
				assertMissing(t, journal)
				if _, _, err := a.load(); err != nil || svc.removes != 0 || string(read(t, a.userBindingPath())) != a.Home {
					t.Fatalf("lost registered installation: %v removals=%d", err, svc.removes)
				}
				return
			}
			if svc.removes != 1 || !errors.Is(err, svc.removeErr) {
				t.Fatalf("missing failed rollback: %v", err)
			}
			_ = read(t, journal)
			svc.removeErr = nil
			testutil.NoError(t, a.recover(t.Context()))
			assertMissing(t, journal)
			assertMissing(t, a.userBindingPath())
			assertMissing(t, filepath.Join(a.Home, "installation"))
		})
	}
}

func denyJournalSync(t *testing.T, home string) {
	t.Helper()
	testutil.NoError(t, os.Chmod(home, 0300))
	t.Cleanup(func() { _ = os.Chmod(home, 0700) })
	if err := store.SyncDir(home); !errors.Is(err, os.ErrPermission) {
		t.Skip("cannot deny directory sync as this user")
	}
}

func TestUpgradeJournalSyncFailure(t *testing.T) {
	for _, phase := range []string{"create", "commit", "remove"} {
		t.Run(phase, func(t *testing.T) {
			a, svc := updateFixture(t, testMihomoVersion)
			path := filepath.Join(a.Home, "core-pending.json")
			var err error
			switch phase {
			case "create":
				a.Validate = func(context.Context, string, string, string) error { denyJournalSync(t, a.Home); return nil }
				_, err = a.UpgradeCore(t.Context(), checkedUpgrade(t, a), download.Config{}, nil)
			case "commit":
				svc.active = true
				svc.actionHook = func(context.Context, string) error { denyJournalSync(t, a.Home); return nil }
				_, err = a.UpgradeCore(t.Context(), checkedUpgrade(t, a), download.Config{}, nil)
			case "remove":
				stageCoreRecovery(t, a, true, true, true)
				denyJournalSync(t, a.Home)
				err = a.recover(t.Context())
			}
			if e := os.Chmod(a.Home, 0700); e != nil {
				t.Fatal(e)
			}
			if !errors.Is(err, os.ErrPermission) {
				t.Fatalf("want sync failure, got %v", err)
			}
			if phase != "remove" {
				var j coreJournal
				if err := json.Unmarshal(read(t, path), &j); err != nil || j.Committed != (phase == "commit") {
					t.Fatalf("wrong core journal: %v", err)
				}
				if _, err := os.Stat(filepath.Join(a.Home, "installation", j.Backup)); err != nil {
					t.Fatal(err)
				}
			} else {
				assertMissing(t, path)
			}
			testutil.NoError(t, a.recover(t.Context()))
			assertMissing(t, path)
			want := "v1.20.0"
			if phase == "create" {
				want = testMihomoVersion
			}
			if m, _, err := a.load(); err != nil || m.Version != want {
				t.Fatalf("after sync failure: version=%s err=%v", m.Version, err)
			}
		})
	}
}

type replacingService struct {
	Services
	replace func()
}

func (s replacingService) Verify(ctx context.Context, bin, config, data string) error {
	s.replace()
	return s.Services.Verify(ctx, bin, config, data)
}

func (s replacingService) RemoveOwned(ctx context.Context, bin, config, data string) error {
	s.replace()
	return s.Services.RemoveOwned(ctx, bin, config, data)
}

func TestRecoveryRechecksJournalAfterServiceCall(t *testing.T) {
	for _, kind := range []string{"install", "core"} {
		t.Run(kind, func(t *testing.T) {
			a, svc := testApp(t)
			if kind == "install" {
				svc.installErr, svc.removeErr = errors.New("registration failed"), errors.New("rollback interrupted")
			}
			if err := installTestCore(t.Context(), a, ""); (err != nil) != (kind == "install") {
				t.Fatal(err)
			}
			svc.removeErr = nil
			if kind == "core" {
				stageCoreRecovery(t, a, true, true, false)
			}
			file := filepath.Join(a.Home, kind+"-pending.json")
			changed := append(read(t, file), '\n')
			a.Service = replacingService{svc, func() { write(t, file, changed) }}
			root := filepath.Join(a.Home, "installation")
			before := updateTree(t, root)
			if err := a.recover(t.Context()); err == nil || !bytes.Equal(read(t, file), changed) || !maps.Equal(before, updateTree(t, root)) {
				t.Fatalf("changed record or its recovery files were not preserved: %v", err)
			}
		})
	}
}
