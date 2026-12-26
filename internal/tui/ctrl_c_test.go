package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func assertCtrlCOnlyWarns(t *testing.T, m Model) Model {
	t.Helper()
	// Start on an unarmed input surface, even when a background result
	// arrived after testing the previous surface.
	m, _ = update(m, ctrlCExpired{m.ctrlQuit.deadline})
	got, cmd := update(m, ctrlC())
	if cmd == nil || got.quitting || got.form != m.form || got.focus != m.focus || got.screen != m.screen || len(got.targets) != len(m.targets) {
		t.Fatalf("first Ctrl+C changed the UI: form %q -> %q, focus %q -> %q, quitting %v", m.form, got.form, m.focus, got.focus, got.quitting)
	}
	if !strings.Contains(ansi.Strip(got.View().Content), m.tr(got.ctrlQuit.hint)) {
		t.Fatal("first Ctrl+C failed to display a warning over the current surface")
	}
	return got
}

func confirmCtrlCForTest(m Model) (Model, tea.Cmd) {
	m, _ = update(m, ctrlC())
	return update(m, ctrlC())
}

func TestCtrlCPreservesEditableYAMLDraftSelectionAndFooter(t *testing.T) {
	for _, source := range []bool{true, false} {
		name := "incremental"
		if source {
			name = "subscription"
		}
		t.Run(name, func(t *testing.T) {
			m, editor, textID, cancelID, saveID := editableYAMLFixture(t, source)
			e := editor(m)
			e.MoveToEnd()
			m, _ = update(m, paste("# pending draft\n"))
			e = editor(m)
			e.SelectAll()
			value, selection := e.Value(), e.SelectionState()
			// Exercise the active text and actual Tab stops through the
			// last save control, not just a selected textarea.
			seen := map[string]bool{textID: true}
			m = assertCtrlCOnlyWarns(t, m)
			for range len(m.targets) {
				m, _ = update(m, special(tea.KeyTab))
				focus := m.profileDialogs.customization.Page.Focus
				if source {
					focus = m.profileDialogs.editor.inline.focus
				}
				seen[focus] = true
				m = assertCtrlCOnlyWarns(t, m)
				if focus == saveID {
					break
				}
			}
			for _, id := range []string{textID, yamlToolZoom, yamlToolPaste, yamlToolFormat, cancelID, saveID} {
				if !seen[id] {
					t.Fatalf("did not exercise focus on %q: %v", id, seen)
				}
			}
			if saved := editor(m); saved.Value() != value || saved.SelectionState() != selection {
				t.Fatal("Ctrl+C moved the caret or changed the YAML draft or selection")
			}
			m, _ = update(m, special(tea.KeyEscape))
			if source && !m.profileDialogs.editor.inline.discardPrompt() ||
				!source && m.profileDialogs.customization.Confirmation != "discard" {
				t.Fatal("Escape no longer opened the discard confirmation")
			}
			m = assertCtrlCOnlyWarns(t, m)
			m, _ = update(m, special(tea.KeyEscape))
			if editor(m).Value() != value {
				t.Fatal("confirmation lost the protected draft")
			}
		})
	}
}

