package tui

import (
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func (m *Model) beginCoreReplacement(local bool) tea.Cmd {
	w := &m.wizard
	w.Replacing = true
	w.Version.Reset()
	w.Local.Reset()
	source := "specific"
	if local || m.snapshot.ReleaseDownloadDiagnostic != nil {
		source = "local"
	}
	w.Step = core.Source
	w.UpdateCheck = app.CoreUpdateCheck{}
	m.wizard.SelectSource(source)
	return textinput.Blink
}

func (m *Model) replacementSourceMenuAvailable() bool {
	w := &m.wizard
	return w.Open && w.Step == core.Source && !m.downloads.Open && !m.busy &&
		!m.quitting && m.snapshot.ReleaseDownloadDiagnostic == nil
}

func (m *Model) openReplacementSourceMenu() {
	if m.menu.IsOpen() || !m.replacementSourceMenuAvailable() {
		return
	}
	for _, target := range m.targets {
		if target.ID == core.SourceID {
			m.installSelect(core.SourceID).Show(&m.menu, target)
			return
		}
	}
}
