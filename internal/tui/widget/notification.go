package widget

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type NotificationStyle uint8

const (
	NotificationPlain NotificationStyle = iota
	NotificationRail
)

// Notification paints a card row. The caller owns the message, wrapping,
// actions and lifetime. Both styles leave those cell coordinates unchanged.
type Notification struct {
	Style                          NotificationStyle
	Foreground, Background, Signal string
}

func (n Notification) Row(content string, width, inset int) string {
	inset = max(0, min(inset, width))
	if n.Style == NotificationRail && inset > 0 {
		content = theme.Render("▎", n.Signal, n.Background, false) + strings.Repeat(" ", inset-1) + content
	} else {
		content = strings.Repeat(" ", inset) + content
	}
	return theme.Render(layout.Pad(content, max(0, width)), n.Foreground, n.Background, false)
}
