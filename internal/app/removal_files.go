package app

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/store"
)

func (j removalJournal) retiredPath() string {
	// Keep the renamed path shorter than "installation" so that the
	// control socket can still be probed at the Unix path length limit.
	return filepath.Join(j.Home, ".removing")
}

// Never leave a partially deleted installation where a new App will try to
// read its manager identity. Only a private, detached tree may be incomplete.
func (a *App) retireInstallation(ctx context.Context, j removalJournal, raw []byte) error {
	base := filepath.Join(a.Home, "installation")
	retired := j.retiredPath()
	if info, err := os.Lstat(base); err == nil {
		if j.Phase != detachingFiles || !info.IsDir() || removalIdentity(info) != j.Root {
			return removalFilesChanged()
		}
		if _, err := os.Lstat(retired); !errors.Is(err, os.ErrNotExist) {
			return errors.Join(err, removalFilesChanged())
		}
		socket, err := a.inspectControlSocket(ctx, false)
		if err != nil || removalIdentity(socket) != j.Socket {
			return errors.Join(err, removalFilesChanged())
		}
		tree, err := installationTreeWithSocket(base, socket)
		if err != nil || !maps.Equal(tree, j.Tree) {
			return errors.Join(err, removalFilesChanged())
		}
		if err := a.checkRemovalReceipt(j, raw); err != nil {
			return err
		}
		if _, _, err := a.removalState(j); err != nil {
			return err
		}
		if err := os.Rename(base, retired); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := store.SyncDir(a.Home); err != nil {
		return err
	}
	remaining, err := a.remainingFiles(ctx, j)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(base); !errors.Is(err, os.ErrNotExist) {
		return errors.Join(err, removalFilesChanged())
	}
	if err := a.checkRemovalReceipt(j, raw); err != nil {
		return err
	}
	stop, runtime, err := a.removalState(j)
	if err != nil {
		return err
	}
	// A detached tree must be complete until both state records are
	// cleared. A missing subtree is possible only during file cleanup.
	if j.Phase == detachingFiles || stop != nil || runtime != nil {
		if !maps.Equal(remaining, j.Tree) {
			return removalFilesChanged()
		}
	}
	if j.Phase == detachingFiles {
		j.Phase = removingFiles
		raw, err = a.saveRemoval(j, raw)
		if err != nil {
			return err
		}
	}
	if stop != nil {
		if err := store.Remove(filepath.Join(a.Home, "stop-intent.json"), stop); err != nil {
			return diag.New("diagnostic.removal.stopIntentCleanup", "core manager registration removed, but saved stop intent needs manual cleanup: %w", err)
		}
	}
	if runtime != nil {
		if err := store.Remove(filepath.Join(a.Home, "runtime-state.json"), runtime); err != nil {
			return diag.New("diagnostic.removal.runtimeCleanup", "core manager registration removed, but runtime state needs manual cleanup: %w", err)
		}
	}
	if len(remaining) > 0 {
		if err := a.verifyDetached(j, raw); err != nil {
			return err
		}
		err := removeVerifiedFiles(retired, j.Root, j.Socket, func(tree map[string]string) error {
			if !maps.Equal(remaining, tree) {
				return removalFilesChanged()
			}
			return nil
		})
		if err != nil {
			return diag.New("diagnostic.removal.installationCleanup", "core manager registration removed, but installation files need manual cleanup: %w", err)
		}
	}
	if err := store.SyncDir(a.Home); err != nil {
		return diag.New("diagnostic.removal.sync", "core removed, but syncing the data directory failed: %w", err)
	}
	if _, err := os.Lstat(retired); !errors.Is(err, os.ErrNotExist) {
		return errors.Join(err, removalFilesChanged())
	}
	if err := a.verifyDetached(j, raw); err != nil {
		return err
	}
	if err := a.releaseUserInstance(); err != nil {
		return err
	}
	return store.Remove(filepath.Join(a.Home, removalJournalName), raw)
}

func (a *App) verifyDetached(j removalJournal, raw []byte) error {
	for _, name := range []string{"installation", "stop-intent.json", "runtime-state.json"} {
		if _, err := os.Lstat(filepath.Join(a.Home, name)); !errors.Is(err, os.ErrNotExist) {
			return errors.Join(err, removalFilesChanged())
		}
	}
	return a.checkRemovalReceipt(j, raw)
}

func (a *App) checkRemovalReceipt(j removalJournal, raw []byte) error {
	if _, err := readRecoveryJournal(filepath.Join(a.Home, removalJournalName), raw); err != nil {
		return err
	}
	if a.userBinding != "" {
		home, err := a.registeredUserHome()
		if err != nil {
			return err
		}
		// The binding is released after the last file but before the journal.
		if home == "" {
			if _, err := os.Lstat(j.retiredPath()); j.Phase != removingFiles || !errors.Is(err, os.ErrNotExist) {
				return errors.Join(err, removalChanged())
			}
		}
	}
	current, err := a.Service.Registration()
	if err != nil || current.Path != j.Registration.Path || current.Identity != "" {
		return errors.Join(err, removalChanged())
	}
	return nil
}

func (a *App) remainingFiles(ctx context.Context, j removalJournal) (map[string]string, error) {
	dir := j.retiredPath()
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.IsDir() || removalIdentity(info) != j.Root {
		return nil, errors.Join(err, removalFilesChanged())
	}
	var socket os.FileInfo
	if j.Socket != "" {
		path := filepath.Join(dir, "runtime", mihomo.ControlSocketName)
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			socket, err = a.inspectSocketAt(ctx, path, false)
			if err != nil || removalIdentity(socket) != j.Socket {
				return nil, errors.Join(err, removalFilesChanged())
			}
		}
	}
	tree, err := installationTreeWithSocket(dir, socket)
	if err != nil {
		return nil, err
	}
	for name, value := range tree {
		if j.Tree[name] != value {
			return nil, removalFilesChanged()
		}
	}
	return tree, nil
}
