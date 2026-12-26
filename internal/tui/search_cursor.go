package tui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Bubbles' real cursor currently counts absolute rune positions, without its
// horizontal viewport offset. Measure its own virtual rendering on a copy to
// obtain the visible cell position, including wide characters. This probe is
// never part of the displayed canvas; the terminal draws the actual bar.
func searchCursorColumn(input textinput.Model) (int, bool) {
	marker := lipgloss.Color("#010203")
	styles := input.Styles()
	styles.Cursor.Color, styles.Cursor.Blink = marker, false
	input.SetStyles(styles)
	input.SetVirtualCursor(true)
	open, _, _ := strings.Cut(lipgloss.NewStyle().Foreground(marker).Inline(true).Reverse(true).Render("x"), "x")
	if open == "" {
		return 0, false
	}
	prefix, _, found := strings.Cut(input.View(), open)
	return ansi.StringWidth(prefix), found
}

// activeInputField follows the same modal priority as renderLayout. An input
// behind another surface cannot claim the terminal cursor.
func (m *Model) activeInputField() (textinput.Model, string, bool) {
	if m.busy || m.quitting {
		return textinput.Model{}, "", false
	}
	layer := m.inputLayer()
	if m.hiddenDialog(layer) {
		return textinput.Model{}, "", false
	}
	switch layer {
	case layerMenu:
		input, field, ok := m.menu.SearchField()
		return input, field.ID, ok
	case layerNetwork:
		if m.network.Step == "edit" && !m.network.Access.BindMenu.Open {
			if input := m.network.Field(m.network.Focus); input != nil {
				return *input, m.network.Focus, true
			}
		}
		return textinput.Model{}, "", false
	case layerNumber:
		return m.settings.Number.Input, m.settings.Number.ID, true
	case layerWizard:
		if input := m.wizardInput(); input != nil {
			return *input, m.wizard.Focus, true
		}
		return textinput.Model{}, "", false
	case layerProviders:
		input, editing := m.providers.Input()
		return input, "providers.search", editing && m.focus == "providers.search"
	case layerForm:
		return m.activeFormInput()
	case layerPage:
	default:
		return textinput.Model{}, "", false
	}
	if m.inlineInputActive() {
		return *m.inlineField(m.focus), m.focus, true
	}
	switch m.page {
	case "proxies":
		return m.proxies.Search, "proxies.search", m.proxies.Editing && m.focus == "proxies.search"
	case "profiles":
		return m.profilesUI.URL, "profiles.url", m.profilesUI.Editing && m.focus == "profiles.url"
	case "connections":
		return m.connections.Search, "conn.search", m.connections.Editing && m.focus == "conn.search"
	case "rules":
		return m.rules.Search, "rules.search", m.rules.Editing && m.focus == "rules.search"
	case "logs":
		return m.logs.Input(), "logs.search", m.logs.Editing() && m.focus == "logs.search"
	}
	return textinput.Model{}, "", false
}

func (m *Model) activeFormInput() (textinput.Model, string, bool) {
	if m.form == "website-editor" {
		if input := m.websiteEditorInput(); input != nil {
			return *input, m.focus, true
		}
		return textinput.Model{}, "", false
	}
	if m.form == clientPreferenceForm {
		if input := m.textFormInput(m.inputFocus); input != nil {
			return *input, m.inputFocus, input.Focused()
		}
		return textinput.Model{}, "", false
	}
	if m.form == "runtime-config" {
		input := m.profileDialogs.runtimeConfig.Input
		return input, document.SearchID, input.Focused()
	}
	if c := &m.profileDialogs.customization; m.form == customizationForm && c.IncrementalPage() && c.Page.Focus == overrides.FilterID {
		input := *c.Editor.Input(overrides.FilterID)
		return input, overrides.FilterID, input.Focused()
	}
	if m.profileFieldsForm() {
		if input := m.profileCreateActive(); input != nil && input.Focused() {
			return *input, profileCreateFieldID(m.profileDialogs.fields.field), true
		}
	} else if m.form != "tun-confirm" && m.form != lingerForm && m.form != iconPreviewForm && m.form != terminalForm && m.form != "website-list" && m.input.Focused() {
		return m.input, "import-input", true
	}
	return textinput.Model{}, "", false
}

func (m *Model) inputCursor() *tea.Cursor {
	input, id, editing := m.activeInputField()
	if !editing {
		return nil
	}
	targets := m.targets
	if _, search, ok := m.menu.SearchField(); ok {
		targets = []layout.Region{search}
	}
	for _, field := range targets {
		if field.ID != id || field.H != 1 && field.H != 3 || field.InputWidth <= 0 {
			continue
		}
		input = widget.PrepareInput(input, field.InputWidth, theme.Background, false)
		input.Focus()
		cursor := input.Cursor()
		column, ok := searchCursorColumn(input)
		if cursor == nil || !ok || column > field.InputWidth {
			return nil
		}
		textRow := 0
		if field.H == 3 {
			textRow = 1
		}
		cursor.Position.X, cursor.Position.Y = field.X+2+column, field.Y+textRow
		if cursor.Position.X < 0 || cursor.Position.X >= m.width || cursor.Position.Y < 0 || cursor.Position.Y >= m.height ||
			layout.Overlap(m.tooltip.bounds, layout.Region{X: cursor.Position.X, Y: cursor.Position.Y, W: 1, H: 1}) {
			return nil
		}
		return cursor
	}
	return nil
}
