package theme

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	// Components use Mariana colors. The renderer maps them to the active
	// terminal palette. See docs/theme-mariana.md for the color roles.
	Background              = "#2e3842"
	ShellBackground         = "#303841"
	Panel                   = "#262d34"
	YAMLEditorBackground    = "#2d3842"
	GridCardBackground      = "#29323a"
	Raised                  = "#3a424a"
	ModalBackground         = "#313b46"
	ModalRowHover           = "#29333d"
	ModalRowHighlight       = "#212d39"
	ModalRowSelected        = "#405971"
	TooltipBackground       = "#171d24"
	SidebarBackground       = "#1d2227"
	InputBackground         = "#282b2f"
	Foreground              = "#d8dee9"
	PageTitleForeground     = "#f2f4f8"
	PageTitleMarker         = "#708ca8"
	Muted                   = "#a9afbc"
	Disabled                = "#7b8896"
	Border                  = "#647382"
	Divider                 = "#444c54"
	TabDivider              = "#353d46"
	Accent                  = "#85b3e0"
	OverviewAddressColor    = "#ed96c5"
	WebsiteSlowLatency      = "#e9cf76"
	Focus                   = "#f9ae58"
	SelectionBackground     = "#4c5864"
	SelectionForeground     = Foreground
	SelectEmphasis          = "#a8d2ff" // Keep arrows and checkmarks legible on highlighted select backgrounds.
	HoverBackground         = "#3c444c"
	PrimaryButtonBackground = "#5c99d6"
	PrimaryButtonForeground = SidebarBackground
	Success                 = "#99c794"
	Warning                 = Focus
	Error                   = "#f28d92"
	Info                    = Accent

	// Buttons keep their own interaction colors so changing an action does not
	// also restyle list rows, navigation or other selected surfaces.
	ButtonSecondaryBackground      = "#414c57"
	ButtonSecondaryHoverBackground = "#4f5f6d"
	ButtonTextHoverForeground      = "#ffffff"
	ButtonAccentHoverForeground    = "#9ac1e7"
	ButtonHoverBackground          = "#46515c"
	ButtonSelectedBackground       = "#425d78"
	ButtonSelectedHoverBackground  = "#46617b"
	ButtonPrimaryHoverBackground   = "#6aa4df"
	ButtonDangerForeground         = "#f5a3a8"
	ButtonDangerHoverBackground    = "#493940"

	ModalButtonSecondaryBackground      = "#4e5b67"
	ModalButtonSecondaryHoverBackground = "#54616d"

	ModalButtonAccentBackground      = "#3c536a"
	ModalButtonAccentHoverBackground = "#455e77"
	ModalButtonAccentForeground      = "#cee2fa"

	ProxyNodeSelectedBackground = "#3d546b"
	ProxyCurrentMember          = "#c0c7d2"
	ProxyNodeEmphasizedBlue     = "#b8cfec"
	ProxyNodeEmphasizedMeta     = "#cfd5df"
	ProxyNodeEmphasizedFast     = "#b8dfb3"
	ProxyNodeEmphasizedSlow     = "#ffcc83"
	ProxyNodeEmphasizedError    = "#f8b5b8"

	SwitchOnThumb      = "#a8cff2"
	CapsuleOnRail      = "#528ac3"
	CapsuleOnRailHover = "#5b94d6"
	CapsuleThumb       = "#f8fbff"
)

const (
	BackdropBackground = SidebarBackground
	BackdropText       = Disabled
)

// Neutral fields stand out from both a card and a raised dialog.
func SelectSurface(parent string, hovered, inactive bool) string {
	if inactive {
		return parent
	}
	if hovered {
		return ButtonHoverBackground
	}
	if parent == ModalBackground || parent == Raised {
		return Panel
	}
	return Raised
}

func FilledFieldSurface(hovered, inactive bool) string {
	if inactive {
		return Panel
	}
	if hovered {
		return ButtonSecondaryHoverBackground
	}
	return Raised
}

func Render(s, foreground, background string, dimmed bool) string {
	if dimmed {
		return Backdrop(s)
	}
	style := lipgloss.NewStyle().Foreground(lipgloss.Color(foreground)).Background(lipgloss.Color(background))
	if strings.Contains(s, "\x1b[") {
		open, _, _ := strings.Cut(style.Render("x"), "x")
		s = RestoreAfterReset(s, open)
	}
	return style.Render(s)
}

// RestoreAfterReset keeps the enclosing surface or underline across nested
// spans. Only full SGR resets clear all attributes.
func RestoreAfterReset(s, open string) string {
	if open == "" {
		return s
	}
	s = strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+open)
	return strings.ReplaceAll(s, ansi.ResetStyle, ansi.ResetStyle+open)
}

// Flatten the dashboard's nested styles to an opaque backdrop before compositing the dialog.
func Backdrop(screen string) string {
	return Render(ansi.Strip(screen), BackdropText, BackdropBackground, false)
}

const (
	SettingsRowHover     = "#1d2731"
	SettingsRowHighlight = "#353d45"
)

const (
	IncrementalRuleAddedBackground   = "#2c473c"
	IncrementalRuleRemovedBackground = "#53393f"
)

const (
	TrafficUploadColor   = Focus
	TrafficDownloadColor = "#7baed0"
)

const (
	NoticeSlate     = "#4e6377"
	NoticeText      = "#eff4f8"
	NoticeCheck     = "#c5e8b9"
	NoticeWarning   = "#ffe3a7"
	NoticeErrorFill = "#81524f"
	NoticeErrorText = "#fff2ef"
	NoticeErrorMark = "#ffd2c8"
	// The notification surfaces need lighter accents than ordinary panels.
	NoticeIconHover   = "#bbe2ff"
	NoticeCancelHover = "#ffd9d0"
)
