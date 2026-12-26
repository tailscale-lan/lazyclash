package app

import (
	"context"

	"github.com/nelvko/lazyclash/internal/diag"
)

// DeleteProfileWithReplacement switches away from the reviewed selection before
// deleting it. Both arguments identify stable IDs, never display names.
// An interruption between those two commits leaves the old record
// available for an ordinary delete, with a valid selection at every point.
func (a *App) DeleteProfileWithReplacement(ctx context.Context, id, replacementID string) error {
	return a.locked(ctx, func() error {
		lib, old, err := a.library().Load()
		if err != nil {
			return err
		}
		entry, ok := lib.Profiles[id]
		if !ok {
			return diag.New("diagnostic.profile.missing", "profile does not exist")
		}
		m, target, err := a.buildTarget()
		if err != nil {
			return err
		}
		if target == "" || m.Applied != id {
			if replacementID != "" {
				return diag.New("diagnostic.profile.deleteSelectionChanged", "the profile is no longer selected; review the deletion again")
			}
			delete(lib.Profiles, id)
			return a.library().Save(lib, old)
		}
		if replacementID == "" {
			return diag.New("diagnostic.profile.deleteSelected", "choose a replacement profile or confirm using no subscription before deleting the selected profile")
		}
		if replacementID != "default" {
			if _, ok := lib.Profiles[replacementID]; !ok {
				return diag.New("diagnostic.profile.missing", "profile does not exist")
			}
		}
		if id == replacementID {
			return diag.New("diagnostic.profile.deleteSame", "choose a different replacement profile")
		}
		if err := a.applyProfileLocked(ctx, lib, old, replacementID, m, target); err != nil {
			return err
		}
		// Apply may have marked the replacement's revision validated.
		lib, old, err = a.library().Load()
		if err == nil && lib.Profiles[id] != entry {
			return diag.New("diagnostic.profile.deleteTargetChanged", "selection changed; review the updated profile before deleting it")
		}
		if err == nil {
			delete(lib.Profiles, id)
			err = a.library().Save(lib, old)
		}
		if err != nil {
			return diag.New("diagnostic.profile.deleteAfterSwitch", "selection changed, but the profile could not be removed: %w", err)
		}
		return nil
	})
}
