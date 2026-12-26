package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func (m *Model) installLanguageAvailable() bool {
	return m.page == "overview" && !m.sidebarOpen && m.inlineInstallVisible() &&
		m.wizard.Inline && m.wizard.Step == core.Source && !m.snapshot.Installed && !m.snapshot.HasRun
}

// Use the destination language's own name so the first screen is readable
// even when the terminal locale picked the wrong language.
func (m *Model) alternateLanguage() (i18n.Localizer, string) {
	if m.locale.Language() == i18n.Chinese {
		return i18n.New(i18n.English), i18n.EnglishName
	}
	return i18n.New(i18n.Chinese), i18n.ChineseName
}

func (m *Model) switchInstallLanguage() tea.Cmd {
	other, _ := m.alternateLanguage()
	return m.changeLanguage(other.Language())
}

// Keep the form's wrap points and pointer targets stable when switching
// languages, including the first frame while the version is unknown.
func (m *Model) installLabelWidth(id string) int {
	width := ansi.StringWidth(m.tr(id))
	if m.installLanguageAvailable() {
		other, _ := m.alternateLanguage()
		width = max(width, ansi.StringWidth(other.T(id)))
	}
	return width
}
