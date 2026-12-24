package app

import (
	"context"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
)

// Mihomo starts its GEO updater once per process. Remember the schedule that
// process started with across hot reloads, including edits that undo a change.
type runningGeoSchedule struct {
	Process    reloadProcess `json:"process"`
	AutoUpdate string        `json:"auto_update"`
	Interval   string        `json:"interval"`
}

func (s *runningGeoSchedule) pending(status service.Status, desired mihomo.GeneralSettings) bool {
	return s != nil && status.Active && s.Process == profileProcess(status) &&
		(s.AutoUpdate != desired.GeoAutoUpdate || s.AutoUpdate == "on" && s.Interval != desired.GeoUpdateInterval)
}

// SetCoreSetting updates one instance preference under the lock so concurrent
// edits to different settings compose.
func (a *App) SetCoreSetting(ctx context.Context, key, value string) error {
	return a.locked(ctx, func() error {
		m, base, err := a.loadCurrent()
		if err != nil {
			return err
		}
		next, err := m.CoreSettings.With(key, value)
		if err != nil {
			return err
		}
		if next == m.CoreSettings {
			return nil
		}
		previous := m.CoreSettings
		m.CoreSettings = next
		var cfg []byte
		if previous.BypassChina != next.BypassChina {
			// These rules cannot be told apart from identical subscription rules
			// in the deployed YAML. Rebuild from the applied inputs instead.
			built, err := a.buildAppliedRecipe(ctx, m)
			if err != nil {
				return err
			}
			cfg, m.EditNotices = built.config, built.notices
		} else if cfg, err = mihomo.WithGeneralSettings(base.raw, next, m.TUN); err != nil {
			return err
		}
		candidate, err := a.checkCoreChange(ctx, m, cfg)
		if err != nil {
			return err
		}
		defer candidate.Close()
		if previous.GeoAutoUpdate != next.GeoAutoUpdate || previous.GeoUpdateInterval != next.GeoUpdateInterval {
			status, err := a.profileServiceStatus(ctx)
			if err != nil {
				return err
			}
			if !m.GeoScheduleAtStart.pending(status, previous) {
				m.GeoScheduleAtStart = &runningGeoSchedule{profileProcess(status), previous.GeoAutoUpdate, previous.GeoUpdateInterval}
			}
			if !m.GeoScheduleAtStart.pending(status, next) {
				m.GeoScheduleAtStart = nil
			}
			return a.publishProfileGeneration(ctx, base.target, m, cfg, status, generationUpdate{apply: controller.Client.Reload}, candidate)
		}
		change := generationUpdate{apply: controller.ConfigUpdateForSetting(key, next)}
		return a.publishProfileRefreshUpdate(ctx, base.target, m, cfg, candidate, change)
	})
}

func (a *App) checkCoreChange(ctx context.Context, m manifest, cfg []byte) (*geoCandidate, error) {
	if digest(cfg) == m.SHA {
		return nil, nil
	}
	bin, _, _ := a.paths()
	return a.prepareGeoCandidate(ctx, bin, m, cfg)
}
