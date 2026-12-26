package logs

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
)

func (m *Model) Hints(locale i18n.Localizer, focus string, coreIdle, streamAvailable bool) shortcuts.Hints {
	tr := locale.T
	if m.editing {
		return shortcuts.Legend(tr("navigation.logs.searching"))
	}
	state := "pause"
	if m.paused {
		state = "resume"
	}
	var parts shortcuts.Hints
	action := ""
	switch focus {
	case "logs.search":
		action = "search"
	case "logs.reset-search":
		action = "reset"
	case "logs.reset-filters":
		parts.Group(tr("empty.clear_filters_hint"))
	case "logs.follow":
		action = state
	case "logs.clear":
		action = "clear"
	case "logs.latest":
		action = "latest"
	case "logs.level":
		action = "level"
	case "logs.case", "logs.word", "logs.regex":
		action = strings.TrimPrefix(focus, "logs.")
	}
	if action != "" {
		parts.Add(shortcuts.Activate, tr("navigation.logs.action."+action))
	}
	parts.Add(shortcuts.Search, tr("navigation.logs.search"))
	if !coreIdle && (m.reconnecting || m.err != nil) {
		parts.Add(shortcuts.Reconnect, tr("navigation.logs.reconnect"))
	}
	if m.matchedCount() > 0 {
		parts.Group(tr("navigation.logs.browse"))
		parts.Add(shortcuts.WrapLogs, tr("navigation.logs.wrap"))
	}
	if m.canJumpToLatest() {
		parts.Add(shortcuts.Latest, tr("navigation.logs.latest"))
	}
	if m.CanPause(streamAvailable) {
		parts.Add(shortcuts.PauseLogs, tr("navigation.logs."+state))
		if focus == "logs.list" {
			parts.Group(tr("navigation.logs.space." + state))
		}
	}
	parts.Group(tr("navigation.logs.controls"))
	return parts
}
