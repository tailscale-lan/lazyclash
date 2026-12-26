package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unicode/utf8"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
)

const (
	removalJournalName = "remove-pending.json"
	removingService    = "service"
	detachingFiles     = "detach"
	removingFiles      = "files"
	orphanRegistration = "registration-only" // never a valid installation ID
)

// The receipt contains hashes and file identities only. In particular it
// must never duplicate a manifest, proxy credentials or a subscription.
type removalJournal struct {
	ID, Home, Service, Backend, Scope, Binding string
	Registration                               service.Registration
	Root, Socket                               string
	Tree                                       map[string]string
	RuntimeSHA, StopSHA                        string
	Phase, Checksum                            string
}

func removalChanged() error {
	return diag.New("diagnostic.removal.registrationChanged", "service registration changed during removal; preserving the installation")
}

func removalFilesChanged() error {
	return diag.New("diagnostic.removal.filesChanged", "core manager registration removed, but installation files changed; files preserved for manual cleanup")
}

func removalIdentity(info os.FileInfo) string {
	if info == nil {
		return ""
	}
	st := info.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%x:%x", st.Dev, st.Ino)
}

func removalDigest(raw []byte) string {
	if raw == nil {
		return ""
	}
	return digest(raw)
}

func (a *App) prepareRemoval(ctx context.Context, m manifest, registration service.Registration) (removalJournal, error) {
	var j removalJournal
	if !service.ValidInstanceID(m.ID) || !utf8.ValidString(a.Home+a.Name+a.userBinding+registration.Path) {
		return j, removalChanged()
	}
	_, runtimeRaw, err := a.loadRuntimeRecord(m)
	if err != nil {
		return j, err
	}
	stop, err := a.stopIntent()
	if err != nil {
		return j, err
	}
	root, err := os.Lstat(filepath.Join(a.Home, "installation"))
	if err != nil {
		return j, err
	}
	socket, err := a.inspectControlSocket(ctx, false)
	if err != nil {
		return j, diag.New("diagnostic.removal.unsafe", "installation cannot be safely removed: %w", err)
	}
	tree, err := a.removalTree(m, socket)
	if err != nil {
		return j, diag.New("diagnostic.removal.unsafe", "installation cannot be safely removed: %w", err)
	}
	for name := range tree {
		if !utf8.ValidString(name) {
			return j, removalFilesChanged()
		}
	}
	j = removalJournal{
		ID: m.ID, Home: a.Home, Service: a.Name, Backend: m.Backend, Scope: a.serviceCapabilities().Scope,
		Binding: a.userBinding, Registration: registration, Root: removalIdentity(root),
		Socket: removalIdentity(socket), Tree: tree, RuntimeSHA: removalDigest(runtimeRaw),
		StopSHA: removalDigest(stop), Phase: removingService,
	}
	if _, err := os.Lstat(j.retiredPath()); !errors.Is(err, os.ErrNotExist) {
		return j, errors.Join(err, removalChanged())
	}
	return j, nil
}

func (j removalJournal) encode() []byte {
	j.Checksum = ""
	raw, _ := json.Marshal(j)
	j.Checksum = digest(raw)
	raw, _ = json.Marshal(j)
	return raw
}

func (a *App) saveRemoval(j removalJournal, old []byte) ([]byte, error) {
	raw := j.encode()
	return raw, store.ReplaceWithLimit(filepath.Join(a.Home, removalJournalName), raw, old, 0600, store.MaxReadSize)
}

// Without a manifest no installation tree or runtime record can be attributed
// to the unit. Only the independently verified stop marker may be retired.
func (a *App) checkOrphanPaths(j removalJournal) error {
	for _, path := range []string{filepath.Join(a.Home, "installation"), j.retiredPath(), filepath.Join(a.Home, "runtime-state.json")} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return errors.Join(err, removalChanged())
		}
	}
	return nil
}

func (a *App) pendingRemoval() (removalJournal, []byte, error) {
	var j removalJournal
	raw, err := store.Read(filepath.Join(a.Home, removalJournalName))
	if errors.Is(err, os.ErrNotExist) {
		return j, nil, nil
	}
	if err != nil {
		return j, nil, err
	}
	if json.Unmarshal(raw, &j) != nil || !bytes.Equal(raw, j.encode()) ||
		j.Home != a.Home || j.Service != a.Name ||
		j.Scope != a.serviceCapabilities().Scope || j.Binding != a.userBinding ||
		j.Registration.Identity == "" ||
		(j.Phase != removingService && j.Phase != detachingFiles && j.Phase != removingFiles) {
		return j, nil, removalChanged()
	}
	if j.ID == orphanRegistration {
		if j.Binding == "" || j.Scope != "user" || j.Backend != service.SystemdBackend || j.Backend != a.backendName() ||
			j.Root != "" || j.Socket != "" || j.Tree != nil || j.RuntimeSHA != "" || j.Phase == detachingFiles {
			return j, nil, removalChanged()
		}
		if err := a.checkOrphanPaths(j); err != nil {
			return j, nil, err
		}
	} else if !service.ValidInstanceID(j.ID) || j.Root == "" || j.Tree["."] != "directory" {
		return j, nil, removalChanged()
	}
	if pending, err := a.hasRecoveryJournalExcept(removalJournalName); err != nil || pending {
		return j, nil, errors.Join(err, removalChanged())
	}
	return j, raw, a.requireService()
}

