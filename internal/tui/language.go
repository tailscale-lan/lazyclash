package tui

import (
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func (m *Model) tr(id string, args ...any) string    { return m.locale.T(id, args...) }
func (m *Model) localizeError(err error) string      { return layout.Clean(m.locale.Error(err)) }
func (m *Model) localizeDetail(detail string) string { return m.locale.Detail(detail) }

func (m *Model) changeLanguage(language string) tea.Cmd {
	if m.busy || m.quitting || m.page != "settings" && !m.installLanguageAvailable() {
		return nil
	}
	if language != i18n.Auto && language != i18n.English && language != i18n.Chinese {
		return nil
	}
	if language == m.savedLanguage && (language == i18n.Auto || language == m.locale.Language()) {
		return nil
	}
	ctx := m.newJob("language", notificationOperation{Key: "language." + language, Context: m.tr("dashboard.language.title")})
	id, backend, setup := m.id, m.backend, m.page == "overview"
	m.message = m.tr("language.saving")
	return tea.Batch(func() tea.Msg {
		return languageSavedMsg{id: id, language: language, setup: setup, err: backend.SaveLanguagePreference(ctx, language)}
	}, m.spinner.Tick)
}

func (m *Model) refreshLocalizedInputs() {
	m.connections.Search.Placeholder = m.tr("model.connection_search")
	m.rules.Search.Placeholder = m.tr("model.rule_search")
	m.profilesUI.URL.Placeholder = m.tr("profiles.url_placeholder")
	m.logs.SetLocale(m.locale)
	if m.form == "source" {
		m.input.Placeholder = m.tr("model.source_placeholder")
	}
	// Preserve current values, cursor, focus and task state when changing language.
	if m.focus == "settings.language" {
		m.scroll = 0
	}
}

type languageSavedMsg struct {
	id       uint64
	language string
	setup    bool
	err      error
}

func (v languageSavedMsg) preferenceJobID() uint64 { return v.id }

func (v languageSavedMsg) applyPreference(m *Model) tea.Cmd {
	m.messageInformational = false
	if v.err != nil {
		m.notification.details = m.locale.Error(v.err)
		m.failure = m.tr("language.save_failed", m.localizeError(v.err))
		m.message = ""
	} else {
		if v.setup {
			// The explicit choice during setup supersedes the
			// launch language only after it is safely stored.
			m.languageOverride = ""
		}
		m.savedLanguage = v.language
		m.locale = i18n.New(i18n.Resolve(m.languageOverride, m.savedLanguage, os.Getenv))
		m.message, m.failure = m.tr("language.saved"), ""
		m.notification.operation.Context = m.tr("dashboard.language.title")
		m.refreshLocalizedInputs()
	}
	return nil
}
