package tui

import (
	"cmp"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const iconPreviewForm = "icon-preview"

func (m *Model) currentIconStyle() string {
	return cmp.Or(m.iconOverride, m.iconStyle, prefs.IconsBasic)
}

func (m *Model) icons() widget.Icons {
	return widget.Icons(m.currentIconStyle() == prefs.IconsNerd)
}

func (m *Model) chooseIconStyle(style string) tea.Cmd {
	if !m.pageSelectionMenuAvailable("settings") || !prefs.ValidIconStyle(style) {
		return nil
	}
	if style == prefs.IconsNerd {
		// Only the preview uses Nerd Fonts until the user confirms.
		m.form, m.iconPreviewFocus = iconPreviewForm, "icons.cancel"
		m.input.Blur()
		return nil
	}
	return m.saveIconStyle(style)
}

func (m *Model) renderIconPreview(base string) (string, []layout.Region) {
	width := min(60, m.width)
	inner := width - 2*widget.DialogPadding
	icons := widget.NerdIcons
	sample := func(glyph, key string) string {
		return theme.Render(glyph, theme.Accent, modalBackground, false) + icons.LeadingGap() + m.tr(key)
	}
	pair := func(a, b string) string { return layout.Pad(a, inner/2) + b }
	details := []string{
		pair(sample(icons.Page("overview", false), "dashboard.page.overview"), sample(icons.Page("settings", true), "dashboard.page.settings")),
		pair(sample(icons.Glyph(widget.IconTest), "tooltip.testLatency"), sample(icons.Glyph(widget.IconLocate), "settings.iconStyle.locate")),
		pair(sample(icons.Glyph(widget.IconRefresh), "header.refresh"), sample(icons.Glyph(widget.IconConfig), "settings.iconStyle.config")),
		pair(sample(icons.Glyph(widget.IconCopy), "tooltip.copy"), sample(icons.Glyph(widget.IconPaste), "yaml_editor.paste")),
		pair(sample(icons.Glyph(widget.IconPause), "connections.pause"), sample(icons.Glyph(widget.IconResume), "connections.resume")),
		"", theme.Render(m.tr("settings.iconStyle.hint"), theme.Muted, modalBackground, false),
	}
	cancel := m.modalButton("icons.cancel", m.tr("wizard.cancel"), widget.ButtonSecondary, m.iconPreviewFocus)
	confirm := m.modalButton("icons.confirm", m.tr("settings.iconStyle.confirm"), widget.ButtonModalAccent, m.iconPreviewFocus)
	cancel.Options.Compact, confirm.Options.Compact = true, true
	b := modal.Confirmation(width, m.modalHeight(), m.tr("settings.iconStyle.preview"), details, cancel, confirm)
	if len(b.Targets) == 0 || inner < 32 {
		m.iconPreviewFocus = "icons.cancel"
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	return m.paintConfirmation(base, width, b)
}

func (m *Model) iconPreviewAction(id string) tea.Cmd {
	if m.form != iconPreviewForm || m.quitting {
		return nil
	}
	switch id {
	case "icons.cancel":
		m.form, m.iconPreviewFocus = "", ""
	case "icons.confirm":
		if !m.busy && m.targetVisible(id) {
			m.form, m.iconPreviewFocus = "", ""
			return m.saveIconStyle(prefs.IconsNerd)
		}
	}
	return nil
}
