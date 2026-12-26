package tui

import (
	"cmp"
	"context"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/prefs"
)

func (m *Model) applyThemePreference(theme string) tea.Cmd {
	m.theme = cmp.Or(theme, prefs.ThemeDark)
	m.terminalLight = false
	if m.theme == prefs.ThemeAuto {
		return tea.RequestBackgroundColor
	}
	return nil
}

func (m *Model) effectiveTheme() string {
	if m.theme == prefs.ThemeLight || m.theme == prefs.ThemeAuto && m.terminalLight {
		return prefs.ThemeLight
	}
	return prefs.ThemeDark
}

func (m *Model) changeTheme(theme string) tea.Cmd {
	if m.busy || m.quitting || m.page != "settings" || m.theme == theme {
		return nil
	}
	return m.saveChoice(themeChoice, theme)
}

func (m *Model) changeStartPage(page string) tea.Cmd {
	if !m.pageSelectionMenuAvailable("settings") || page == cmp.Or(m.startPage, prefs.StartPageOverview) {
		return nil
	}
	return m.saveChoice(startPageChoice, page)
}

func (m *Model) saveIconStyle(style string) tea.Cmd {
	if style == m.iconStyle && m.iconOverride == "" {
		return nil
	}
	return m.saveChoice(iconStyleChoice, style)
}

// These single-choice preferences share a foreground save. The independently
// writable key hints and the language switch have their own lifetimes.
type displayChoice string

const (
	themeChoice     displayChoice = "theme"
	iconStyleChoice displayChoice = "icon-style"
	startPageChoice displayChoice = "start-page"
)

type choiceSavedMsg struct {
	id     uint64
	choice displayChoice
	value  string
	err    error
}

func (m *Model) saveChoice(choice displayChoice, value string) tea.Cmd {
	var key, label, saving string
	var save func(context.Context, string) error
	switch choice {
	case themeChoice:
		key, label, saving = "theme", "settings.theme", "settings.themeSaving"
		save = m.backend.SaveThemePreference
	case iconStyleChoice:
		key, label, saving = "settings.iconStyle", "settings.iconStyle", "settings.iconStyle.saving"
		save = m.backend.SaveIconStylePreference
	case startPageChoice:
		key, label, saving = "settings.startPage", "settings.startPage", "settings.startPageSaving"
		save = m.backend.SaveStartPagePreference
	default:
		return nil
	}
	ctx := m.newJob(string(choice), notificationOperation{Key: key, Context: m.tr(label)})
	id := m.id
	m.message = m.tr(saving)
	return tea.Batch(func() tea.Msg {
		return choiceSavedMsg{id: id, choice: choice, value: value, err: save(ctx, value)}
	}, m.spinner.Tick)
}

func (v choiceSavedMsg) preferenceJobID() uint64 { return v.id }

func (v choiceSavedMsg) applyPreference(m *Model) tea.Cmd {
	if v.err != nil {
		m.failure, m.message = m.localizeError(v.err), ""
		return nil
	}
	switch v.choice {
	case themeChoice:
		m.message = m.tr("settings.themeSaved")
		return m.applyThemePreference(v.value)
	case iconStyleChoice:
		m.iconStyle, m.iconOverride = v.value, ""
		m.message = m.tr("settings.iconStyle.saved")
	case startPageChoice:
		m.startPage = v.value
		m.message = m.tr("settings.startPageSaved")
	}
	return nil
}

func (m *Model) monochrome() bool {
	return m.noColor || m.colorProfile == colorprofile.ASCII || m.colorProfile == colorprofile.NoTTY
}

func (m *Model) lowColor() bool {
	return m.noColor || m.colorProfile != colorprofile.Unknown && m.colorProfile <= colorprofile.ANSI
}
