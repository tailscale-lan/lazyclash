package app

import (
	"context"
	"slices"

	"github.com/nelvko/lazyclash/internal/diag"
)

// RelocateProfile moves a subscription relative to another stable ID in the
// current library. Ordering is independent of the selected runtime profile.
func (a *App) RelocateProfile(ctx context.Context, id, neighborID string, after bool) error {
	return a.locked(ctx, func() error {
		lib, old, err := a.library().Load()
		if err != nil {
			return err
		}
		ids := lib.OrderedProfileIDs()
		from, to := slices.Index(ids, id), slices.Index(ids, neighborID)
		if from < 0 || to < 0 {
			return diag.New("diagnostic.profile.missing", "profile does not exist")
		}
		if from == to {
			return nil
		}
		if from < to {
			to--
		}
		if after {
			to++
		}
		if from == to {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		lib.ProfileOrder = slices.Insert(slices.Delete(ids, from, from+1), to, id)
		return a.library().Save(lib, old)
	})
}