func TestCtrlCDoesNotInterruptTerminalPasteAlreadyRequestedByYAML(t *testing.T) {
	m := inlineProfileEditorFixture(t, "mode: rule\n")
	e := m.profileDialogs.editor.inline.area
	e.SelectAll()
	m, _ = update(m, tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	if !m.profileDialogs.yamlPaste.outstanding() {
		t.Fatal("test did not request clipboard access")
	}
	pending := m.profileDialogs.yamlPaste
	m = assertCtrlCOnlyWarns(t, m)
	if m.profileDialogs.yamlPaste != pending || e.SelectedText() != "mode: rule\n" {
		t.Fatal("forwarded Ctrl+C changed the clipboard request or selection")
	}
}

func TestCtrlCCopiesNothingAndDoesNotLeaveRuntimeConfigOrDiff(t *testing.T) {
	m := headerModel("profiles", 128, 36)
	m.snapshot.ConfigReady = true
	m.layout()
	m, cmd := clickTarget(t, m, "profiles.runtime")
	m, _ = update(m, profileJobMessage(t, cmd))
	m = assertCtrlCOnlyWarns(t, m)
	m, _ = update(m, key("/"), key("q"))
	m = assertCtrlCOnlyWarns(t, m)
	if input := m.profileDialogs.runtimeConfig.Input; !input.Focused() || input.Value() != "q" {
		t.Fatal("q is no longer text in runtime search")
	}
	m, _ = update(m, special(tea.KeyEscape))
	m, cmd = update(m, key("q"))
	if m.form != "" || m.quitting || cmd != nil {
		t.Fatal("q should still close the read-only runtime config")
	}

	m = openWorkspaceFooterFixture(t, i18n.English, 128, 36)
	for _, tab := range []string{"source", "effective", "diff"} {
		m, cmd = clickTarget(t, m, overrides.PreviewPrefix+tab)
		findTarget(t, m, overrides.DocumentID)
		m = assertCtrlCOnlyWarns(t, m)
		if tab == "diff" {
			m, _ = update(m, workspaceLocalDiffMessage(t, cmd))
			m = assertCtrlCOnlyWarns(t, m)
		}
	}
	m, cmd = clickTarget(t, m, overrides.OpenDocumentID)
	m, _ = update(m, profileJobMessage(t, cmd))
	m = assertCtrlCOnlyWarns(t, m)
	m, _ = clickTarget(t, m, document.RawDiffID)
	m = assertCtrlCOnlyWarns(t, m)
	m, _ = update(m, special(tea.KeyEscape))
	if m.form != customizationForm {
		t.Fatal("Escape did not return to inline preview")
	}
}

func TestCtrlCQuitsAfterConfirmationFromAnyContext(t *testing.T) {
	t.Run("subscription source input", func(t *testing.T) {
		m := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, 128, 36)
		m, _ = clickTarget(t, m, "profiles.url")
		m, _ = update(m, paste("https://fixture.invalid/subscription"), key("q"))
		m = assertCtrlCOnlyWarns(t, m)
		if m.profilesUI.URL.Value() != "https://fixture.invalid/subscriptionq" {
			t.Fatal("source input content changed")
		}
		m, _ = update(m, special(tea.KeyEscape))
		m, cmd := confirmCtrlCForTest(m)
		if !m.quitting || cmd == nil {
			t.Fatal("confirmed Ctrl+C quit did not return after leaving text entry")
		}
	})
	t.Run("rules search", func(t *testing.T) {
		m := rulesModel(t, &fakeBackend{})
		m, _ = update(m, key("/"), key("q"))
		m = assertCtrlCOnlyWarns(t, m)
		if !m.rules.Editing || m.rules.Search.Value() != "q" {
			t.Fatal("search exited or changed")
		}
	})
	t.Run("wizard help follows field focus", func(t *testing.T) {
		m := headerModel("overview", 128, 36)
		m.wizard.Inline = false
		m.wizard.Open, m.wizard.Step, m.wizard.Focus = true, core.Source, "version-input"
		m.layout()
		if !strings.Contains(m.contextHelp(), "Ctrl+C") {
			t.Fatal("wizard hid the global shortcut while text input is active")
		}
		m = assertCtrlCOnlyWarns(t, m)
		m, cmd := update(m, ctrlC())
		if !m.quitting || cmd == nil {
			t.Fatal("double Ctrl+C did not quit directly from wizard input")
		}
	})
	for _, exit := range []tea.KeyPressMsg{ctrlC(), key("q")} {
		t.Run("overview "+exit.String(), func(t *testing.T) {
			m := headerModel("overview", 128, 36)
			if exit.String() == "ctrl+c" {
				m = assertCtrlCOnlyWarns(t, m)
			}
			m, cmd := update(m, exit)
			if !m.quitting || cmd == nil {
				t.Fatal("normal navigation quit changed")
			}
		})
	}
}

