package notice

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// All notification surfaces use the same result text. Errors keep the operation
// next to its cause so independent failures are readable even without color.
func Body(item Item, locale i18n.Localizer, spinner string) string {
	message := strings.TrimSpace(layout.CleanMultiline(item.Message))
	switch item.Kind {
	case "error":
		if item.StandaloneFailure {
			return message
		}
		label := layout.Clean(item.Context)
		if label == "" {
			label = locale.T("notification.error")
		}
		return locale.T("notification.message", label, message)
	case "warning":
		return locale.T("notification.message", locale.T("notification.warning"), message)
	case "working":
		return strings.TrimSpace(layout.Clean(spinner) + " " + message)
	default:
		return message
	}
}

func Extra(item Item) string {
	extra := strings.TrimSpace(layout.CleanMultiline(item.Details))
	if strings.Contains(layout.CleanMultiline(item.Message), extra) {
		return ""
	}
	return extra
}
