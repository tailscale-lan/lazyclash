package theme

import (
	"image/color"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

const (
	MistCanvas    = "#eef2f5"
	mistSidebar   = "#e0e6eb"
	MistCard      = "#e2e8ee"
	MistSelection = "#d0e1ed"
	MistBody      = "#283746"
	MistMuted     = "#536373"
	MistBlue      = "#2c6293"
	MistGreen     = "#346a3a"
	MistRed       = "#993f42"
	MistAmber     = "#785313"
	mistLine      = "#ccd5dd"
)

type terminalSwatch struct {
	rgb     color.Color
	indexed ansi.IndexedColor
	basic   ansi.BasicColor
}

func (s terminalSwatch) forProfile(profile colorprofile.Profile) color.Color {
	switch profile {
	case colorprofile.ANSI:
		return s.basic
	case colorprofile.ANSI256:
		return s.indexed
	default:
		return s.rgb
	}
}

type themeSwatches struct {
	dark, light terminalSwatch
}

func rgba(c color.Color) color.RGBA {
	return color.RGBAModel.Convert(c).(color.RGBA)
}

var (
	// Mariana shares this foreground with its sidebar background. Mist uses
	// white ink on solid action buttons and a separate color for the sidebar.
	actionLabelSource = rgba(lipgloss.Color(PrimaryButtonForeground))
	mistActionLabel   = terminalSwatch{color.White, 231, 15}
)

// Index the canonical colors once. Each entry pairs Mariana and Mist, with
// explicit indices for 256-color and 16-color terminals respectively.
var interfaceSwatches = func() map[color.RGBA]themeSwatches {
	swatches := make(map[color.RGBA]themeSwatches)
	add := func(source string, dark256 ansi.IndexedColor, dark16 ansi.BasicColor, light string, light256 ansi.IndexedColor, light16 ansi.BasicColor) {
		dark := lipgloss.Color(source)
		swatches[rgba(dark)] = themeSwatches{
			dark:  terminalSwatch{dark, dark256, dark16},
			light: terminalSwatch{lipgloss.Color(light), light256, light16},
		}
	}
	add(Background, 236, 0, MistCanvas, 255, 15)
	add(ShellBackground, 236, 0, MistCanvas, 255, 15)
	add(Panel, 235, 0, MistCard, 254, 7)
	// Mist uses 253 for both hovered dropdowns and the off switch rail.
	add(SettingsRowHover, 234, 0, "#d5dee6", 252, 7)
	add(YAMLEditorBackground, 236, 0, MistCard, 254, 7)
	add(IncrementalRuleAddedBackground, 236, 0, "#d8ecdd", 194, 7)
	add(IncrementalRuleRemovedBackground, 238, 0, "#f6dadd", 224, 7)
	add(GridCardBackground, 235, 0, MistCard, 254, 7)
	add(Raised, 237, 0, "#f8fafb", 231, 15)
	add(ModalBackground, 237, 0, "#f8fafb", 231, 15)
	add(ModalRowHover, 236, 0, "#e4ecf2", 254, 7)
	add(ModalRowHighlight, 235, 0, MistSelection, 189, 7)
	add(ModalRowSelected, 24, 4, "#bfd6eb", 153, 7)
	add(TooltipBackground, 233, 0, "#cfdae3", 252, 7)
	add(SidebarBackground, 234, 0, mistSidebar, 253, 7)
	add(InputBackground, 235, 0, "#f8fafb", 231, 15)
	add(Foreground, 253, 15, MistBody, 237, 0)
	add(PageTitleForeground, 255, 15, MistBody, 237, 0)
	add(PageTitleMarker, 67, 8, MistBlue, 24, 4)
	// Basic gray, green and yellow lack contrast on ANSI16 silver. Use
	// black for ordinary/positive text and purple for the warning/focus cue.
	add(Muted, 249, 7, MistMuted, 240, 0)
	add(Disabled, 245, 8, "#697885", 241, 8)
	add(Border, 244, 8, "#71828f", 243, 8)
	add(Divider, 238, 8, mistLine, 252, 8)
	add(TabDivider, 237, 8, "#d3dbe2", 253, 8)
	add(Accent, 110, 14, MistBlue, 24, 4)
	add(OverviewAddressColor, 211, 13, "#883965", 89, 5)
	add(WebsiteSlowLatency, 222, 11, "#756019", 58, 5)
	add(Focus, 215, 11, MistAmber, 58, 5)
	add(SelectionBackground, 240, 4, MistSelection, 189, 7)
	add(SelectEmphasis, 153, 14, MistBlue, 24, 4)
	add(HoverBackground, 238, 0, "#d9e4eb", 253, 7)
	add(PrimaryButtonBackground, 68, 14, MistBlue, 24, 4)
	add(ButtonSecondaryBackground, 239, 0, "#bbcddc", 251, 7)
	add(ButtonSecondaryHoverBackground, 240, 0, "#d4e1ea", 253, 7)
	add(ModalButtonSecondaryBackground, 240, 0, "#bac6cf", 250, 7)
	add(ModalButtonSecondaryHoverBackground, 59, 0, "#aebbc6", 249, 7)
	add(ModalButtonAccentBackground, 24, 4, "#d6e5f5", 189, 15)
	add(ModalButtonAccentHoverBackground, 25, 4, "#cbdff2", 153, 15)
	add(ModalButtonAccentForeground, 189, 14, "#214973", 18, 4)
	add(ButtonTextHoverForeground, 231, 15, "#172b3d", 235, 0)
	add(ButtonAccentHoverForeground, 111, 14, "#20547f", 18, 12)
	add(Success, 114, 10, MistGreen, 22, 0)
	add(Error, 210, 9, MistRed, 124, 1)
	add(ButtonHoverBackground, 239, 0, "#d9e3eb", 253, 7)
	add(ButtonSelectedBackground, 24, 4, MistSelection, 189, 7)
	add(ButtonSelectedHoverBackground, 25, 4, "#bfd6e6", 152, 7)
	add(ButtonPrimaryHoverBackground, 75, 14, "#255b89", 25, 4)
	add(ButtonDangerForeground, 217, 9, "#702d32", 88, 1)
	add(ButtonDangerHoverBackground, 238, 0, "#ecd9da", 224, 7)
	add(ProxyNodeSelectedBackground, 24, 4, MistSelection, 189, 7)
	add(ProxyCurrentMember, 251, 15, "#465766", 239, 0)
	add(ProxyNodeEmphasizedBlue, 153, 14, MistBlue, 24, 4)
	add(ProxyNodeEmphasizedMeta, 188, 7, MistMuted, 240, 0)
	add(ProxyNodeEmphasizedFast, 157, 10, MistGreen, 22, 0)
	add(ProxyNodeEmphasizedSlow, 222, 11, MistBlue, 24, 4)
	add(ProxyNodeEmphasizedError, 224, 9, MistRed, 124, 1)
	add(SwitchOnThumb, 117, 6, MistBlue, 24, 4)
	// The outer half of the thumb is drawn directly on the card or dialog.
	// On Mist, use dark ink against both that surface and the blue rail.
	add(CapsuleOnRail, 67, 4, "#6ba6d4", 74, 4)
	add(CapsuleOnRailHover, 68, 4, "#509aca", 75, 4)
	add(CapsuleThumb, 231, 15, MistBody, 237, 0)
	add(NoticeSlate, 24, 4, "#d0dce5", 253, 7)
	add(NoticeText, 255, 15, MistBody, 237, 0)
	add(NoticeCheck, 194, 10, MistGreen, 22, 0)
	add(NoticeWarning, 223, 11, MistAmber, 58, 5)
	add(NoticeErrorFill, 95, 1, "#efdcdd", 224, 7)
	add(NoticeErrorText, 255, 15, "#663c42", 95, 0)
	add(NoticeErrorMark, 255, 15, MistRed, 124, 1)
	add(NoticeIconHover, 195, 14, MistBlue, 24, 4)
	add(NoticeCancelHover, 224, 9, MistRed, 124, 1)

	// These accents previously used the terminal library's standard Mariana approximation.
	addApproximate := func(source, light string, indexed ansi.IndexedColor, basic ansi.BasicColor) {
		c := lipgloss.Color(source)
		add(source, ansi.Convert256(c), ansi.Convert16(c), light, indexed, basic)
	}
	addApproximate(SettingsRowHighlight, "#d9e4eb", 253, 7)
	addApproximate(TrafficDownloadColor, MistBlue, 24, 4)
	addSwitchColors(swatches)
	return swatches
}()

// Look up the wordmark gradient after semantic colors.
var mistWordmark = func() map[color.RGBA]terminalSwatch {
	colors := make(map[color.RGBA]terminalSwatch)
	base := lipgloss.Blend1D(len(Wordmark), lipgloss.Color(MistBlue), lipgloss.Color("#566583"))
	for column, light := range base {
		dark := lipgloss.Color(WordmarkColor(column))
		colors[rgba(dark)] = terminalSwatch{light, ansi.Convert256(light), 4}
	}
	return colors
}()

func (p framePalette) color(c color.Color, role int) color.Color {
	if p.profile == colorprofile.Unknown {
		p.profile = colorprofile.TrueColor
	}
	if c == nil || p.profile <= colorprofile.ASCII {
		return nil
	}
	if !p.light && p.profile == colorprofile.TrueColor {
		return c
	}
	// Indexed colors may be customized by the terminal. Only RGB tokens belong
	// to the application's palette, even if an index happens to have the same RGB.
	switch c.(type) {
	case ansi.BasicColor, ansi.IndexedColor:
		return p.profile.Convert(c)
	}
	key := rgba(c)
	if p.light && role == 38 && key == actionLabelSource {
		return mistActionLabel.forProfile(p.profile)
	}
	if swatches, ok := interfaceSwatches[key]; ok {
		if p.light {
			return swatches.light.forProfile(p.profile)
		}
		return swatches.dark.forProfile(p.profile)
	}
	if p.light {
		if swatch, ok := mistWordmark[key]; ok {
			return swatch.forProfile(p.profile)
		}
	}
	return p.profile.Convert(c)
}
