package tui

import (
	"image/color"

	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func rgba(c color.Color) color.RGBA { return color.RGBAModel.Convert(c).(color.RGBA) }

// terminalTheme is the Mariana profile adapter used by standalone components.
func terminalTheme(screen string, profile colorprofile.Profile) string {
	return theme.Adapt(screen, profile, false)
}

func terminalColor(c color.Color, profile colorprofile.Profile) color.Color {
	return theme.ForegroundForProfile(c, profile, false)
}
