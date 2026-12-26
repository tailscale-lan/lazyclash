package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const ctrlCWindow = 2 * time.Second

const (
	ctrlCExitHint    = "navigation.ctrl_c.exit"
	ctrlCDiscardHint = "navigation.ctrl_c.discard"
	ctrlCWaitingHint = "navigation.ctrl_c.waiting"
	ctrlCRetained    = "navigation.ctrl_c.retained"
	ctrlCEnlargeHint = "navigation.ctrl_c.enlarge"
)

type ctrlCState struct {
	deadline time.Time
	hint     string
	waiting  bool
}

type ctrlCExpired struct{ deadline time.Time }

func (m *Model) showTimedCtrlCHint(hint string, now time.Time) tea.Cmd {
	deadline := now.Add(ctrlCWindow)
	m.ctrlQuit = ctrlCState{hint: hint, deadline: deadline}
	return tea.Tick(ctrlCWindow, func(time.Time) tea.Msg {
		return ctrlCExpired{deadline}
	})
}

func (m *Model) pressCtrlC(key tea.KeyPressMsg, now time.Time) tea.Cmd {
	if key.IsRepeat || m.quitting || m.ctrlQuit.waiting {
		return nil
	}
	hint := ctrlCExitHint
	if m.ctrlCHasDraft() {
		hint = ctrlCDiscardHint
	}
	// Never accept consent for a warning that could not be shown in full.
	if m.width < 2 || len(m.ctrlCHintLines(hint)) > m.height {
		return m.showTimedCtrlCHint(ctrlCEnlargeHint, now)
	}
	armed := now.Before(m.ctrlQuit.deadline) &&
		(m.ctrlQuit.hint == hint || m.ctrlQuit.hint == ctrlCDiscardHint && hint == ctrlCExitHint)
	if !armed {
		return m.showTimedCtrlCHint(hint, now)
	}
	if m.ctrlCWaitForWork() {
		m.ctrlQuit = ctrlCState{hint: m.ctrlQuit.hint, waiting: true}
		return nil
	}
	m.ctrlQuit = ctrlCState{}
	return m.requestQuit()
}

// Reads can use the old cancellation path. Default to waiting for any job
// that might write: cancelling the TUI must not interrupt save/apply or rollback.
func (m *Model) ctrlCWaitForWork() bool {
	if m.keyHints.pending {
		return true
	}
	if !m.busy {
		return false
	}
	switch m.job {
	case "refresh", "check-update", "resolve", "prepare", "network",
		"profile.document.read", "profile.document.override-external", "profile.document.edit",
		"profile.settings.load", "profile.customization.load", "profile.customization.preview",
		"profile.customization.document", "profiles.runtime", "ports-load", "ports-prepare",
		"ports-copy", "settings.copyProxyAddress":
		return false
	}
	return true
}

func (m *Model) ctrlCWorkSettled() tea.Cmd {
	if m.ctrlCHasDraft() && m.ctrlQuit.hint != ctrlCDiscardHint {
		// A previous clean-exit confirmation cannot authorize losing a draft
		// left behind by a failed save. Restore input and show a fresh result.
		return m.showTimedCtrlCHint(ctrlCRetained, time.Now())
	}
	m.ctrlQuit = ctrlCState{}
	return m.requestQuit()
}

// Confirming exit leaves the installation running. Only an explicit cancel
// may interrupt it, and exit still waits for the install result and cleanup.
func (m *Model) canCancelInstallOnExit() bool {
	return m.busy && m.job == "install" && m.wizard.Inline && m.wizard.Step == core.Installing &&
		!m.wizard.Cancelling && !m.wizard.ReadingStatus() && m.page == "overview" && m.inputLayer() == layerPage
}

