package tui

import (
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) preferenceField(i int, key prefs.ClientSetting) modalTextField {
	id := string(key)
	field := modalTextField{id: id, input: &m.clientSetting.inputs[i], label: widget.InputLabel{Text: m.tr(id)}}
	switch key {
	case prefs.SubscriptionUserAgent:
		field.group = m.tr(settings.SubscriptionsID)
		field.label.Tooltip.Text = m.tr(id+".hint", prefs.MaxDefaultUserAgentBytes)
	case prefs.SubscriptionTimeout:
		field.label.Unit = m.tr("profile_settings.seconds")
		field.label.Tooltip.Text = m.tr("settings.app.timeoutRange", prefs.MaxSubscriptionSeconds, prefs.DefaultSubscriptionSeconds)
	case prefs.SubscriptionHWID:
		field.label.Tooltip.Text = m.tr(id + ".hint")
	case prefs.ManualDelayEndpoint:
		field.group = m.tr(settings.DelayID)
		field.label.Tooltip.Text = m.tr(id + ".hint")
	case prefs.ManualDelayTimeout:
		field.label.Unit = m.tr("profile_settings.seconds")
		field.label.Tooltip.Text = m.tr("settings.app.timeoutRange", prefs.MaxManualDelaySeconds, prefs.DefaultManualDelaySeconds)
	}
	if m.clientSetting.id != settings.AdvancedID {
		field.group = ""
	}
	return field
}

func (m *Model) renderPreferenceForm(base string) (string, []layout.Region) {
	width, available := min(68, m.width), m.modalHeight()
	editor := m.form == "editor-preference"
	if width < 24 || available < 6 || !editor && available < 10 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	form := modalTextForm{message: m.failure, messageColor: theme.Error}
	if editor {
		form.title, form.invalid = m.tr("settings.editor"), formInputID
		form.fields = []modalTextField{{id: formInputID, input: &m.input, label: widget.InputLabel{
			Text:    m.tr("settings.editorCommand"),
			Tooltip: layout.Tooltip{Text: m.tr("settings.editorHint")},
		}}}
	} else {
		if m.clientSetting.id == settings.AdvancedID {
			width = min(80, m.width)
			if available < 13 {
				return m.renderModalNotice(m.resizeDialogMessage())
			}
		}
		form.title, form.invalid = m.tr(m.clientSetting.id), m.clientSetting.invalid
		for i, key := range m.clientSetting.keys {
			form.fields = append(form.fields, m.preferenceField(i, key))
		}
	}
	form.footer = m.textFormFooter(width - 2*widget.DialogPadding)
	return m.renderTextForm(base, width, form)
}
