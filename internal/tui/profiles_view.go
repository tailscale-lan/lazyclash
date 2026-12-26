package tui

import "github.com/nelvko/lazyclash/internal/tui/pages/profiles"

func (m *Model) profileView() profiles.View {
	viewport := m.viewport()
	focus := m.pagePointer.Keyboard(m.focus)
	if m.focus == "profiles.url" {
		focus = m.focus // The live input always shows its cursor.
	}
	return profiles.View{
		Icons: m.icons(),
		Model: &m.profilesUI, Snapshot: m.snapshot, Locale: m.locale,
		Focus: focus, Hover: m.hover, Spinner: m.spinner.View(),
		Height: m.height, ViewportHeight: viewport.Height, BodyWidth: viewport.Width,
		Ready: m.snapshotReady, NeedsCore: m.profilesNeedCore(), Busy: m.busy, Quitting: m.quitting,
		Plain: m.lowColor(), Dim: m.dashboardDimmed(), DragAvailable: m.profileDragAvailable(),
		ImportActive: m.importingProfile(), Initial: m.initialSnapshotState(), Checking: m.checkingProfile,
	}
}
