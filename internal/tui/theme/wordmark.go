package theme

import (
	"fmt"

	"charm.land/lipgloss/v2"
)

const Wordmark = "lazyClash"

var logoGradient = lipgloss.Blend1D(len(Wordmark), lipgloss.Color("#8fc9ef"), lipgloss.Color("#c4a7e7"))

func WordmarkColor(column int) string {
	r, g, b, _ := logoGradient[column].RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}
