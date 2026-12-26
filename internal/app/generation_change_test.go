package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func (a *App) writeGeneration(base string, m manifest, config []byte) (string, error) {
	files, err := a.createGeneration(base, m, config)
	return files.target, err
}

func stageFixtureGeneration(t *testing.T, a *App) *generationChange {
	t.Helper()
	m, old, err := a.load()
	testutil.NoError(t, err)
	_, config, _ := a.paths()
	tx, err := a.stageApply(old, m, read(t, config), nil)
	testutil.NoError(t, err)
	return tx
}

func TestVerifiedCleanupKeepsFilesReplacedAfterInspection(t *testing.T) {
	for _, change := range []string{"root", "child", "edited"} {
		t.Run(change, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "candidate")
			testutil.NoError(t, os.Mkdir(dir, 0700))
			info, err := os.Lstat(dir)
			testutil.NoError(t, err)
			file := filepath.Join(dir, "config.yaml")
			write(t, file, []byte("before"))
			err = removeVerifiedFiles(dir, removalIdentity(info), "", func(tree map[string]string) error {
				if tree["config.yaml"] != "file:"+digest([]byte("before")) {
					t.Fatal("expected original bytes")
				}
				switch change {
				case "root":
					testutil.NoError(t, os.Rename(dir, dir+".old"))
					testutil.NoError(t, os.Mkdir(dir, 0700))
				case "child":
					testutil.NoError(t, os.Rename(file, file+".old"))
				}
				write(t, file, []byte("replacement"))
				return nil
			})
			if err == nil || string(read(t, file)) != "replacement" {
				t.Fatal("removed a replacement")
			}
			if change == "root" {
				read(t, filepath.Join(dir+".old", "config.yaml"))
			}
		})
	}
}

func TestGenerationDiscardRequiresUnpublishedOriginalCandidate(t *testing.T) {
	for _, change := range []string{"unused", "edited", "extra file", "replaced", "current changed", "current missing",
		"apply-pending.json", "core-pending.json", "install-pending.json", removalJournalName, profileEditJournalName} {
		t.Run(change, func(t *testing.T) {
			a, _ := installedApp(t)
			tx := stageFixtureGeneration(t, a)
			dir := filepath.Join(a.Home, "installation", tx.New)
			switch change {
			case "unused":
			case "edited":
				write(t, filepath.Join(dir, "config.yaml"), []byte("my config\n"))
			case "extra file":
				write(t, filepath.Join(dir, "keep"), []byte("local data"))
			case "replaced":
				testutil.NoError(t, os.Rename(dir, dir+".original"))
				testutil.NoError(t, os.Mkdir(dir, 0700))
				for _, file := range []string{"manifest.json", "config.yaml"} {
					write(t, filepath.Join(dir, file), read(t, filepath.Join(dir+".original", file)))
				}
			case "current changed":
				testutil.NoError(t, store.Switch(tx.current, tx.New, tx.Old))
			case "current missing":
				testutil.NoError(t, os.Remove(tx.current))
			default:
				write(t, filepath.Join(a.Home, change), []byte("{}"))
			}
			tx.discard()
			if change == "unused" || change == profileEditJournalName {
				assertMissing(t, dir)
			} else if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err != nil {
				t.Fatal("lost a changed or referenced generation", err)
			}
		})
	}
}

func TestGenerationDiskOnlyPublishKeepsNewTargetOnSyncFailure(t *testing.T) {
	a, s := installedApp(t)
	m, old, err := a.load()
	testutil.NoError(t, err)
	_, config, _ := a.paths()
	tx, err := a.stageGeneration(old, m, read(t, config), nil)
	testutil.NoError(t, err)
	base := filepath.Dir(tx.current)
	denyJournalSync(t, base)
	if err := tx.publish(); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("expected a sync failure after rename, got %v", err)
	}
	tx.discard()
	testutil.NoError(t, os.Chmod(base, 0700))
	if _, current, err := a.load(); err != nil || current != tx.New || len(s.actions) != 0 {
		t.Fatal("published generation was lost after sync failure", current, err)
	}
	assertMissing(t, tx.journal())
}

func TestGenerationRollbackDoesNotConsumeReplacedJournal(t *testing.T) {
	a, base := installedApp(t)
	s := attachTUN(t, a, base)
	path := filepath.Join(a.Home, "apply-pending.json")
	var changed []byte
	failure := errors.New("rejected policy")
	s.policyHook = func(enabled bool) error {
		if enabled {
			changed = append(read(t, path), '\n')
			write(t, path, changed)
			return failure
		}
		return nil
	}
	if err := a.SetTUN(t.Context(), true); !errors.Is(err, failure) {
		t.Fatal("unexpected publication result", err)
	}
	if !bytes.Equal(read(t, path), changed) || len(s.actions) != 0 || s.policy {
		t.Fatal("live rollback consumed another writer's journal")
	}
	if err := a.recover(t.Context()); err != nil {
		t.Fatal("independent recovery lost an input", err)
	}
}

