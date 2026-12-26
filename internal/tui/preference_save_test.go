package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func TestPreferenceSaveKeepsDraftOnStaleOrFailedResult(t *testing.T) {
	for _, form := range []string{"editor-preference", clientPreferenceForm} {
		t.Run(form, func(t *testing.T) {
			m := ready(&fakeBackend{})
			m.page = "settings"
			var stale, failed tea.Msg
			err := errors.New("disk full")
			switch form {
			case "editor-preference":
				m.openEditorPreference()
				m.input.SetValue("nvim -f")
				m.saveEditorPreference()
				stale = editorPreferenceSavedMsg{id: m.id - 1, value: "vi"}
				failed = editorPreferenceSavedMsg{id: m.id, value: "nvim -f", err: err}
			case clientPreferenceForm:
				m.openClientSetting(settings.SubscriptionsID)
				m.clientSetting.inputs[0].SetValue("Client/1")
				m.clientSetting.inputs[1].SetValue("80")
				m.saveClientSetting()
				saved := prefs.ClientSettings{SubscriptionTimeoutSeconds: 80}
				stale = clientSettingSaved{id: m.id - 1, value: saved}
				failed = clientSettingSaved{id: m.id, value: saved, err: err}
			}
			draft, ctx := m.input.Value(), m.opCtx
			m, cmd := update(m, stale)
			if cmd != nil || !m.busy || ctx.Err() != nil || m.form != form || m.input.Value() != draft {
				t.Fatal("stale save finished the active job or replaced its draft")
			}
			m, _ = update(m, failed)
			if m.busy || m.job != "" || ctx.Err() == nil || !strings.Contains(m.failure, err.Error()) {
				t.Fatal("failed save did not release its job and report the error")
			}
			if form == clientPreferenceForm && (m.clientSetting.inputs[0].Value() != "Client/1" || m.clientSetting.inputs[1].Value() != "80") {
				t.Fatal("lost client draft")
			}
			if m.form != form || m.input.Value() != draft || m.editorPreference != "" || m.snapshot.ClientSettings != (prefs.ClientSettings{}) {
				t.Fatal("failed save discarded the draft or committed the submitted value")
			}
		})
	}
}

func TestPreferenceSaveQuitWaitsForBothWrites(t *testing.T) {
	for _, first := range []string{"editor", "key-hints"} {
		t.Run(first, func(t *testing.T) {
			m := ready(&fakeBackend{})
			m.page = "settings"
			hints := m.saveKeyHints(true)()
			m.openEditorPreference()
			m.input.SetValue("vi")
			editor := m.saveEditorPreference()()
			if cmd := m.requestQuit(); cmd != nil {
				t.Fatal("quit before either save completed")
			}
			firstMsg, lastMsg := editor, hints
			if first == "key-hints" {
				firstMsg, lastMsg = hints, editor
			}
			m, cmd := update(m, firstMsg)
			if cmd != nil || !m.quitting || m.busy != (first == "key-hints") || m.keyHints.pending != (first == "editor") {
				t.Fatal("first save released quit or settled the other save")
			}
			m, cmd = update(m, lastMsg)
			if m.busy || m.keyHints.pending || m.editorPreference != "vi" || !m.keyHints.hidden {
				t.Fatal("quit lost one of the completed preferences")
			}
			expectQuit(t, cmd)
		})
	}
}

func TestPreferenceSaveReturnsAutoThemeProbe(t *testing.T) {
	m := ready(&fakeBackend{})
	m.page = "settings"
	save := m.changeTheme(prefs.ThemeAuto)
	m, probe := update(m, actionCmd(t, save)())
	if m.busy || m.theme != prefs.ThemeAuto || probe == nil {
		t.Fatal("saving automatic theme did not schedule a terminal background probe")
	}
	msg := probe()
	if batch, ok := msg.(tea.BatchMsg); ok {
		msg = batch[0]()
	}
	if msg != tea.RequestBackgroundColor() {
		t.Fatalf("expected a background probe, got %T", msg)
	}
}

func TestClientPreferenceHelpAndInputUseSameFields(t *testing.T) {
	m := ready(&fakeBackend{})
	m.page = "settings"
	for _, key := range []string{settings.SubscriptionsID, settings.DelayID} {
		m.focus = key
		if m.settingsContextHelp() != m.controlActionHelp(m.tr("settings.editValue", m.tr(m.focus))) {
			t.Fatalf("missing edit hint for %s", key)
		}
		if handled, _ := m.settingsAction(m.focus); !handled || m.clientSetting.id != key || m.clientSetting.inputs[0].Placeholder == "" || m.clientSetting.inputs[1].Placeholder == "" {
			t.Fatalf("missing default or wrong editor for %s", key)
		}
		m.closeClientSetting()
	}
	if handled, _ := m.settingsAction("settings.app.unknown"); handled || m.form != "" {
		t.Fatal("unknown client setting opened an editor")
	}
}
