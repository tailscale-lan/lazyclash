package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
)

func TestYAMLEditorTerminalClipboardAppliesOnlyToRequestingDraft(t *testing.T) {
	const source = "mode: rule\n"
	const clipboardText = "mode: direct\r\n"
	ctrlV := tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl}
	for _, scenario := range []string{"accepted", "empty", "invalid characters", "oversize", "caret changed", "selection changed", "draft changed", "key returned", "editor closed", "unrelated selector", "timeout", "manual pasted"} {
		t.Run(scenario, func(t *testing.T) {
			reply := tea.ClipboardMsg{Content: clipboardText, Selection: ansi.SystemClipboard}
			m := inlineProfileEditorFixture(t, source)
			editor := m.profileDialogs.editor.inline
			editor.area.SelectAll()
			m, _ = update(m, reply)
			if editor.area.Value() != source {
				t.Fatal("unsolicited reply changed the editor")
			}
			m, request := update(m, ctrlV)
			r := m.profileDialogs.yamlPaste
			if request == nil || r.editor != editor.area.Model || editor.area.SelectedText() != source || editor.dirty {
				t.Fatal("request did not capture the editor's selection without changing it")
			}
			expected := source
			switch scenario {
			case "accepted":
				expected = "mode: direct\n"
			case "empty":
				reply.Content = ""
			case "invalid characters":
				reply.Content = "\x00\x1b"
			case "oversize":
				reply.Content = strings.Repeat("# note\n", document.MaxLines)
			case "caret changed":
				editor.area.MoveToEnd()
			case "selection changed":
				editor.area.ClearSelection()
			case "draft changed":
				// Simulate a draft revision apart from user-input mutation.
				expected = "# different draft revision\n"
				editor.area.SetValue(expected)
			case "key returned":
				m, _ = update(m, special(tea.KeyTab), shiftTab())
				editor.area.SelectAll()
			case "editor closed":
				m, _ = update(m, special(tea.KeyEscape))
			case "unrelated selector":
				reply.Selection = 'p'
			case "timeout":
				m, _ = update(m, yamlPasteTimeout{deadline: r.deadline})
				if m.failure != m.tr(yamlClipboardFallback) || !m.profileDialogs.yamlPaste.outstanding() {
					t.Fatal("timeout did not offer fallback while holding late-response quarantine")
				}
				m, _ = update(m, ctrlV)
				if m.profileDialogs.yamlPaste.editor != nil {
					t.Fatal("untagged old reply could be retargeted to a new selection")
				}
			case "manual pasted":
				m, _ = update(m, paste("ipv6: true\n"))
				expected = "ipv6: true\n"
			}
			m, _ = update(m, reply)
			if editor.area.Value() != expected {
				t.Fatalf("clipboard changed unexpected bytes: %q", editor.area.Value())
			}
			if scenario == "accepted" && (!editor.dirty || editor.area.HasSelection()) {
				t.Fatal("accepted clipboard content did not follow the real editor dirty/selection path")
			}
			switch scenario {
			case "empty", "timeout":
				if m.failure != m.tr(yamlClipboardFallback) || editor.area.SelectedText() != source {
					t.Fatal("clipboard unavailable hint or selection was not preserved")
				}
				m, _ = update(m, paste("native: true\n"))
				if editor.area.Value() != "native: true\n" || m.failure != "" {
					t.Fatal("native terminal paste fallback did not work")
				}
			case "invalid characters":
				if m.failure != m.tr("yaml_editor.paste_invalid") || editor.area.SelectedText() != source {
					t.Fatal("invalid clipboard characters must not erase selection")
				}
			case "oversize":
				if m.failure != m.tr("profile_editor.inline_paste_limit") || editor.area.SelectedText() != source {
					t.Fatal("oversize clipboard data did not use the atomic paste guard")
				}
			}
		})
	}
}

func TestYAMLEditorTerminalClipboardCannotCrossIntoProfileURL(t *testing.T) {
	const src = "mode: rule\n"
	const url = "https://fixture.invalid/profile.yaml"
	osc := func(text string) tea.ClipboardMsg {
		return tea.ClipboardMsg{Content: text, Selection: ansi.SystemClipboard}
	}
	m := inlineProfileEditorFixture(t, src)
	m, _ = update(m, tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	m, _ = update(m, special(tea.KeyEscape))
	if m.form != "" || !m.profileDialogs.yamlPaste.outstanding() {
		t.Fatal("closing editor did not quarantine its outstanding request")
	}
	m, _ = clickTarget(t, m, "profiles.url.paste")
	if !m.profilesUI.PasteUnavailable || !m.profilesUI.PasteDeadline.IsZero() {
		t.Fatal("URL must use native paste while abandoned YAML request is outstanding")
	}
	m, _ = update(m, osc(src))
	if m.profilesUI.URL.Value() != "" || m.profileDialogs.yamlPaste.outstanding() {
		t.Fatal("late YAML clipboard data escaped into the source URL field")
	}
	m, _ = clickTarget(t, m, "profiles.url.paste")
	m, _ = update(m, osc(url))
	if m.profilesUI.URL.Value() != url {
		t.Fatal("URL paste did not become available once abandoned request was drained")
	}
}
