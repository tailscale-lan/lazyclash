package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
)

// RemoveCore stops and unregisters the owned core. Profiles, subscription
// sources and preferences remain available for a later installation.
func (a *App) RemoveCore(ctx context.Context) error {
	return a.removeCore(ctx, nil)
}

// RemoveInstalledCore removes the installation shown when the user reviewed the action.
func (a *App) RemoveInstalledCore(ctx context.Context, observed RuntimeSettings) error {
	return a.removeCore(ctx, &observed.installationID)
}

func (a *App) removeCore(ctx context.Context, observedID *string) error {
	return a.lockedAfterRecovery(ctx, func(removedID string) error {
		if removedID != "" {
			if observedID != nil && *observedID != removedID {
				return removalSelectionChanged()
			}
			return nil
		}
		if err := a.requireService(); err != nil {
			return err
		}
		m, _, err := a.load()
		if observedID == nil && a.installationAbsent(err) {
			if a.userBinding != "" && a.backendName() == service.SystemdBackend {
				return a.removeOrphanRegistration(ctx)
			}
			return diag.New("diagnostic.removal.notInstalled", "Mihomo is not installed. Nothing to uninstall.")
		}
		if err != nil {
			return err
		}
		if observedID != nil && *observedID != m.ID {
			return removalSelectionChanged()
		}
		registration, err := a.Service.Registration()
		if err != nil {
			return err
		}
		if registration.Identity == "" {
			return os.ErrNotExist
		}
		if err := a.stopForRemoval(ctx, m, registration); err != nil {
			return err
		}
		j, err := a.prepareRemoval(ctx, m, registration)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		raw, err := a.saveRemoval(j, nil)
		if err != nil {
			return err
		}
		return a.unregisterAndRetire(ctx, j, raw)
	})
}

func removalSelectionChanged() error {
	return diag.New("diagnostic.removal.installationChanged", "reopen the core details to confirm the current installation before uninstalling")
}

func (a *App) stopForRemoval(ctx context.Context, m manifest, registration service.Registration) error {
	// Recheck the original registration between lifecycle operations. Neither
	// a replacement unit nor an externally restarted process may be removed.
	inspect := func() (service.Status, error) {
		s, err := a.verifiedStatus(ctx)
		if err != nil {
			return s, err
		}
		if current, err := a.Service.Registration(); err != nil || current != registration {
			return s, errors.Join(err, removalChanged())
		}
		if _, ok := a.Service.(*service.Systemd); ok && s.EnableState != "enabled" && s.EnableState != "enabled-runtime" && s.EnableState != "disabled" {
			return s, removalStateUnknown()
		}
		return s, nil
	}
	status, err := inspect()
	if err != nil {
		return err
	}
	if status.Active && status.State == "active" {
		if _, _, err := a.loadRuntimeRecord(m); err != nil {
			return err
		}
		if _, err := a.stopIntent(); err != nil {
			return err
		}
		if err := a.stopLocked(ctx); err != nil {
			return err
		}
		if err := a.reconcileManagedDesktop(ctx, 0); err != nil {
			return err
		}
		status, err = inspect()
		if err != nil {
			return err
		}
	}
	if !serviceStopped(status) {
		return removalStateUnknown()
	}
	if status.Enabled || strings.HasPrefix(status.EnableState, "enabled") {
		if err := a.setAutostartLocked(ctx, false); err != nil {
			return err
		}
		status, err = inspect()
		if err != nil {
			return err
		}
		if !serviceStopped(status) || status.Enabled || strings.HasPrefix(status.EnableState, "enabled") {
			return removalStateUnknown()
		}
	}
	return nil
}

func removalStateUnknown() error {
	return diag.New("diagnostic.removal.stateUnknown", "Cannot confirm the service is stopped and autostart is off. Check its status and retry.")
}

