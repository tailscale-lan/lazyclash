package providers

import "strings"

func (m *Frame) ContextHelp() string {
	if m.editing {
		return m.tr("navigation.providers.searching")
	}
	if m.rowFocused() && !m.revealAfterLayout && !m.rowVisible(m.Focus) {
		return m.tr("navigation.hints.reveal")
	}
	var hints []string
	label := ""
	switch m.Focus {
	case "providers.search":
		label = m.tr("navigation.providers.searchAction")
	case "providers.clear":
		label = m.tr("navigation.providers.clearAction")
	case "providers.back":
		label = m.tr("providers.close")
	case "providers.reload":
		if m.Access.Available() && m.active && m.Visible {
			label = m.tr("providers.retry")
		}
	case "providers.all", "providers.matches":
		if action := m.batch(m.filtered()); action.id == m.Focus && action.enabled {
			label = action.label
		}
	default:
		if strings.HasPrefix(m.Focus, "provider.update.") {
			if provider, ok := m.findRow(strings.TrimPrefix(m.Focus, "provider.update.")); ok {
				if value, enabled := m.updateLabel(provider); enabled {
					label = value
				}
			}
		}
	}
	if label != "" {
		hints = append(hints, m.tr("navigation.providers.activate", label))
	}
	if provider, ok := m.findRow(m.selected); ok {
		if label, enabled := m.updateLabel(provider); enabled {
			hints = append(hints, m.tr("navigation.providers.updateKey", label))
		}
	}
	hints = append(hints, m.tr("navigation.providers.browse"))
	if m.Access.Available() && m.active && m.Visible {
		hints = append(hints, m.tr("navigation.providers.reloadKey"))
	}
	if len(m.filtered()) > 0 {
		hints = append(hints, m.tr("navigation.providers.rows"))
	}
	return strings.Join(hints, " · ")
}
