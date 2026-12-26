package notice

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type Palette struct {
	Background, foreground, Signal, marker string
}

func Colors(kind string) Palette {
	switch kind {
	case "done":
		return Palette{theme.NoticeSlate, theme.NoticeText, theme.NoticeCheck, widget.IconCheck}
	case "error":
		return Palette{theme.NoticeErrorFill, theme.NoticeErrorText, theme.NoticeErrorMark, widget.IconAlert}
	case "warning":
		return Palette{theme.NoticeSlate, theme.NoticeText, theme.NoticeWarning, widget.IconAlert}
	case "info":
		return Palette{theme.NoticeSlate, theme.NoticeText, theme.NoticeText, widget.IconInfo}
	default: // Working notifications already include a spinner.
		return Palette{theme.NoticeSlate, theme.NoticeText, theme.NoticeText, ""}
	}
}

func (p Palette) prefix(icons widget.Icons) string {
	if p.marker == "" {
		return ""
	}
	return theme.Render(icons.Prefix(p.marker), p.Signal, p.Background, false)
}

func (p Palette) button(id, label string, kind widget.ButtonKind, width int, o View) string {
	label = layout.Crop(strings.Trim(label, "[] "), max(1, width-4))
	options := widget.ButtonOptions{
		Kind: kind, Surface: p.Background, TextColor: p.foreground,
		Focused: o.Focus == id, Hovered: o.Hover == id, Plain: o.PlainButtons,
	}
	if kind == widget.ButtonIcon {
		switch {
		case strings.HasPrefix(id, "notification.cancel."):
			options.IconHoverColor = theme.NoticeCancelHover
		case p.foreground == theme.Accent:
			options.IconHoverColor = theme.ButtonAccentHoverForeground
		default:
			options.IconHoverColor = theme.NoticeIconHover
		}
	}
	return layout.Crop(widget.Button(label, options), width)
}
