package theme

import (
	"fmt"
	"image/color"
	"math"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Capsule colors use a finer ramp independent of the terminal's positioning
// resolution and the length of the track.
const (
	pixelSteps   = 8
	capsuleSteps = 32
)

var (
	pixelRail    = [pixelSteps + 1]string{0: Divider, pixelSteps: ButtonSelectedBackground}
	pixelThumb   = [pixelSteps + 1]string{0: Muted, pixelSteps: SwitchOnThumb}
	capsuleRail  = [capsuleSteps + 1]string{0: Divider, capsuleSteps: CapsuleOnRail}
	capsuleThumb = [capsuleSteps + 1]string{0: Foreground, capsuleSteps: CapsuleThumb}
)

// SwitchColors returns the rail and thumb for a position between off and on.
func SwitchColors(capsule bool, position float64) (string, string) {
	rail, thumb := pixelRail[:], pixelThumb[:]
	if capsule {
		rail, thumb = capsuleRail[:], capsuleThumb[:]
	}
	last := len(rail) - 1
	i := min(last, max(0, int(math.Round(position*float64(last)))))
	return rail[i], thumb[i]
}

// SwitchHoverColors keeps the resting track neutral when off and blue when on.
func SwitchHoverColors(capsule, on bool) (string, string) {
	if !on {
		return ButtonSecondaryHoverBackground, PageTitleForeground
	}
	if capsule {
		return CapsuleOnRailHover, ButtonTextHoverForeground
	}
	return ButtonSelectedHoverBackground, SelectEmphasis
}

// Interpolate each palette independently. Only register intermediate colors,
// leaving the carefully selected endpoint indices and all other roles intact.
func addSwitchColors(swatches map[color.RGBA]themeSwatches) {
	// Use the same nine hand-picked ANSI 256 stops at either resolution.
	const last256 = 8
	type indices [last256 + 1]ansi.IndexedColor
	add := func(ramp []string, dark256, light256 indices) {
		last := len(ramp) - 1
		from := swatches[rgba(lipgloss.Color(ramp[0]))]
		to := swatches[rgba(lipgloss.Color(ramp[last]))]
		dark := lipgloss.Blend1D(len(ramp), from.dark.rgb, to.dark.rgb)
		light := lipgloss.Blend1D(len(ramp), from.light.rgb, to.light.rgb)
		dark256[0], dark256[last256] = from.dark.indexed, to.dark.indexed
		light256[0], light256[last256] = from.light.indexed, to.light.indexed
		for i := 1; i < last; i++ {
			j := (i*last256 + last/2) / last
			d, l := rgba(dark[i]), rgba(light[i])
			ramp[i] = fmt.Sprintf("#%02x%02x%02x", d.R, d.G, d.B)
			if _, exists := swatches[d]; !exists {
				swatches[d] = themeSwatches{
					dark:  terminalSwatch{d, dark256[j], from.dark.basic},
					light: terminalSwatch{l, light256[j], from.light.basic},
				}
			}
		}
	}

	// Directly quantizing near-neutral colors can flash saturated hues in
	// the middle of the transition, even for a fixed Mist thumb.
	add(pixelRail[:], indices{1: 238, 239, 239, 239, 240, 240, 24}, indices{1: 252, 252, 188, 188, 188, 189, 189})
	add(pixelThumb[:], indices{1: 249, 146, 146, 146, 146, 146, 117}, indices{1: 240, 240, 240, 240, 24, 24, 24})
	add(capsuleRail[:], indices{1: 239, 240, 60, 60, 60, 67, 67}, indices{1: 252, 152, 152, 110, 110, 110, 74})
	add(capsuleThumb[:], indices{1: 253, 254, 254, 254, 255, 255, 231}, indices{1: 237, 237, 237, 237, 237, 237, 237})
}
