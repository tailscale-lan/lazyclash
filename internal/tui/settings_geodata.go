package tui

import (
	"context"
	"errors"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func (m *Model) manageGeo() tea.Cmd {
	if m.busy {
		if m.notification.operation.Key == settings.GeoID && m.cancel != nil {
			m.cancel()
		}
		return nil
	}
	if m.quitting || !m.snapshotReady || !m.snapshot.Installed {
		return nil
	}
	backend, locale, network := m.backend, m.locale, m.downloads.Saved
	running := m.snapshot.Service.Active
	label := locale.T(settings.GeoAction(running, false))
	return m.beginResult(label, func(ctx context.Context) (string, error) {
		if running {
			if err := backend.UpdateActiveGeo(ctx); err != nil {
				var issue *diag.Error
				if errors.As(err, &issue) && issue.Code == "diagnostic.geo.updateWaitStopped" {
					return locale.T("geo.result.stoppedWaiting"), err
				}
				return "", err
			}
			return locale.T("geo.result.checked"), nil
		}
		result, err := backend.PrepareDefaultGeo(ctx, network, nil)
		return result.Summary(locale), err
	}, notificationOperation{Key: settings.GeoID, Context: label})
}
