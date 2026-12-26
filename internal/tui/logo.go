package tui

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const logo = theme.Wordmark

func logoText(background string, dimmed bool) string {
	style := lipgloss.NewStyle().Bold(true)
	if dimmed {
		return theme.Render(style.Render(logo), theme.Focus, background, true)
	}
	var out strings.Builder
	for i, char := range logo {
		out.WriteString(theme.Render(style.Render(string(char)), theme.WordmarkColor(i), background, false))
	}
	return out.String()
}

func (m *Model) sidebarVisible() bool {
	return frame.SidebarVisible(m.width, m.height) && !m.installFillsScreen()
}
