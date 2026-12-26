package tui

import (
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
)

var toggleKeyHintsKey = shortcuts.HideHints.Binding

type keyHintsState struct {
	hidden, pending bool
	showPending     bool
	generation      uint64
	originPage      string
}

type keyHintsProgressMsg struct{ generation uint64 }

type keyHintsSavedMsg struct {
	generation uint64
	hidden     bool
	err        error
}

func (m *Model) saveKeyHints(hidden bool) tea.Cmd {
	if m.keyHints.pending || m.quitting || m.keyHints.hidden == hidden {
		return nil
	}
	m.keyHints.pending = true
	m.keyHints.originPage = m.page
	m.keyHints.generation++
	id, previous := m.keyHints.generation, m.keyHints.hidden
	backend, parent := m.backend, m.ctx
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, 3*time.Second)
		defer cancel()
		observed := hidden
		err := backend.SaveKeyHintsPreference(ctx, hidden)
		if err != nil {
			// The write may have published the preference before returning an
			// error. Read it back, keeping the last observation if that also fails.
			readCtx, stop := context.WithTimeout(parent, 3*time.Second)
			defer stop()
			prefs, readErr := backend.ReadPreferences(readCtx)
			if readErr == nil {
				observed = prefs.HideKeyHints
			} else {
				observed = previous
				err = errors.Join(err, readErr)
			}
		}
		return keyHintsSavedMsg{generation: id, hidden: observed, err: err}
	}
}

func (m *Model) acceptKeyHintsSaved(msg keyHintsSavedMsg) tea.Cmd {
	if !m.keyHints.pending || msg.generation != m.keyHints.generation {
		return nil
	}
	m.keyHints.pending, m.keyHints.showPending = false, false
	if m.keyHints.hidden != msg.hidden {
		m.keyHints.hidden = msg.hidden
		if m.page == "settings" && m.keyHints.originPage == "settings" {
			m.animateSwitch("key-hints.toggle", !msg.hidden)
		}
		m.revealContentFocus()
	}
	const key = "key-hints.save"
	if msg.err == nil {
		m.resolveNotificationIssue(key)
	} else if m.ctx.Err() == nil && !m.quitting {
		n := &m.notification
		n.nextOperation++
		n.Publish(notice.Item{
			Operation: n.nextOperation, Key: key, Page: m.keyHints.originPage,
			Kind: "warning", Message: m.tr("keyHints.saveFailed", m.localizeError(msg.err)),
		}, n.Index(0, key))
	}
	if m.quitting && !m.busy {
		return tea.Quit
	}
	return nil
}