func TestGenerationPublishDetectsCandidateChangedDuringPolicyUpdate(t *testing.T) {
	a, base := installedApp(t)
	s := attachTUN(t, a, base)
	path := filepath.Join(a.Home, "apply-pending.json")
	var p pending
	var config string
	s.policyHook = func(enabled bool) error {
		testutil.NoError(t, json.Unmarshal(read(t, path), &p))
		config = filepath.Join(a.Home, "installation", p.New, "config.yaml")
		write(t, config, []byte("local changes"))
		return nil
	}
	if err := a.SetTUN(t.Context(), true); err == nil {
		t.Fatal("published a modified candidate")
	}
	if _, current, err := a.load(); err != nil || current != p.Old {
		t.Fatal("changed current despite candidate mutation", err)
	}
	if string(read(t, config)) != "local changes" || len(read(t, path)) == 0 {
		t.Fatal("lost local changes or recovery evidence")
	}
}

func TestGenerationBeginRequiresUnchangedRollbackTarget(t *testing.T) {
	a, _ := installedApp(t)
	tx := stageFixtureGeneration(t, a)
	defer tx.discard()
	write(t, filepath.Join(a.Home, "installation", tx.Old, "extra"), []byte("local data"))
	if err := tx.begin(); err == nil {
		t.Fatal("installed journal after the rollback generation changed")
	}
	assertMissing(t, tx.journal())
}

func TestGenerationCoreRollbackChecksOwnershipBeforeCleanup(t *testing.T) {
	for _, when := range []string{"other pending", "pointer during restart", "apply during restart", "backup during restart"} {
		t.Run(when, func(t *testing.T) {
			a, s := updateFixture(t, testMihomoVersion)
			j := stageCoreRecovery(t, a, true, true, false)
			j.Restart = true
			raw, err := json.Marshal(j)
			testutil.NoError(t, err)
			journal := filepath.Join(a.Home, "core-pending.json")
			write(t, journal, raw)
			base := filepath.Join(a.Home, "installation")
			backup := filepath.Join(base, j.Backup)
			writeOther := func() {
				p, _ := json.Marshal(pending{Old: j.Old, New: j.New})
				write(t, filepath.Join(a.Home, "apply-pending.json"), p)
			}
			if when == "other pending" {
				writeOther()
			}
			var triggered bool
			s.actionHook = func(ctx context.Context, action string) error {
				if action != "restart" && action != "start" {
					return nil
				}
				triggered = true
				switch when {
				case "pointer during restart":
					return store.Switch(filepath.Join(base, "current"), j.New, j.Old)
				case "apply during restart":
					writeOther()
				case "backup during restart":
					testutil.NoError(t, os.Rename(backup, backup+".saved"))
					write(t, backup, []byte("keep me"))
				}
				return ctx.Err()
			}
			if err := a.recoverCore(t.Context(), raw); err == nil {
				t.Fatal("recovery removed inputs after an ownership change")
			}
			if triggered != (when != "other pending") {
				t.Fatalf("unexpected service actions: %v", s.actions)
			}
			for _, path := range []string{journal, backup, filepath.Join(base, j.New, "manifest.json")} {
				if _, err := os.Stat(path); err != nil {
					t.Fatal("lost a recovery input", err)
				}
			}
		})
	}
}

func TestGenerationFinishRequiresPublishedTarget(t *testing.T) {
	a, _ := installedApp(t)
	tx := stageFixtureGeneration(t, a)
	defer tx.discard()
	testutil.NoError(t, tx.begin())
	testutil.NoError(t, tx.publish())
	testutil.NoError(t, store.Switch(tx.current, tx.Old, tx.New))
	if err := tx.finish(func(cause error) error { t.Fatal("unexpected rollback", cause); return cause }); err == nil {
		t.Fatal("confirmed a target that was no longer current")
	}
	if !bytes.Equal(read(t, tx.journal()), tx.raw) {
		t.Fatal("discarded evidence of the interrupted switch")
	}
}

func TestGenerationGeoCleanupRequiresOriginalJournal(t *testing.T) {
	a, _ := installedApp(t)
	tx := stageFixtureGeneration(t, a)
	tx.Geo = &geoTransition{}
	undo := a.geoUndoDirectory(tx.pending)
	testutil.NoError(t, os.Mkdir(undo, 0700))
	asset := filepath.Join(undo, "GeoSite.dat")
	write(t, asset, []byte("protected backup"))
	raw, err := json.Marshal(tx.pending)
	testutil.NoError(t, err)
	replacement := append(bytes.Clone(raw), '\n')
	write(t, tx.journal(), replacement)
	if err := a.finishGeoJournal(tx.pending, raw); err == nil {
		t.Fatal("accepted a replaced journal")
	}
	if !bytes.Equal(read(t, tx.journal()), replacement) || string(read(t, asset)) != "protected backup" {
		t.Fatal("lost the competing journal or its backup")
	}
}
