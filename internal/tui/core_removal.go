package tui

import (
	"context"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func (m *Model) coreRemovalAction(id string) tea.Cmd {
	w := &m.wizard
	if !w.Open || m.busy || m.quitting {
		return nil
	}
	switch id {
	case "back", "cancel":
		w.Step, w.Focus, w.Reveal = core.Manage, "remove-core", true
		if m.coreRemovalIssue() != "" {
			w.Focus = "back"
		}
	case "confirm-removal":
		if m.coreRemovalIssue() != "" || !slices.Contains(w.Controls, id) {
			return nil
		}
		observed, backend := w.RemovalTarget.Settings, m.backend
		w.Open, w.Step = false, core.Manage
		label := m.tr("settings.remove")
		return m.begin(m.tr("settings.removing"), m.tr("settings.removed"), func(ctx context.Context) error {
			return backend.RemoveInstalledCore(ctx, observed)
		}, notificationOperation{Key: "core.remove", Context: label})
	}
	return nil
}

func (m *Model) coreRemovalIssue() string {
	return m.wizard.RemovalIssue(m.snapshot, m.snapshotReady && !m.snapshotStale, m.locale)
}
