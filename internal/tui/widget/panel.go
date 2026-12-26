package widget

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func panelFrame(lines []string, width, height int, dim bool) []string {
	edgeColor := theme.Divider
	if width < 4 {
		result := make([]string, max(1, height))
		for i := range result {
			if i < len(lines) {
				result[i] = layout.Crop(lines[i], width)
			}
		}
		return result
	}
	height = max(height, len(lines)+2)
	result := make([]string, height)
	result[0] = theme.Render("┌"+strings.Repeat("─", width-2)+"┐", edgeColor, theme.Panel, dim)
	for i := 1; i < height-1; i++ {
		content := ""
		if i-1 < len(lines) {
			content = lines[i-1]
		}
		result[i] = theme.Render("│ ", edgeColor, theme.Panel, dim) + theme.Render(layout.Pad(content, width-4), theme.Foreground, theme.Panel, dim) + theme.Render(" │", edgeColor, theme.Panel, dim)
	}
	result[height-1] = theme.Render("└"+strings.Repeat("─", width-2)+"┘", edgeColor, theme.Panel, dim)
	return result
}

func Panel(lines []string, width, height, inset int, dim bool) []string {
	if width < 2*inset {
		return panelFrame(lines, width, height, dim)
	}
	height = max(height, len(lines)+2)
	result := make([]string, height)
	margin := theme.Render(strings.Repeat(" ", inset), theme.Foreground, theme.Panel, dim)
	result[0] = theme.Render(strings.Repeat(" ", width), theme.Foreground, theme.Panel, dim)
	for y := 1; y < height-1; y++ {
		content := ""
		if y-1 < len(lines) {
			content = lines[y-1]
		}
		result[y] = margin + theme.Render(layout.Pad(content, width-2*inset), theme.Foreground, theme.Panel, dim) + margin
	}
	result[height-1] = result[0]
	return result
}