// An explicit CLI uninstall can recover a user unit left after the entire
// installation directory disappeared. Never infer ownership from its name.
func (a *App) removeOrphanRegistration(ctx context.Context) error {
	home, err := a.registeredUserHome()
	if err != nil {
		return err
	}
	registration, err := a.Service.Registration()
	if err != nil {
		return err
	}
	if home == "" && registration.Identity == "" {
		return diag.New("diagnostic.removal.notInstalled", "Mihomo is not installed. Nothing to uninstall.")
	}
	if home != a.Home || a.serviceCapabilities().Scope != "user" || registration.Identity == "" ||
		!utf8.ValidString(a.Home+a.Name+a.userBinding+registration.Path) {
		return removalChanged()
	}
	status, err := a.verifiedStatus(ctx)
	if err != nil {
		return err
	}
	if !serviceStopped(status) || status.Enabled || status.EnableState != "disabled" {
		return removalStateUnknown()
	}
	stop, err := a.stopIntent()
	if err != nil {
		return err
	}
	j := removalJournal{
		ID: orphanRegistration, Home: a.Home, Service: a.Name, Backend: service.SystemdBackend,
		Scope: "user", Binding: a.userBinding, Registration: registration,
		StopSHA: removalDigest(stop), Phase: removingService,
	}
	if err := a.checkOrphanPaths(j); err != nil {
		return err
	}
	raw, err := a.saveRemoval(j, nil)
	if err != nil {
		return err
	}
	return a.unregisterAndRetire(ctx, j, raw)
}

func (a *App) removalTree(owner manifest, staleSocket os.FileInfo) (map[string]string, error) {
	base := filepath.Join(a.Home, "installation")
	tree, err := installationTreeWithSocket(base, staleSocket)
	if err != nil {
		return nil, err
	}
	target := strings.TrimPrefix(tree["current"], "symlink:")
	if !generationName.MatchString(target) || tree[target+"/config.yaml"] != "file:"+owner.SHA ||
		tree["mihomo"] != "file:"+owner.BinarySHA || tree[service.InstanceFile] == "" {
		return nil, removalChanged()
	}
	expected := ""
	if staleSocket != nil {
		expected = "control socket"
	}
	if tree[filepath.Join("runtime", mihomo.ControlSocketName)] != expected {
		return nil, diag.New("diagnostic.settings.socketOccupied", "the Unix socket path already exists and does not belong to this listener")
	}
	record, err := service.ReadInstance(base)
	if err != nil || record.ID != owner.ID || record.Backend != owner.Backend {
		return nil, errors.New("installation identity changed before removal")
	}
	for path, kind := range tree {
		switch {
		case path == "." || path == "mihomo" || path == "current" || path == "runtime" || path == "generations" || strings.HasPrefix(path, "runtime/"):
		case path == "lazyclash" && owner.LifecycleSHA != "" && kind == "file:"+owner.LifecycleSHA:
		case path == service.InstanceFile:
			// Checked above along with the generation history identity.
		case path == generationHistoryFile:
			_, raw, err := a.readGenerationHistory(base, record)
			if err != nil || raw == nil || kind != "file:"+digest(raw) {
				return nil, removalChanged()
			}
		case generationName.MatchString(path) && kind == "directory":
			raw, err := store.Read(filepath.Join(base, path, "manifest.json"))
			if err != nil {
				return nil, err
			}
			var m manifest
			if tree[path+"/manifest.json"] != "file:"+digest(raw) || json.Unmarshal(raw, &m) != nil || m.ID != owner.ID || m.Service != owner.Service || m.Backend != owner.Backend ||
				tree[path+"/config.yaml"] != "file:"+m.SHA || !generationRecipeSourceInTree(tree, filepath.Join(base, path), path, m, false) {
				return nil, diag.New("diagnostic.removal.foreignGeneration", "installation contains a changed or foreign configuration generation; files preserved")
			}
		case generationName.MatchString(filepath.Dir(path)) &&
			(filepath.Base(path) == "manifest.json" || filepath.Base(path) == "config.yaml" || filepath.Base(path) == generationRecipeSourceFile) &&
			strings.HasPrefix(kind, "file:"):
		default:
			return nil, diag.New("diagnostic.removal.unexpectedFiles", "installation contains unexpected files; preserve them before uninstalling")
		}
	}
	return tree, nil
}
