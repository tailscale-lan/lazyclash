package tui

import (
	"strings"

	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type arrivalPhase uint8

const (
	arrivalOff arrivalPhase = iota
	arrivalPending
	arrivalCard
)

type installArrival struct {
	sized, colored, loaded bool
	phase                  arrivalPhase
}

func (a installArrival) active() bool { return a.phase == arrivalCard }

func (m *Model) supportsInstallGuide(width, height int) bool {
	return !m.noColor && m.colorProfile >= colorprofile.ANSI256 && width >= 46 && height >= 15
}

func (m *Model) installGuideAvailable(o dashboardOptions, g frame.Geometry) bool {
	if o.InlineInstall && m.arrival.active() {
		return m.supportsInstallGuide(o.Width, dashboardContentBottom(o))
	}
	return m.supportsInstallGuide(g.Width, g.Height)
}

func (m *Model) canFillInstallScreen() bool {
	return m.supportsInstallGuide(m.width, frame.ContentBottom(m.height, m.keyHints.hidden))
}

func (m *Model) installFillsScreen() bool {
	return m.arrival.active() && m.page == "overview" && m.inlineInstallVisible() && m.canFillInstallScreen()
}

func (m *Model) configureInstallScreen(o *dashboardOptions) {
	if !m.installFillsScreen() {
		return
	}
	o.installOnly = true
	// Long results can scroll, so reserve a row for the pinned clock.
	w := m.inlineInstallState()
	if w.Step == core.Result && (w.Details || w.Problem != "" || !w.ShowSummary()) {
		o.BodyTopRows = 1
	}
}

// Decide once, after the inline version lookup has started, before layout.
// In particular, Installed can become true well before GeoData finishes.
func (m *Model) prepareArrival() {
	a := &m.arrival
	switch a.phase {
	case arrivalPending:
		if !a.loaded {
			return
		}
		if !a.sized || !a.colored {
			// A ready form or an error must remain reachable even if the
			// terminal never reports its capabilities.
			if m.inlineVersionCtx == nil {
				a.phase = arrivalOff
			}
			return
		}
		a.phase = arrivalOff
		s := &m.snapshot
		if !m.snapshotReady || m.snapshotStale || s.Installed || s.HasRun ||
			profileview.HasSaved(s.Profiles) || m.page != "overview" || !m.wizard.Inline ||
			m.wizard.Step != core.Source || m.wizard.LocalMode || m.installPlatformUnavailable() ||
			m.focus != "setup.install" || m.blurred || m.quitting || m.inputLayer() != layerPage ||
			!m.canFillInstallScreen() {
			return
		}
		a.phase = arrivalCard
	case arrivalCard:
		if m.startingInstalledCore() || m.page != "overview" || !m.inlineInstallVisible() || m.sidebarOpen ||
			m.focus == "menu" || strings.HasPrefix(m.focus, "nav.") {
			*a = installArrival{}
		}
	}
}

func (m *Model) arrivalScreen() string {
	if m.arrival.phase == arrivalPending {
		if m.id != 1 || m.page != "overview" || m.snapshotReady {
			return m.screen
		}
		// Do not suggest an installation until the snapshot confirms one
		// is needed. A pending version check never covers the controls.
		loading := layout.Center(layout.Block{Lines: []string{m.tr("empty.loading")}}, m.width, m.height)
		return theme.Render(strings.Join(loading.Lines, "\n"), theme.Muted, theme.SidebarBackground, false)

	}
	return m.screen
}
