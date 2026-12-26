package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
)

func (m *Model) activateMode(id string) tea.Cmd {
	if m.busy || m.quitting {
		return nil
	}
	mode := strings.TrimPrefix(id, "mode.")
	label := m.tr("dashboard.control.routingMode") + " · " + mode
	if !mihomo.ValidMode(mode) {
		m.prepareNotification(id, label)
		m.failure = m.tr("model.invalid_mode")
		return nil
	}
	if issue := corestatus.ControlIssue(m.snapshot, m.locale); issue != "" {
		m.prepareNotification(id, label)
		m.failure = issue
		return nil
	}
	return m.begin(m.tr("model.applying_mode"), m.tr("model.mode_saved"), func(ctx context.Context) error { return m.backend.SetMode(ctx, mode) }, notificationOperation{Key: id, Context: label})
}
