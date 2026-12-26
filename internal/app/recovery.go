package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/service/tun"
	"github.com/nelvko/lazyclash/internal/store"
)

type installJournal struct {
	manifest
	Tree map[string]string `json:"tree"`
}

type reloadProcess struct {
	PID     int    `json:"pid"`
	Started uint64 `json:"started"`
}

type pending struct {
	PreviousTerminalDefault *bool `json:"previous_terminal_default,omitempty"`

	Geo                *geoTransition `json:"geo,omitempty"`
	Reloading          *reloadProcess `json:"reloading,omitempty"`
	ModePatch          bool           `json:"mode_patch,omitempty"`
	ListenerPatch      bool           `json:"listener_patch,omitempty"`
	HotReload          bool           `json:"hot_reload,omitempty"`
	TUNChange          *tunTransition `json:"tun_change,omitempty"`
	Old, New           string
	Active             bool
	OldGuard, NewGuard string `json:",omitempty"`

	// A forward reload consumes this once. Recovery must obtain its own revision.
	reloadRevision string
}

func cleanupContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 20*time.Second)
}

const (
	applyJournalName   = "apply-pending.json"
	coreJournalName    = "core-pending.json"
	installJournalName = "install-pending.json"
)

// Read-only observers must leave interrupted transactions for a managing process.
func (a *App) hasRecoveryJournal() (bool, error) {
	return a.hasRecoveryJournalExcept("")
}

func (a *App) hasRecoveryJournalExcept(owner string) (bool, error) {
	if pending, err := a.hasGenerationJournalExcept(owner); err != nil || pending {
		return pending, err
	}
	return a.journalExists(owner, profileEditJournalName, profileSourceEditJournalName)
}

func (a *App) hasGenerationJournalExcept(owner string) (bool, error) {
	return a.journalExists(owner, coreJournalName, applyJournalName, installJournalName, removalJournalName)
}

