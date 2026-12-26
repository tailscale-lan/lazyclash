package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/store"
)

// A generationChange owns a complete candidate under the instance lock.
// The call site still orders its service, listener, TUN and GEO operations.
type generationChange struct {
	app     *App
	files   generationFiles
	current string
	pending
	owner  string
	raw    []byte
	retain bool
}

func (a *App) stageGeneration(old string, m manifest, cfg []byte, candidate *geoCandidate) (*generationChange, error) {
	base := filepath.Join(a.Home, "installation")
	files, err := a.createGeneration(base, m, cfg)
	if err != nil {
		return nil, err
	}
	// TUN validation can also check the rollback configuration.
	files.NoAssets = candidate != nil && candidate.assetFreeSHA != "" && candidate.assetFreeSHA == digest(cfg)
	return &generationChange{
		app: a, files: files, current: filepath.Join(base, "current"),
		pending: pending{Old: old, New: files.target, NewGuard: files.Guard},
	}, nil
}

func (a *App) stageApply(old string, m manifest, cfg []byte, candidate *geoCandidate) (*generationChange, error) {
	guard, err := a.generationGuard(old)
	if err != nil {
		return nil, err
	}
	tx, err := a.stageGeneration(old, m, cfg, candidate)
	if err != nil {
		return nil, err
	}
	tx.OldGuard = guard
	return tx, nil
}

func (tx *generationChange) journal() string {
	return filepath.Join(tx.app.Home, applyJournalName)
}

func (tx *generationChange) begin() error {
	if err := tx.app.checkGeoUndoDestination(tx.pending); err != nil {
		return err
	}
	if err := tx.app.checkGenerationOwner(tx.Old, ""); err != nil {
		return err
	}
	old, err := installationTree(filepath.Join(filepath.Dir(tx.current), tx.Old))
	if err != nil || generationTreeDigest(old) != tx.OldGuard {
		return errors.Join(err, generationChanged())
	}
	if _, err := tx.candidateTree(); err != nil {
		return err
	}
	raw, err := json.Marshal(tx.pending)
	if err != nil {
		return err
	}
	// A failed invalidation would also block a compensating reload. Do it
	// before creating any obligation to restore the live controller.
	if tx.Active && tx.HotReload {
		tx.reloadRevision, err = tx.app.advanceControllerRevisionLocked()
		if err != nil {
			return err
		}
	}
	if err := store.Replace(tx.journal(), raw, nil, 0600); err != nil {
		return err
	}
	tx.adoptJournal(applyJournalName, raw)
	return nil
}

func (tx *generationChange) adoptJournal(name string, raw []byte) {
	tx.owner, tx.raw, tx.retain = name, raw, true
}

func generationChanged() error {
	return diag.New("diagnostic.recovery.targetChanged", "recovery target changed; refusing to modify")
}

// Long service operations can outlive changes made by another program.
// Recheck the pointer and competing transactions before releasing inputs.
func (a *App) checkGenerationOwner(target, owner string) error {
	current, err := os.Readlink(filepath.Join(a.Home, "installation", "current"))
	if err != nil || current != target {
		return errors.Join(err, generationChanged())
	}
	return a.checkGenerationJournals(owner)
}

func (tx *generationChange) candidateTree() (map[string]string, error) {
	dir := filepath.Join(filepath.Dir(tx.current), tx.New)
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || !os.SameFile(info, tx.files.info) {
		return nil, errors.Join(err, generationChanged())
	}
	tree, err := installationTree(dir)
	if err != nil || generationTreeDigest(tree) != tx.NewGuard {
		return nil, errors.Join(err, generationChanged())
	}
	return tree, nil
}

// Also used for an unchanged effective configuration, which has no journal
// and must not issue service commands or contact the controller.
func (tx *generationChange) publish() error {
	if _, err := tx.candidateTree(); err != nil {
		return err
	}
	if err := tx.app.checkGenerationJournals(tx.owner); err != nil {
		return err
	}
	if tx.raw != nil {
		if _, err := readRecoveryJournal(filepath.Join(tx.app.Home, tx.owner), tx.raw); err != nil {
			return err
		}
	}
	previous := tx.Old
	if tx.Geo != nil {
		previous = geoBarrier(tx.Old)
	}
	if err := store.Switch(tx.current, tx.New, previous); err != nil {
		return err
	}
	tx.retain = true
	return nil
}

// cancelBeforePublish retires only our unchanged journal. Callers must have
// left both the old generation and the running controller untouched.
func (tx *generationChange) cancelBeforePublish() error {
	if err := tx.app.checkGenerationOwner(tx.Old, applyJournalName); err != nil {
		return err
	}
	if err := store.Remove(tx.journal(), tx.raw); err != nil {
		return err
	}
	tx.retain = false
	return nil
}

func (tx *generationChange) restore(ctx context.Context) error {
	if err := tx.app.recoverWithApply(ctx, tx.raw); err != nil {
		return err
	}
	if err := tx.app.checkGenerationOwner(tx.Old, ""); err != nil {
		return err
	}
	tx.retain = false
	return nil
}

func (tx *generationChange) finish(rollback func(error) error) error {
	if err := tx.app.checkGenerationOwner(tx.New, applyJournalName); err != nil {
		return err
	}
	if _, err := tx.candidateTree(); err != nil {
		return err
	}
	if tx.Geo != nil {
		return tx.app.commitGeoJournal(&tx.pending, &tx.raw)
	}
	if err := store.Remove(tx.journal(), tx.raw); err != nil {
		// A failed sync after unlink has no undo record.
		if actual, readErr := store.Read(tx.journal()); readErr == nil && bytes.Equal(actual, tx.raw) {
			return rollback(err)
		}
		return err
	}
	return nil
}

// Rename and journal publication can succeed before a directory sync fails.
// Only discard an unchanged candidate when no recovery input can own it.
// Profile edit journals track build fingerprints, not generation paths.
func (tx *generationChange) discard() {
	if tx.retain {
		return
	}
	dir := filepath.Join(filepath.Dir(tx.current), tx.New)
	_ = removeVerifiedFiles(dir, removalIdentity(tx.files.info), "", func(tree map[string]string) error {
		if generationTreeDigest(tree) != tx.NewGuard {
			return generationChanged()
		}
		return tx.app.checkGenerationOwner(tx.Old, "")
	})
}
