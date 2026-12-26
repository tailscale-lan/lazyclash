package tui

import (
	"os"
	"strings"

	"github.com/nelvko/lazyclash/internal/profile"
)

func (m *Model) pathForm() bool {
	return m.form == "source" || (m.profileFieldsForm() && m.profileDialogs.fields.source.Focused() && !m.privateProfileSource())
}

func (m *Model) pathInputValue() string {
	if m.profileFieldsForm() {
		return m.profileDialogs.fields.source.Value()
	}
	return m.input.Value()
}

func (m *Model) setPathInputValue(value string) {
	if m.profileFieldsForm() {
		m.profileDialogs.fields.source.SetValue(value)
		m.profileDialogs.fields.source.CursorEnd()
		return
	}
	m.input.SetValue(value)
	m.input.CursorEnd()
}

// A directory continues browsing; only a file can reach the import use case.
func (m *Model) browsePathDirectory() bool {
	value := strings.TrimSpace(m.pathInputValue())
	if value == "" || profile.IsRemoteSource(value) {
		return false
	}
	path, err := profile.NormalizeSource(value)
	if err != nil {
		if m.profileFieldsForm() {
			m.profileSourceError(m.localizeError(err))
		} else {
			m.failure = m.localizeError(err)
		}
		return true
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		if !strings.HasSuffix(value, "/") {
			m.setPathInputValue(value + "/")
		}
		return true
	}
	return false
}
