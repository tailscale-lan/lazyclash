package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// The full address is read only when the user opens this form. The card list
// and its status snapshots carry only a display-safe origin.
type profileSettingsLoadedMsg struct {
	request uint64
	values  app.ProfileSettings
	err     error
}

func (m *Model) profileFieldsForm() bool {
	return m.form == "profile-create" || m.form == "profile-settings"
}

func (m *Model) openProfileSettings(id string) tea.Cmd {
	m.name = id
	m.openProfileFields("profile-settings", profileCreateName)
	m.message = m.tr("profile_settings.loading")
	ctx := m.newJob("profile.settings.load", m.profileNotification("settings.load", m.tr("dashboard.page.settings"), id))
	request, backend := m.id, m.backend
	return func() tea.Msg {
		values, err := backend.GetProfileSettings(ctx, id)
		return profileSettingsLoadedMsg{request, values, err}
	}
}

func (m *Model) acceptProfileSettings(msg profileSettingsLoadedMsg) tea.Cmd {
	if msg.request != m.id {
		return nil
	}
	m.cancel()
	m.busy, m.job, m.message = false, "", ""
	if m.quitting {
		return tea.Quit
	}
	if m.form != "profile-settings" {
		return nil
	}
	if msg.err != nil {
		m.closeProfileCreate()
		m.notification.operation.Dialog = false
		m.failure = m.localizeError(msg.err)
		return nil
	}
	m.resolveNotificationIssue(m.notification.operation.Key)
	m.profileDialogs.fields.settings = &msg.values
	m.profileDialogs.fields.name.SetValue(msg.values.Name)
	m.profileDialogs.fields.description.SetValue(msg.values.Description)
	// Loading a longer address from another client must not truncate it on rename.
	source := &m.profileDialogs.fields.source
	source.CharLimit = max(source.CharLimit, utf8.RuneCountInString(msg.values.Address))
	source.SetValue(msg.values.Address)
	m.profileDialogs.fields.privateDraft = m.profileDialogs.fields.remoteSource()
	m.profileDialogs.fields.userAgent.SetValue(msg.values.UserAgent)
	m.profileDialogs.fields.proxyUpdates = msg.values.ProxyUpdates
	return textinput.Blink
}

func (m *Model) profileSettingsDirty() bool {
	record := m.profileDialogs.fields.settings
	return record != nil && (m.profileDialogs.fields.name.Value() != record.Name ||
		m.profileDialogs.fields.description.Value() != record.Description ||
		m.profileDialogs.fields.source.Value() != record.Address ||
		m.profileDialogs.fields.effectiveUserAgent() != record.UserAgent ||
		m.profileDialogs.fields.effectiveProxyUpdates() != record.ProxyUpdates)
}

func (m *Model) profileSourceReadOnly(field int) bool {
	return m.form == "profile-settings" && (field == profileCreateSource || field == profileCreateUserAgent || field == profileCreateProxyUpdates) && m.profilesNeedCore()
}

func (m *Model) privateProfileSource() bool {
	fields := &m.profileDialogs.fields
	return m.form == "profile-settings" && (fields.privateDraft || fields.remoteSource())
}

func (m *Model) saveProfileSettings() tea.Cmd {
	if m.profileDialogs.fields.settings == nil {
		return nil
	}
	if !m.profileSettingsDirty() {
		m.closeProfileCreate()
		return nil
	}
	values := *m.profileDialogs.fields.settings
	values.Name = m.profileDialogs.fields.name.Value()
	values.Description = m.profileDialogs.fields.description.Value()
	values.UserAgent = m.profileDialogs.fields.effectiveUserAgent()
	values.ProxyUpdates = m.profileDialogs.fields.effectiveProxyUpdates()
	address := strings.TrimSpace(m.profileDialogs.fields.source.Value())
	if m.profilesNeedCore() && (address != values.Address || values.UserAgent != m.profileDialogs.fields.settings.UserAgent) {
		m.failure = m.tr("profiles.install_required")
		return nil
	}
	if address != values.Address {
		if address != "" && m.privateProfileSource() && !m.profileDialogs.fields.remoteSource() {
			m.profileSourceError(m.tr("profile_settings.partial_address"))
			return nil
		}
		normalized, err := profile.NormalizeSource(address)
		if err != nil {
			m.profileSourceError(m.localizeError(err))
			return nil
		}
		address = normalized
	}
	values.Address = address
	m.profileDialogs.fields.submitting = true
	label := m.tr("profile_settings.saving")
	return m.begin(label, m.tr("profile_settings.saved"), func(ctx context.Context) error {
		return m.backend.SaveProfileSettings(ctx, values)
	}, m.profileNotification("settings.save", m.tr("profile_settings.save"), values.ID))
}

func (m *Model) focusProfileByID(id string) {
	if i := slices.Index(profileview.IDs(m.snapshot.Profiles), id); i >= 0 {
		m.focusBodyControl(fmt.Sprintf("profile.%d", i))
		m.rememberPageView()
	} else {
		m.enterContent()
	}
}

func (m *Model) profileSettingsMetadata(info app.ProfileInfo, width int) layout.Block {
	quota, expiresAt := profileview.Quota(info)
	var fields []string
	if quota != "" {
		fields = append(fields, m.tr("profiles.used")+" "+quota)
	}
	if expiresAt > 0 {
		fields = append(fields, m.tr("profiles.expires")+" "+time.Unix(expiresAt, 0).Format(time.DateOnly))
	}
	if len(fields) == 0 {
		return layout.Block{}
	}
	combined := strings.Join(fields, " · ")
	if ansi.StringWidth(combined) <= width {
		fields = []string{combined}
	}
	var block layout.Block
	for _, field := range fields {
		for _, line := range strings.Split(layout.Wrap(field, width), "\n") {
			block.Lines = append(block.Lines, theme.Render(line, theme.Muted, modalBackground, false))
		}
	}
	return block
}

func (m *Model) profileSettingsLastUpdate(info app.ProfileInfo, width int) string {
	if info.UpdatedAt.IsZero() {
		return ""
	}
	prefix := m.tr("profiles.updated_date") + " · "
	value := info.UpdatedAt.Local()
	for _, format := range []string{time.DateTime, "2006-01-02 15:04", "01-02 15:04", "01-02"} {
		if text := prefix + value.Format(format); ansi.StringWidth(text) <= width {
			return text
		}
	}
	return layout.Crop(prefix+value.Format("01-02"), width)
}
