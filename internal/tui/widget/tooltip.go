package widget

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const TooltipIcon = "ⓘ"

func (icons Icons) TooltipLabel(b layout.Tooltip, label, surface string, width int, hover string, dim, interactive bool) layout.Block {
	width = max(1, width)
	icon := ansi.Truncate(icons.Slot(TooltipIcon), width, "")
	iconWidth := ansi.StringWidth(icon)
	// Keep the right padding attached to the glyph during wrapping.
	// Replace the temporary non-breaking space when painting the slot.
	token := strings.ReplaceAll(icon, " ", "\u00a0")
	lines := strings.Split(lipgloss.Wrap(label+" "+token, width, "/"), "\n")
	last := len(lines) - 1
	x := ansi.StringWidth(lines[last]) - iconWidth
	iconColor := theme.Muted
	if hover == b.ID() {
		iconColor = theme.Accent
	}
	for y, line := range lines {
		if y == last {
			line = ansi.Cut(line, 0, x) + theme.Render(icon, iconColor, surface, dim)
		}
		lines[y] = theme.Render(line, theme.Foreground, surface, dim)
	}
	block := layout.Block{Lines: lines}
	// Only the screen layout collects pointer targets. Keyboard navigation
	// measures the same labels without adding a stop for the icon.
	if interactive {
		block.Targets = []layout.Region{{ID: b.ID(), Tooltip: b, X: x, Y: last, W: iconWidth, H: 1}}
	}
	return block
}
