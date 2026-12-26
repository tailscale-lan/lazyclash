package tui

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type clientPreferenceFieldSpec struct {
	key, label, rule, help string
}

func (m *Model) clientPreferenceFieldSpec(key prefs.ClientSetting) clientPreferenceFieldSpec {
	spec := clientPreferenceFieldSpec{key: string(key), label: m.tr(string(key))}
	switch key {
	case prefs.SubscriptionUserAgent:
		spec.rule = m.tr("settings.app.userAgent.limit", prefs.MaxDefaultUserAgentBytes)
		spec.help = m.tr(string(key) + ".hint")
	case prefs.SubscriptionTimeout:
		spec.rule = m.tr("settings.app.timeoutRange", prefs.MaxSubscriptionSeconds, prefs.DefaultSubscriptionSeconds)
	case prefs.SubscriptionHWID:
		spec.help = m.tr(string(key) + ".hint")
	case prefs.ManualDelayEndpoint:
		spec.rule = "HTTP(S)"
		spec.help = m.tr(string(key) + ".hint")
	case prefs.ManualDelayTimeout:
		spec.rule = m.tr("settings.app.timeoutRange", prefs.MaxManualDelaySeconds, prefs.DefaultManualDelaySeconds)
	}
	return spec
}

func (m *Model) preferenceFields(width int) []modalTextField {
	if m.form == "editor-preference" {
		title := lipgloss.NewStyle().Bold(true).Render(m.tr("settings.editorCommand"))
		return []modalTextField{m.newModalTextField(formInputID, &m.input, title, m.tr("settings.editorBlank"), m.tr("settings.editorHint"), width)}
	}
	d := &m.clientSetting
	fields := make([]modalTextField, 0, len(d.keys))
	for i, key := range d.keys {
		spec := m.clientPreferenceFieldSpec(key)
		fields = append(fields, m.newModalTextField(string(key), &d.inputs[i], spec.label, spec.rule, spec.help, width))
	}
	return fields
}

func (m *Model) renderPreferenceForm(base string) (string, []layout.Region) {
	width, available := min(60, m.width), m.modalHeight()
	editor := m.form == "editor-preference"
	if width < 24 || available < 6 || !editor && available < 10 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	if !editor && m.clientSetting.id == settings.AdvancedID {
		return m.renderAdvancedPreferenceForm(base)
	}
	inner := width - 2*widget.DialogPadding
	fields := m.preferenceFields(inner)
	footer := m.textFormFooter(inner)
	form := modalTextForm{fields: fields, footer: footer, message: m.failure, messageColor: theme.Error}
	if editor {
		form.title, form.invalid = fields[0].label, formInputID
		fields[0].label = layout.Block{}
	} else {
		form.title = modal.Title(m.tr(m.clientSetting.id), inner)
		form.invalid = m.clientSetting.invalid
	}
	return m.renderTextForm(base, width, form)
}

func (m *Model) renderAdvancedPreferenceForm(base string) (string, []layout.Region) {
	width, available := min(80, m.width), m.modalHeight()
	if width < 36 || available < 14 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	inner := width - 2*widget.DialogPadding
	var feedback []string
	if m.failure != "" {
		feedback = append([]string{""}, modal.Feedback(m.failure, theme.Error, inner, available)...)
	}
	// Two groups with five framed fields, the title, footer and dividers.
	framed := width >= 56 && available >= 22+len(feedback)
	specs := make([]clientPreferenceFieldSpec, 0, len(m.clientSetting.keys))
	labelMin := 1
	for _, key := range m.clientSetting.keys {
		spec := m.clientPreferenceFieldSpec(key)
		specs = append(specs, spec)
		labelMin = max(labelMin, lipgloss.Width(spec.label)+m.icons().SlotWidth(widget.TooltipIcon)+2)
	}
	inputWidth := min(36, max(12, inner-labelMin-1))
	labelWidth := inner - inputWidth - 1
	if labelWidth < labelMin {
		return m.renderModalNotice(m.resizeDialogMessage())
	}

	var body layout.Block
	for i, spec := range specs {
		groupStart := i == 0 || spec.key == string(prefs.ManualDelayEndpoint)
		if groupStart {
			if i > 0 && !framed {
				body.Blank()
			}
			group := settings.SubscriptionsID
			if i > 0 {
				group = settings.DelayID
			}
			body.Lines = append(body.Lines, theme.Render(m.tr(group), theme.Accent, modalBackground, false))
		}
		label := layout.Block{Lines: []string{spec.label}}
		if spec.help != "" {
			label = m.icons().TooltipLabel(layout.Tooltip{Owner: string(spec.key), Text: spec.help}, spec.label, modalBackground, labelWidth, m.hover, false, true)
		}
		for i := range label.Lines {
			label.Lines[i] = layout.Pad(label.Lines[i], labelWidth)
		}
		if framed {
			for i := range label.Targets {
				label.Targets[i].Y++
			}
			label.Lines = []string{"", label.Lines[0], ""}
		}
		var input layout.Block
		if framed {
			input = m.textFormFieldFramed(string(spec.key), &m.clientSetting.inputs[i], inputWidth, m.clientSetting.invalid == string(spec.key))
		} else {
			input = m.textFormFieldRounded(string(spec.key), &m.clientSetting.inputs[i], inputWidth, m.clientSetting.invalid == string(spec.key))
		}
		field := widget.Join(1, label, input)
		if framed && !groupStart {
			previous := specs[i-1]
			body.Lines[len(body.Lines)-1] = m.advancedPreferenceSeparator(labelWidth, inputWidth, previous.key, m.clientSetting.invalid == previous.key)
			for j := range field.Targets {
				field.Targets[j].Y--
			}
			field.Lines = field.Lines[1:]
		}
		body.Append(field)
	}
	body.Lines = append(body.Lines, feedback...)

	footer := m.textFormFooter(inner)
	bodyY := 3
	footerY := bodyY + len(body.Lines) + 1
	height := footerY + len(footer.Lines) + 1
	if height > available {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	surface := m.newModalSurface(width, height)
	hits := surface.PutBlock(widget.DialogPadding, 1, modal.Title(m.tr(settings.AdvancedID), inner))
	surface.Divider(2)
	hits = append(hits, surface.PutBlock(widget.DialogPadding, bodyY, body)...)
	surface.Divider(footerY - 1)
	hits = append(hits, surface.PutBlock(widget.DialogPadding, footerY, footer)...)
	return surface.Render(base), hits
}

func (m *Model) advancedPreferenceSeparator(labelWidth, inputWidth int, id string, invalid bool) string {
	edge := widget.InputBorder(m.inputFocus == id || m.inputFocus == id+".clear", m.hover == id, invalid)
	return strings.Repeat(" ", labelWidth+1) + theme.Render("├"+strings.Repeat("─", inputWidth-2)+"┤", edge, modalBackground, false)
}
