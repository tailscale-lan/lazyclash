package widget

import (
	"cmp"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type ButtonKind uint8

const (
	ButtonSecondary ButtonKind = iota
	ButtonModalSecondary
	ButtonModalAccent
	ButtonPrimary
	ButtonText
	ButtonIcon       // Separate focus gutter.
	ButtonInlineIcon // Share the left padding with the focus marker.
	ButtonFlatLabel  // Keep the surface color and emphasize only the label on hover.
	ButtonDanger
	ButtonDangerConfirm
	ButtonSubtle
)

type ButtonOptions struct {
	Kind                 ButtonKind
	Surface              string
	TextColor            string // Optional foreground for modal secondary, text and icon actions.
	IconHoverColor       string // Override the accent for destructive or surface-specific icons.
	Focused, Hovered     bool
	Disabled, Busy       bool
	Selected, Selectable bool
	Plain, Dim, Bold     bool
	Compact, AlignLeft   bool
	// Width is the minimum label width in terminal cells, excluding padding
	// and the focus gutter. Selectable peers pass their longest label width.
	Width int
}

func (o ButtonOptions) FocusGutter() string {
	if o.Kind == ButtonInlineIcon {
		return "" // The icon's face padding doubles as its focus marker.
	}
	marker := " "
	if o.Focused && !o.Disabled {
		marker = IconFocus
	}
	if o.Compact {
		return marker
	}
	return " " + marker
}

func (k ButtonKind) icon() bool {
	return k == ButtonIcon || k == ButtonInlineIcon
}

func (k ButtonKind) flat() bool {
	return k == ButtonText || k == ButtonFlatLabel || k.icon()
}

// Button owns appearance only; callers own activation guards and hit
// regions. Bubbles has no button component, so actions share this small view.
// The focus gutter and face padding also bound the monochrome fallback: focus
// and terminal color capability never move adjacent controls.
func Button(label string, o ButtonOptions) string {
	if o.Surface == "" {
		o.Surface = theme.Background
	}
	neutral := theme.Raised
	if o.Surface == theme.Raised || o.Surface == theme.ModalBackground {
		neutral = theme.Panel
	}
	foreground, background := theme.Foreground, neutral
	bold := o.Bold
	switch o.Kind {
	case ButtonSecondary:
		background = theme.ButtonSecondaryBackground
	case ButtonModalSecondary:
		foreground, background = cmp.Or(o.TextColor, foreground), theme.ModalButtonSecondaryBackground
	case ButtonModalAccent:
		foreground, background = theme.ModalButtonAccentForeground, theme.ModalButtonAccentBackground
	case ButtonPrimary:
		foreground, background, bold = theme.PrimaryButtonForeground, theme.PrimaryButtonBackground, true
	case ButtonText, ButtonFlatLabel:
		foreground, background = cmp.Or(o.TextColor, theme.Accent), o.Surface
	case ButtonIcon, ButtonInlineIcon:
		foreground, background = cmp.Or(o.TextColor, theme.Muted), o.Surface
	case ButtonDanger:
		foreground = theme.ButtonDangerForeground
	case ButtonDangerConfirm:
		foreground, background, bold = theme.PrimaryButtonForeground, theme.Error, true
	}
	selected := o.Selectable && o.Selected
	markerColor := theme.Focus
	if selected {
		foreground, background, bold = theme.Foreground, theme.ButtonSelectedBackground, true
	}
	hovered := o.Hovered && !o.Disabled && !o.Busy
	if hovered {
		switch {
		case o.Kind.icon():
			// The parent owns the whole surface, including the icon padding.
			foreground = cmp.Or(o.IconHoverColor, theme.Accent)
		case o.Kind == ButtonText && foreground == theme.Accent:
			foreground = theme.ButtonAccentHoverForeground
		case o.Kind == ButtonText:
			foreground = theme.ButtonTextHoverForeground
		case selected:
			background = theme.ButtonSelectedHoverBackground
		case o.Kind == ButtonSecondary:
			background = theme.ButtonSecondaryHoverBackground
		case o.Kind == ButtonSubtle:
			background = theme.ButtonSecondaryBackground
		case o.Kind == ButtonModalSecondary:
			background = theme.ModalButtonSecondaryHoverBackground
		case o.Kind == ButtonModalAccent:
			background = theme.ModalButtonAccentHoverBackground
		case o.Kind == ButtonFlatLabel:
			label = lipgloss.NewStyle().Bold(true).Render(label)
		case o.Kind == ButtonPrimary:
			background = theme.ButtonPrimaryHoverBackground
		case o.Kind == ButtonDanger:
			background = theme.ButtonDangerHoverBackground
		case o.Kind == ButtonDangerConfirm:
			background = theme.ButtonDangerForeground
		}
	}
	flat := o.Kind.flat()
	if (o.Disabled || o.Busy) && !selected {
		foreground, background, bold = theme.Muted, neutral, false
		if flat {
			background = o.Surface
		}
		if o.Disabled {
			foreground = theme.Disabled
		}
	}
	padding := max(0, o.Width-ansi.StringWidth(label))
	leftPadding := padding / 2
	if o.AlignLeft {
		leftPadding = 0
	}
	label = strings.Repeat(" ", leftPadding) + label + strings.Repeat(" ", padding-leftPadding)
	left, right := " ", " "
	if o.Plain {
		switch {
		case o.Disabled || o.Busy:
			// Use the same one-cell selection marker as read-only text tabs.
			if selected {
				left = "*"
			}
		case selected:
			left, right = "<", ">"
		case !flat || o.Selectable || (o.Kind.icon() && hovered):
			left, right = "[", "]"
		}
	}
	// Limited palettes may have only one readable red. Reuse the padding
	// cells to show a pointer over the destructive action in those terminals.
	if o.Plain && o.Kind == ButtonDangerConfirm && hovered {
		left, right = ">", "<"
	}
	style := lipgloss.NewStyle().Bold(bold)
	if o.Kind == ButtonInlineIcon {
		// The left padding doubles as the focus marker.
		if o.Focused && !o.Disabled {
			left, right = theme.Render(IconFocus, markerColor, background, o.Dim), " "
		}
		return theme.Render(left+style.Render(label)+right, foreground, background, o.Dim)
	}
	if o.Busy {
		markerColor = theme.Muted
	}
	gutter := theme.Render(o.FocusGutter(), markerColor, o.Surface, o.Dim)
	return gutter + theme.Render(style.Render(left+label+right), foreground, background, o.Dim)
}
