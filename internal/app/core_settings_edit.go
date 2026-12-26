package app

import (
	"context"
	"encoding/json"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
)

// CoreSettingsEdit holds one dialog's changes against the generation it opened.
type CoreSettingsEdit struct {
	Generation string
	KeepAlive  *mihomo.KeepAliveSettings
	DNS        *mihomo.DNSOverride
}

// CoreRestartConfirmation binds a restart to the reviewed edit, installed
// generation, running process and validated GEO files.
type CoreRestartConfirmation struct{ guard string }

func staleCoreEdit() error {
	return diag.New("diagnostic.settings.coreEditChanged", "The configuration or running core changed. Reopen the settings and try again.")
}

// SaveCoreSettings publishes all fields together. A non-nil result means
// nothing was published and the caller must confirm before restarting.
func (a *App) SaveCoreSettings(ctx context.Context, edit CoreSettingsEdit, confirmation *CoreRestartConfirmation) (*CoreRestartConfirmation, error) {
	var required *CoreRestartConfirmation
	err := a.locked(ctx, func() error {
		m, base, err := a.loadCurrent()
		if err != nil {
			return err
		}
		if base.target != edit.Generation || (edit.KeepAlive == nil) == (edit.DNS == nil) {
			return staleCoreEdit()
		}
		cfg, err := a.coreEditConfig(ctx, base.raw, &m, edit)
		if err != nil {
			return err
		}
		if cfg == nil {
			if confirmation != nil {
				return staleCoreEdit()
			}
			return nil
		}
		candidate, err := a.checkCoreChange(ctx, m, cfg)
		if err != nil {
			return err
		}
		defer candidate.Close()
		change := generationUpdate{apply: controller.Client.Reload}
		change.authorize = func(status service.Status, restart bool) (bool, error) {
			if !restart {
				if confirmation != nil {
					return false, staleCoreEdit()
				}
				return true, nil
			}
			generation, err := a.generationGuard(base.target)
			if err != nil {
				return false, err
			}
			identity, err := json.Marshal([]any{
				a.Home, a.Name, generation, status.State, profileProcess(status),
				edit, digest(cfg), candidate.Before, candidate.After, candidate.Sources,
			})
			if err != nil {
				return false, err
			}
			guard := digest(identity)
			if confirmation == nil {
				required = &CoreRestartConfirmation{guard}
				return false, nil
			}
			if confirmation.guard != guard {
				return false, staleCoreEdit()
			}
			return true, nil
		}
		return a.publishProfileRefreshUpdate(ctx, base.target, m, cfg, candidate, change)
	})
	return required, err
}

func (a *App) coreEditConfig(ctx context.Context, raw []byte, m *manifest, edit CoreSettingsEdit) ([]byte, error) {
	if edit.KeepAlive != nil {
		next, err := m.CoreSettings.WithKeepAlive(*edit.KeepAlive)
		if err != nil || next == m.CoreSettings {
			return nil, err
		}
		m.CoreSettings = next
		return mihomo.WithGeneralSettings(raw, next, m.TUN)
	}
	next := *edit.DNS
	if !next.Enabled {
		// Read-only fields retain their last saved values.
		next = m.DNSOverride
		next.Enabled = false
	}
	next, err := next.Normalize()
	if err != nil || next == m.DNSOverride {
		return nil, err
	}
	// Rebuild from the applied inputs, never the current library or the
	// effective YAML. Clearing an option must recover the exact prior layer.
	m.DNSOverride = next
	built, err := a.buildAppliedRecipe(ctx, *m)
	if err != nil {
		return nil, err
	}
	m.EditNotices = built.notices
	return built.config, nil
}