// A crash before unlink leaves the original registration in place. Its
// process may have been started externally and changed runtime files. Only
// cancel our own pending intent, never unregister a service on recovery.
func (a *App) cancelRegisteredRemoval(j removalJournal, raw []byte) error {
	if j.Phase != removingService || j.Backend != a.backendName() {
		return removalChanged()
	}
	if j.ID != orphanRegistration {
		base := filepath.Join(a.Home, "installation")
		info, err := os.Lstat(base)
		if err != nil || !info.IsDir() || removalIdentity(info) != j.Root {
			return errors.Join(err, removalChanged())
		}
		record, err := service.ReadInstance(base)
		if err != nil || record.ID != j.ID || record.Backend != j.Backend {
			return errors.Join(err, removalChanged())
		}
	}
	if current, err := a.Service.Registration(); err != nil || current != j.Registration {
		return errors.Join(err, removalChanged())
	}
	return store.Remove(filepath.Join(a.Home, removalJournalName), raw)
}

// Only a managing operation holding both the account and home locks may
// finish an interrupted unlink and release the binding.
func (a *App) recoverRemovalLocked(ctx context.Context) (string, error) {
	j, raw, err := a.pendingRemoval()
	if err != nil || raw == nil {
		return "", err
	}
	// After detach, New chooses the current init system. A previously
	// installed manager may differ. Verify both are free, using the old
	// manager for cleanup only, without changing the next install's policy.
	if j.Backend != a.backendName() {
		if _, err := os.Lstat(filepath.Join(a.Home, "installation")); j.Phase == removingService || !errors.Is(err, os.ErrNotExist) {
			return "", removalChanged()
		}
		if err := a.Service.Available(ctx); err != nil {
			return "", err
		}
		original, err := managerForBackend(a.Home, a.Name, j.Backend)
		if err != nil {
			return "", err
		}
		owner := &App{Home: a.Home, Name: a.Name, userBinding: a.userBinding, Service: original}
		if owner.serviceCapabilities().Scope != j.Scope {
			return "", removalChanged()
		}
		return j.ID, owner.finishRemoval(ctx, j, raw)
	}
	if j.Phase == removingService {
		registration, err := a.Service.Registration()
		if err != nil || registration.Path != j.Registration.Path {
			return "", errors.Join(err, removalChanged())
		}
		if registration.Identity != "" {
			return "", a.cancelRegisteredRemoval(j, raw)
		}
		if j.ID != orphanRegistration {
			m, _, err := a.load()
			if err != nil || m.ID != j.ID {
				return "", errors.Join(err, removalFilesChanged())
			}
			observed, err := a.prepareRemoval(ctx, m, j.Registration)
			if err != nil || !bytes.Equal(raw, observed.encode()) {
				return "", errors.Join(err, removalFilesChanged())
			}
		}
		if reloader, ok := a.Service.(interface{ ReloadRemoved(context.Context) error }); ok {
			if err := reloader.ReloadRemoved(ctx); err != nil {
				return "", err
			}
		}
	}
	return j.ID, a.finishRemoval(ctx, j, raw)
}

func (a *App) unregisterAndRetire(ctx context.Context, j removalJournal, raw []byte) error {
	if current, err := a.Service.Registration(); err != nil || current != j.Registration {
		return errors.Join(err, removalChanged())
	}
	if _, err := readRecoveryJournal(filepath.Join(a.Home, removalJournalName), raw); err != nil {
		return err
	}
	bin, config, data := a.paths()
	if err := a.Service.RemoveRegistered(ctx, bin, config, data, j.Registration); err != nil {
		return err
	}
	// Don't let a closing UI abandon the already unregistered installation.
	cleanup, cancel := cleanupContext()
	defer cancel()
	return a.finishRemoval(cleanup, j, raw)
}

func (a *App) finishRemoval(ctx context.Context, j removalJournal, raw []byte) error {
	if err := a.Service.VerifyRemoved(ctx); err != nil {
		return err
	}
	if err := a.checkRemovalReceipt(j, raw); err != nil {
		return err
	}
	if _, _, err := a.removalState(j); err != nil {
		return err
	}
	if j.Phase == removingService {
		j.Phase = detachingFiles
		if j.ID == orphanRegistration {
			j.Phase = removingFiles
		}
		var err error
		raw, err = a.saveRemoval(j, raw)
		if err != nil {
			return err
		}
	}
	return a.retireInstallation(ctx, j, raw)
}

// Check all surviving state before removing any one record. A retry may
// encounter a file that was already unlinked before a directory sync failed.
func (a *App) removalState(j removalJournal) (stop, runtime []byte, err error) {
	stop, err = a.stopIntent()
	if err != nil || (stop != nil || j.Phase != removingFiles) && removalDigest(stop) != j.StopSHA {
		return nil, nil, errors.Join(err, removalChanged())
	}
	runtime, err = store.Read(filepath.Join(a.Home, "runtime-state.json"))
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err != nil || (runtime != nil || stop != nil || j.Phase != removingFiles) && removalDigest(runtime) != j.RuntimeSHA {
		return nil, nil, errors.Join(err, diag.New("diagnostic.removal.runtimeChanged", "core manager registration removed, but runtime state changed; installation preserved for manual cleanup"))
	}
	return stop, runtime, nil
}