func (m *Model) isInstallCancelOnExit(msg tea.Msg) bool {
	if !m.canCancelInstallOnExit() {
		return false
	}
	switch v := msg.(type) {
	case tea.KeyPressMsg:
		return !v.IsRepeat && v.String() == "esc"
	case tea.MouseClickMsg:
		if v.Button != tea.MouseLeft || m.tooltip.covers(v.X, v.Y) || m.notification.Covers(v.X, v.Y) {
			return false
		}
		hit, ok := layout.Find(m.targets, "setup.cancel")
		return ok && hit.Contains(v.X, v.Y) && v.Y < m.height-len(m.ctrlCHintLines(ctrlCWaitingHint))
	}
	return false
}

func (m *Model) ctrlCHintLines(hint string) []string {
	if hint == "" || m.width <= 0 {
		return nil
	}
	// A sufficiently narrow terminal wraps the warning rather than hiding
	// the text that distinguishes a normal exit from discarding changes.
	text := m.tr(hint)
	if hint == ctrlCWaitingHint && m.canCancelInstallOnExit() {
		text = m.tr("navigation.ctrl_c.install_wait", m.wizard.CancelLabel(m.locale))
	}
	return strings.Split(layout.Wrap(text, m.width-m.ctrlCHintInset()), "\n")
}

func (m *Model) ctrlCHintInset() int {
	if m.width < 24 {
		return 0
	}
	return 2
}

func (m *Model) ctrlCNotice(screen string) (string, int) {
	hint := m.ctrlQuit.hint
	if m.ctrlQuit.waiting {
		hint = ctrlCWaitingHint
	}
	lines := m.ctrlCHintLines(hint)
	if len(lines) == 0 || m.height <= 0 {
		return screen, m.height
	}
	lines = lines[:min(len(lines), m.height)]
	prefix := strings.Repeat(" ", m.ctrlCHintInset())
	for i := range lines {
		lines[i] = theme.Render(layout.Pad(prefix+lines[i], m.width), theme.Warning, theme.ShellBackground, false)
	}
	y := m.height - len(lines)
	return layout.Overlay(screen, strings.Join(lines, "\n"), 0, y, m.width, m.height), y
}

// Text fields that only filter/search are not drafts. Check the actual
// editors even when a menu, viewer, or discard confirmation covers them.
func (m *Model) ctrlCHasDraft() bool {
	c := &m.profileDialogs.customization
	if m.form == customizationForm || c.viewerTitle != "" || c.returnFromDoc {
		if c.Dirty || c.EditorChanged() || c.Page.Name == "input" && c.Text.Value() != "" {
			return true
		}
	}
	switch m.form {
	case "profile-document":
		// The original external editor's recovery file is kept on exit.
		return m.profileDialogs.editor.inline != nil && m.profileDialogs.editor.inline.dirty
	case "profile-settings":
		return m.profileSettingsDirty()
	case "profile-create":
		f := &m.profileDialogs.fields
		return f.source.Value() != "" || f.name.Value() != "" || f.description.Value() != "" || f.userAgent.Value() != ""
	case "source":
		return m.input.Value() != ""
	case "editor-preference":
		return m.input.Value() != m.editorPreference
	case clientPreferenceForm:
		return len(m.clientEdits()) != 0
	case "website-editor":
		e := &m.websiteEditor
		return e.address.Value() != e.original.URL || e.name.Value() != e.original.Name
	}
	if p := &m.network; p.Open {
		if p.Parent != nil && p.Parent.Changed() {
			return true
		}
		if !p.Applied && p.Changed() {
			return true
		}
	}
	if id := m.settings.Number.ID; id != "" {
		_, value, _ := settings.NumberSetting(id, m.snapshot.CoreSettings)
		return m.settings.Number.Input.Value() != value
	}
	w := &m.wizard
	if m.downloads.Open || w.Inline && m.inlineInstallVisible() {
		if m.downloads.Changed() {
			return true
		}
	}
	if (w.Open || w.Inline && m.inlineInstallVisible()) && w.Step == core.Source {
		if w.LocalMode && w.Local.Value() != "" || w.Specific && w.Version.Value() != "" {
			return true
		}
	}
	return m.page == "profiles" && m.profilesUI.URL.Value() != ""
}
