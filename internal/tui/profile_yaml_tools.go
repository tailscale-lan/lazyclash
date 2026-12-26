package tui

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	yamlToolZoom   = "yaml-editor.zoom"
	yamlToolPaste  = "yaml-editor.paste"
	yamlToolFormat = "yaml-editor.format"

	yamlZoomGlyph          = widget.IconZoom
	yamlRestoreGlyph       = widget.IconRestore
	yamlFormatGlyph        = widget.IconFormat
	yamlFormatEngagedGlyph = widget.IconFormatActive
	yamlExternalGlyph      = widget.IconExternal
)

func isYAMLTool(id string) bool {
	return id == yamlToolZoom || id == yamlToolPaste || id == yamlToolFormat
}

func (m *Model) appendYAMLToolFocus(ids []string) []string {
	for _, hit := range m.targets {
		if isYAMLTool(hit.ID) || hit.ID == profileEditorExternal && hit.Tooltip.MessageKey != "" {
			ids = append(ids, hit.ID)
		}
	}
	return ids
}

type yamlFooterTools struct {
	editable, showZoom, zoomed, external bool
}

func (m *Model) yamlFooter(width int, focus string, options yamlFooterTools, actions ...widget.ButtonSpec) layout.Block {
	type tool struct{ id, key, icon string }
	var tools []tool
	if options.editable {
		if options.showZoom {
			if options.zoomed {
				tools = append(tools, tool{yamlToolZoom, "yaml_editor.unzoom", yamlRestoreGlyph})
			} else {
				tools = append(tools, tool{yamlToolZoom, "yaml_editor.zoom", yamlZoomGlyph})
			}
		}
		tools = append(tools, tool{yamlToolPaste, "yaml_editor.paste", widget.IconPaste}, tool{yamlToolFormat, "yaml_editor.format", yamlFormatGlyph})
	}
	if options.external {
		tools = append(tools, tool{profileEditorExternal, "profile_menu.edit_config_external", yamlExternalGlyph})
	}
	// Reserve a uniform face even if the glyphs are not all measured equally.
	icons := m.icons()
	iconWidth := 0
	for i := range tools {
		tools[i].icon = icons.Glyph(tools[i].icon)
		iconWidth = max(iconWidth, ansi.StringWidth(tools[i].icon))
	}
	if options.editable {
		iconWidth = max(iconWidth, ansi.StringWidth(icons.Glyph(yamlFormatEngagedGlyph)))
	}
	var buttons []widget.ButtonSpec
	groupWidth := max(0, len(tools)-1) // One cell between the compact actions.
	for _, tool := range tools {
		button := m.modalButton(tool.id, tool.icon, widget.ButtonInlineIcon, focus)
		button.Options.Compact = true
		button.Options.Width = iconWidth
		if tool.id == yamlToolFormat && (button.Options.Focused || button.Options.Plain && button.Options.Hovered) {
			button.Label = icons.Glyph(yamlFormatEngagedGlyph)
		}
		buttons = append(buttons, button)
		groupWidth += button.Width()
	}
	left := widget.FooterButtons(min(width, groupWidth), buttons...)
	for i, hit := range left.Targets {
		left.Targets[i] = hit.WithTooltip(tools[i].key)
	}
	return splitWorkspaceFooter(width, left, actions...)
}

func (m *Model) formatEditableYAML(editor *document.Editor) bool {
	changed, key := editor.Format()
	if key != "" {
		// A valid document that cannot be formatted faithfully stays
		// untouched; syntax and size errors still explain what happened.
		if key != document.FormatUnsafe {
			m.failure = m.tr(key)
		}
		return false
	}
	m.failure = ""
	return changed
}
