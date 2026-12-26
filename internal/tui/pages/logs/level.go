package logs

import (
	"strconv"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const LevelID = "logs.level"

var logLevelKeys = [...]string{"logs.level_all", "logs.level_info", "logs.level_warn", "logs.level_error"}

func (m *Model) LevelSelect(locale i18n.Localizer) widget.Select {
	items := make([]widget.MenuItem, len(logLevelKeys))
	for level, key := range logLevelKeys {
		items[level] = widget.MenuItem{ID: strconv.Itoa(level), Label: locale.T(key)}
	}
	return widget.Select{Items: items, Value: strconv.Itoa(m.level)}
}

func (m *Model) SelectLevel(id, focus string) Result {
	level, err := strconv.Atoi(id)
	if err != nil || level < 0 || level >= len(logLevelKeys) {
		return Result{}
	}
	f := m.Filters()
	f.Level = level
	return m.SetFilters(f, focus)
}