func TestCtrlCConfirmationExpiresAndIgnoresRepeats(t *testing.T) {
	m := headerModel("overview", 80, 24)
	now := time.Unix(100, 0)
	if m.pressCtrlC(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl, IsRepeat: true}, now) != nil || m.ctrlQuit.hint != "" {
		t.Fatal("a repeat armed confirmation by itself")
	}
	m.pressCtrlC(ctrlC(), now)
	first := m.ctrlQuit.deadline
	m.pressCtrlC(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl, IsRepeat: true}, now.Add(100*time.Millisecond))
	if m.quitting || m.ctrlQuit.deadline != first {
		t.Fatal("a repeat counted as the second press or extended the window")
	}
	m.pressCtrlC(ctrlC(), now.Add(ctrlCWindow+time.Millisecond))
	if m.quitting || m.ctrlQuit.deadline == first {
		t.Fatal("a second press after expiry quit instead of rearming")
	}
	m, _ = update(m, ctrlCExpired{first})
	if m.ctrlQuit.hint == "" {
		t.Fatal("the old expiration cleared a new warning")
	}
	expectQuit(t, m.pressCtrlC(ctrlC(), now.Add(ctrlCWindow+2*time.Millisecond)))
}

func TestCtrlCUnrelatedInputOrBlurClearsConfirmation(t *testing.T) {
	for _, event := range []tea.Msg{tea.BlurMsg{}, key("a"), tea.MouseClickMsg{X: 3, Y: 4, Button: tea.MouseLeft}, tea.PasteMsg{Content: "new draft"}} {
		m := inlineProfileEditorFixture(t, "mode: rule\n")
		m = assertCtrlCOnlyWarns(t, m)
		m, _ = update(m, event)
		if m.ctrlQuit.hint != "" {
			t.Fatalf("intervening %T kept the confirmation", event)
		}
		m = assertCtrlCOnlyWarns(t, m)
		if m.quitting {
			t.Fatalf("press after %T unexpectedly quit", event)
		}
	}
}

func TestCtrlCWarnsInOverlaysEvenWithKeyHintsHidden(t *testing.T) {
	m := inlineProfileEditorFixture(t, "mode: rule\n")
	m = replaceInlineProfileText(m, "mode: direct\n")
	m, _ = update(m, special(tea.KeyEscape))
	m.keyHints.hidden = true
	m, _ = update(m, tea.WindowSizeMsg{Width: 24, Height: 16})
	m, _ = update(m, ctrlC())
	if m.ctrlQuit.hint != ctrlCDiscardHint || !m.profileDialogs.editor.inline.discardPrompt() {
		t.Fatal("discard warning must not modify the existing dialog")
	}
	view := m.View()
	hint := strings.Join(strings.Fields(ansi.Strip(view.Content)), " ")
	word := strings.Join(strings.Fields(m.tr(ctrlCDiscardHint)), " ")
	if !strings.Contains(hint, word) || !view.KeyboardEnhancements.ReportEventTypes || !view.ReportFocus {
		t.Fatal("narrow overlay hid the full warning or repeat reporting was not requested")
	}
	m, cmd := update(m, ctrlC())
	if !m.quitting || !m.profileDialogs.editor.inline.discardPrompt() {
		t.Fatal("second press must confirm without another discard prompt")
	}
	expectQuit(t, cmd)
}

func TestCtrlCConfirmedSaveIsNotCanceledAndFailureNeedsDiscardConsent(t *testing.T) {
	for _, discard := range []bool{true, false} {
		m := inlineProfileEditorFixture(t, "mode: rule\n")
		if discard {
			m = replaceInlineProfileText(m, "mode: direct\n")
		}
		ctx := m.newJob("action")
		id := m.id
		m, cmd := confirmCtrlCForTest(m)
		if cmd != nil || !m.ctrlQuit.waiting || m.quitting || ctx.Err() != nil {
			t.Fatal("confirmation must wait without requesting cancellation")
		}
		m, _ = update(m, paste("cannot edit while leaving"))
		// Exercise the failure path with a surviving draft, also covering a
		// transaction which did not have a draft when quit was confirmed.
		e := m.profileDialogs.editor.inline
		e.area.SetValue("mode: direct\n")
		e.dirty = true
		m, cmd = update(m, resultMsg{id: id, err: errors.New("save rolled back")})
		if discard {
			if !m.quitting {
				t.Fatal("explicit discard confirmation did not exit after rollback")
			}
			expectQuit(t, cmd)
		} else {
			if m.quitting || m.ctrlQuit.waiting || m.ctrlQuit.hint != ctrlCRetained ||
				m.failure != "save rolled back" || m.profileDialogs.editor.inline.area.Value() != "mode: direct\n" {
				t.Fatal("a clean-exit confirmation lost a draft that survived the failed save")
			}
			assertCtrlCOnlyWarns(t, m)
		}
	}
}
