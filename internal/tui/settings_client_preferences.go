package tui

import (
	"cmp"
	"slices"
	"strconv"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

const clientPreferenceForm = "client-preference"

type clientSettingSaved struct {
	id    uint64
	value prefs.ClientSettings
	err   error
}

type clientPreferenceDraft struct {
	id, invalid, returnFocus string
	keys                     []prefs.ClientSetting
	inputs                   []textinput.Model
}

var clientSettings = map[string][2]prefs.ClientSetting{
	settings.SubscriptionsID: {prefs.SubscriptionUserAgent, prefs.SubscriptionTimeout},
	settings.DelayID:         {prefs.ManualDelayEndpoint, prefs.ManualDelayTimeout},
}

var clientSettingPlaceholders = map[prefs.ClientSetting]string{
	prefs.SubscriptionUserAgent: prefs.ClientSettings{}.UserAgent(),
	prefs.SubscriptionTimeout:   strconv.Itoa(prefs.DefaultSubscriptionSeconds),
	prefs.ManualDelayEndpoint:   prefs.ClientSettings{}.DelayURL(),
	prefs.ManualDelayTimeout:    strconv.Itoa(prefs.DefaultManualDelaySeconds),
}

func (m *Model) openClientSetting(id string) tea.Cmd {
	pair, ok := clientSettings[id]
	if !ok {
		return nil
	}
	return m.openClientPreferences(id, []prefs.ClientSetting{pair[0], pair[1]})
}

func (m *Model) openAdvancedSettings() tea.Cmd {
	return m.openClientPreferences(settings.AdvancedID, []prefs.ClientSetting{
		prefs.SubscriptionUserAgent,
		prefs.SubscriptionTimeout,
		prefs.SubscriptionHWID,
		prefs.ManualDelayEndpoint,
		prefs.ManualDelayTimeout,
	})
}

func (m *Model) openClientPreferences(id string, keys []prefs.ClientSetting) tea.Cmd {
	if len(keys) == 0 || m.busy || m.quitting || m.page != "settings" {
		return nil
	}
	d := clientPreferenceDraft{id: id, keys: slices.Clone(keys), returnFocus: settings.AdvancedID,
		inputs: make([]textinput.Model, len(keys))}
	for i, key := range d.keys {
		input := textinput.New()
		input.CharLimit = 8192
		input.Placeholder = clientSettingPlaceholders[key]
		if key == prefs.SubscriptionHWID {
			input.Placeholder = cmp.Or(profile.MachineHWID(), m.tr("settings.app.hwid.missing"))
		}
		input.SetValue(m.snapshot.ClientSettings.Value(key))
		d.inputs[i] = input
	}
	m.clientSetting, m.form, m.failure, m.hover = d, clientPreferenceForm, "", ""
	return m.focusFormInput(string(keys[0]))
}

func (m *Model) clientEdits() []prefs.ClientEdit {
	d := &m.clientSetting
	var edits []prefs.ClientEdit
	for i, key := range d.keys {
		if value := d.inputs[i].Value(); value != m.snapshot.ClientSettings.Value(key) {
			edits = append(edits, prefs.ClientEdit{Key: key, Value: value})
		}
	}
	return edits
}

func (m *Model) saveClientSetting() tea.Cmd {
	edits := m.clientEdits()
	next, invalid, err := m.snapshot.ClientSettings.Apply(edits...)
	if err != nil {
		m.failure, m.clientSetting.invalid = m.localizeError(err), string(invalid)
		return m.focusFormInput(string(invalid))
	}
	if next == m.snapshot.ClientSettings {
		m.closeClientSetting()
		return nil
	}
	ctx := m.newJob(clientPreferenceForm)
	id, backend := m.id, m.backend
	return func() tea.Msg {
		saved, err := backend.SaveClientSettings(ctx, edits...)
		return clientSettingSaved{id, saved, err}
	}
}

func (m *Model) closeClientSetting() {
	focus := m.clientSetting.returnFocus
	if focus == "" {
		focus = m.clientSetting.id
	}
	m.form, m.failure, m.focus, m.hover = "", "", focus, ""
	m.clientSetting = clientPreferenceDraft{}
	m.revealContentFocus()
}

func (v clientSettingSaved) preferenceJobID() uint64 { return v.id }

func (v clientSettingSaved) applyPreference(m *Model) tea.Cmd {
	if v.err != nil {
		m.failure, m.clientSetting.invalid = m.localizeError(v.err), ""
		return nil
	}
	m.snapshot.ClientSettings = v.value
	m.closeClientSetting()
	return nil
}