func (a *App) journalExists(owner string, names ...string) (bool, error) {
	for _, name := range names {
		if name == owner {
			continue
		}
		if _, err := os.Lstat(filepath.Join(a.Home, name)); err == nil {
			return true, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}
	return false, nil
}

func (a *App) checkGenerationJournals(owner string) error {
	if pending, err := a.hasGenerationJournalExcept(owner); err != nil || pending {
		return errors.Join(err, generationChanged())
	}
	return nil
}

func (a *App) recover(ctx context.Context) error {
	return a.recoverWithApply(ctx, nil)
}

func (a *App) recoverWithApply(ctx context.Context, expected []byte) error {
	if b, ok := a.Service.(interface{ Recover(context.Context) error }); ok {
		if err := b.Recover(ctx); err != nil {
			return err
		}
	}
	if err := a.recoverGenerations(ctx, expected); err != nil {
		return err
	}
	if err := a.recoverProfileEdit(); err != nil {
		return err
	}
	return a.recoverProfileSourceEdit()
}

func (a *App) recoverGenerations(ctx context.Context, expected []byte) error {
	if expected == nil {
		if err := a.recoverCore(ctx, nil); err != nil {
			return err
		}
	}
	// A pending apply is always rolled back after interruption. The old complete
	// generation remains available until the new service has passed readiness.
	path := filepath.Join(a.Home, applyJournalName)
	raw, err := readRecoveryJournal(path, expected)
	if expected == nil && errors.Is(err, os.ErrNotExist) {
		return a.recoverInstall(ctx, nil)
	}
	if err != nil {
		return err
	}
	if err := a.checkGenerationJournals(applyJournalName); err != nil {
		return err
	}
	var p pending
	if json.Unmarshal(raw, &p) != nil || !generationName.MatchString(p.Old) || !generationName.MatchString(p.New) {
		return diag.New("diagnostic.recovery.invalidJournal", "invalid recovery journal; manual inspection required")
	}
	if err := a.requireService(); err != nil {
		return err
	}
	current := filepath.Join(a.Home, "installation", "current")
	target, err := os.Readlink(current)
	if err != nil {
		return err
	}
	if p.Geo != nil && (!p.Geo.valid() || p.HotReload || p.TUNChange != nil || p.OldGuard == "" || p.NewGuard == "") {
		return errors.New("invalid GEO recovery journal")
	}
	barrier := p.Geo != nil && target == geoBarrier(p.Old)
	if !barrier && target != p.Old && target != p.New {
		return diag.New("diagnostic.recovery.targetChanged", "recovery target changed; refusing to modify")
	}
	if p.Reloading != nil && (!p.HotReload || p.Reloading.PID < 0) {
		return diag.New("diagnostic.recovery.invalidJournal", "invalid recovery journal; manual inspection required")
	}
	if (p.ListenerPatch || p.ModePatch) && (!p.HotReload || !p.Active || p.ListenerPatch && p.ModePatch) {
		return diag.New("diagnostic.recovery.invalidJournal", "invalid recovery journal; manual inspection required")
	}
	if p.HotReload && (p.OldGuard == "" || p.NewGuard == "") {
		return diag.New("diagnostic.recovery.invalidJournal", "invalid recovery journal; manual inspection required")
	}
	if p.PreviousTerminalDefault != nil && (p.TUNChange != nil || p.OldGuard == "" || p.NewGuard == "") {
		return diag.New("diagnostic.recovery.invalidJournal", "invalid recovery journal; manual inspection required")
	}
	if p.TUNChange != nil && (!p.HotReload || p.ListenerPatch || p.ModePatch || !tun.ValidOperation(p.TUNChange.Operation) || p.OldGuard == "" || p.NewGuard == "") {
		return errors.New("TUN recovery requires guarded generations")
	}
	if p.OldGuard != "" || p.NewGuard != "" {
		if len(p.OldGuard) != 64 || len(p.NewGuard) != 64 || p.Old == p.New {
			return diag.New("diagnostic.recovery.guardedJournal", "invalid guarded recovery journal; manual inspection required")
		}
		// The startup barrier cannot be traversed. Check the exact guarded
		// generation and binary that recovery will restore in that case.
		loaded := target
		if barrier {
			loaded = p.Old
		}
		loadedManifest, _, err := a.loadGeneration(loaded)
		if err != nil {
			return diag.New("diagnostic.recovery.installationChanged", "recovery installation changed; preserving files and journal: %w", err)
		}
		if change := p.TUNChange; change != nil {
			// Both policies must come from verified generations before the
			// journal can restore the previous network session.
			other, expected, alternate := p.New, change.Old, change.New
			if loaded == p.New {
				other, expected, alternate = p.Old, change.New, change.Old
			}
			second, _, err := a.loadGeneration(other)
			if err != nil || change.Old == change.New || loadedManifest.TUN != expected || second.TUN != alternate {
				return errors.New("invalid TUN transition")
			}
		}
		for target, expected := range map[string]string{p.Old: p.OldGuard, p.New: p.NewGuard} {
			actual, err := a.generationGuard(target)
			if err != nil || actual != expected {
				return diag.New("diagnostic.recovery.generationChanged", "recovery generation changed; preserving files and journal for manual inspection")
			}
		}
		if err := a.verifyService(ctx); err != nil {
			return err
		}
	}
	if p.Geo != nil {
		if p.Geo.Committed {
			if target != p.New {
				return errors.New("committed GEO configuration was modified")
			}
			return a.finishGeoJournal(p, raw)
		}
		// No fence or live write preceded failure during backup. In particular
		// do not restart a core that is concurrently completing its own update.
		if !p.Geo.Ready && target == p.Old {
			if !p.Geo.BackupReady || !p.Active {
				return a.finishGeoJournal(p, raw)
			}
			currentStatus, err := a.Service.Inspect(ctx)
			if err != nil {
				return err
			}
			if currentStatus.Active {
				oldManifest, _, err := a.loadGeneration(p.Old)
				if err != nil {
					return err
				}
				if a.waitReady(ctx, oldManifest) == nil {
					return a.finishGeoJournal(p, raw)
				}
			}
		}
		if err := a.restoreGeo(ctx, p, current, target, false); err != nil {
			return err
		}
		target = p.Old
	}
	if target == p.New {
		if err := store.Switch(current, p.Old, p.New); err != nil {
			return err
		}
	} else if target != p.Old {
		return diag.New("diagnostic.recovery.targetChanged", "recovery target changed; refusing to modify")
	}
	m, _, err := a.load()
	if err != nil {
		return err
	}
	stopped, err := a.stopIntent()
	if err != nil {
		return err
	}
	intent, _, err := a.loadRuntimeRecord(m)
	if err != nil && stopped == nil {
		return err
	}
	if p.HotReload {
		if err := a.restoreHotProfile(ctx, m, &p, &raw, stopped != nil || (intent.Desired.Known && !intent.Desired.Running)); err != nil {
			return err
		}
	} else if stopped == nil && p.Active && (!intent.Desired.Known || intent.Desired.Running) {
		readyErr := a.restartReady(ctx, m)
		if readyErr != nil && p.Geo != nil {
			readyErr = a.retryGeoStartLimit(ctx, m, readyErr)
		}
		if readyErr != nil && p.Geo != nil && p.Geo.BackupReady && !p.Geo.Ready {
			readyErr = a.retryGeoBackup(ctx, p, current, m, readyErr)
		}
		if readyErr != nil {
			return diag.New("diagnostic.recovery.serviceFailed", "configuration restored but service recovery failed: %w", readyErr)
		}
	}
	if err := a.saveTerminalDefaultLocked(ctx, p.PreviousTerminalDefault); err != nil {
		return err
	}
	if p.Geo != nil {
		return a.finishGeoJournal(p, raw)
	}
	if err := a.checkGenerationOwner(p.Old, applyJournalName); err != nil {
		return err
	}
	return store.Remove(path, raw)
}

func (a *App) retryGeoStartLimit(ctx context.Context, m manifest, readyErr error) error {
	// A boot attempt while the pointer was fenced can exhaust the start
	// limit. Only a failed, loaded unit needs reset-failed.
	status, inspectErr := a.Service.Inspect(ctx)
	if inspectErr == nil && status.State == "failed" && status.Result == "start-limit-hit" {
		if s, ok := a.Service.(startLimitResetter); ok {
			bin, config, data := a.paths()
			if err := s.ResetFailedOwned(ctx, bin, config, data); err != nil {
				return errors.Join(readyErr, err)
			}
			readyErr = a.restartReady(ctx, m)
		}
	}
	return readyErr
}

// A live transaction knows the exact bytes it published. Only independent
// recovery may discover a journal without an expected value.
func readRecoveryJournal(path string, expected []byte) ([]byte, error) {
	raw, err := store.Read(path)
	if err == nil && expected != nil && !bytes.Equal(raw, expected) {
		return nil, diag.New("diagnostic.recovery.targetChanged", "recovery target changed; refusing to modify")
	}
	return raw, err
}

func (a *App) recoverInstall(ctx context.Context, expected []byte) error {
	path := filepath.Join(a.Home, installJournalName)
	raw, err := readRecoveryJournal(path, expected)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var journal installJournal
	if json.Unmarshal(raw, &journal) != nil || journal.ID == "" || journal.Service != a.Name || len(journal.Tree) == 0 {
		return diag.New("diagnostic.recovery.invalidInstallationJournal", "invalid installation recovery journal")
	}
	m := journal.manifest
	if err := a.requireService(); err != nil {
		return err
	}
	bin, config, data := a.paths()
	if _, err := os.Lstat(filepath.Join(a.Home, "installation")); err == nil {
		current, _, err := a.load()
		if err != nil || current.ID != m.ID || current.Backend != m.Backend {
			return diag.New("diagnostic.recovery.interruptedChanged", "interrupted installation changed; refusing to remove files")
		}
		tree, err := installationTree(filepath.Join(a.Home, "installation"))
		if err != nil || !maps.Equal(tree, journal.Tree) {
			return diag.New("diagnostic.recovery.interruptedFiles", "interrupted installation contains changed or additional files; preserving files for manual inspection")
		}
		if err := a.Service.RemoveOwned(ctx, bin, config, data); err != nil {
			return diag.New("diagnostic.recovery.rollback", "installation rollback: %w", err)
		}
		if _, err := readRecoveryJournal(path, raw); err != nil {
			return err
		}
		if err := os.RemoveAll(filepath.Join(a.Home, "installation")); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	err = store.Remove(path, raw)
	if err != nil {
		// Once unlinked there is no journal to retry releasing the binding.
		if _, statErr := os.Lstat(path); !errors.Is(statErr, os.ErrNotExist) {
			return err
		}
	}
	return errors.Join(err, a.releaseUserInstance())
}
