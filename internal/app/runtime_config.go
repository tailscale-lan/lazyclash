package app

import (
	"context"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/store"
)

// ReadRuntimeConfig reads the committed generation on demand. Its private
// contents do not belong in the instance status snapshot.
func (a *App) ReadRuntimeConfig(ctx context.Context) ([]byte, error) {
	unlock, err := store.ReadLock(ctx, a.Home)
	if err != nil {
		return nil, err
	}
	defer unlock()
	pending, err := a.hasRecoveryJournal()
	if err != nil {
		return nil, err
	}
	if pending {
		return nil, diag.New("profiles.runtime_pending", "Configuration recovery is pending. Refresh the instance status and try again.")
	}
	_, deployed, err := a.loadCurrent()
	if a.installationAbsent(err) {
		return nil, diag.New("diagnostic.runtime.notInstalled", "Mihomo is not installed")
	}
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return deployed.raw, nil
}
