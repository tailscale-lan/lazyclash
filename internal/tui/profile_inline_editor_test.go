package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
)

func inlineProfileEditorFixture(t *testing.T, raw string) Model {
	t.Helper()
	m, b := profileClickModel(t, true, false, true, false)
	b.getDocument = func(_ context.Context, id string, kind app.ProfileDocumentKind) (app.ProfileDocument, error) {
		if id != "p-stable-profile-id" || kind != app.ProfileConfiguration {
			t.Fatalf("opened different source: %s/%s", id, kind)
		}
		return app.ProfileDocument{ID: id, Kind: kind, Bytes: []byte(raw)}, nil
	}
	b.saveDocument = func(context.Context, app.ProfileDocument, []byte) error {
		t.Fatal("discard confirmation unexpectedly wrote to the source")
		return nil
	}
	m = profileMenuRightClick(t, m, "profile.0")
	m, cmd := chooseProfileMenuItem(t, m, "edit-config")
	m, _ = update(m, cmd())
	findTarget(t, m, profileEditorText)
	return m
}

func replaceInlineProfileText(m Model, value string) Model {
	m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	m, _ = update(m, tea.PasteMsg{Content: value})
	return m
}

func TestInlineProfileEditorDirtyCancelConfirmsBeforeDiscard(t *testing.T) {
	const original = "mode: rule\n"
	const draft = "# local-only draft\nmode: direct\n"
	for _, entry := range []string{"escape", "mouse"} {
		t.Run(entry, func(t *testing.T) {
			m := replaceInlineProfileText(inlineProfileEditorFixture(t, original), draft)
			showPrompt := func(m Model) Model {
				t.Helper()
				if entry == "escape" {
					m, _ = update(m, special(tea.KeyEscape))
				} else {
					m, _ = clickTarget(t, m, profileEditorCancel)
				}
				e := m.profileDialogs.editor.inline
				if e == nil || !e.dirty || e.focus != profileEditorContinue || e.area.Value() != draft || e.area.Focused() {
					t.Fatal("dirty exit should keep the draft and default to Continue editing")
				}
				findTarget(t, m, profileEditorDiscard)
				if hasAction(m.targets, profileEditorSave) || hasAction(m.targets, profileEditorText) ||
					!strings.Contains(ansi.Strip(m.View().Content), m.tr("customization.confirm.discard")) {
					t.Fatal("confirmation should hide the normal editor controls")
				}
				return m
			}
			assertDraft := func(m Model) {
				t.Helper()
				e := m.profileDialogs.editor.inline
				if e == nil || e.focus != profileEditorText || !e.dirty || !e.area.Focused() || e.area.Value() != draft {
					t.Fatal("returning from confirmation did not restore focused editable text")
				}
			}
			m = showPrompt(m)
			m, _ = update(m, paste("unintended paste"))
			m, cmd := update(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
			if cmd != nil || m.busy {
				t.Fatal("save shortcut escaped the confirmation")
			}
			m, _ = update(m, special(tea.KeyEnter))
			assertDraft(m)

			m = showPrompt(m)
			m, _ = update(m, special(tea.KeyTab))
			if m.profileDialogs.editor.inline.focus != profileEditorDiscard {
				t.Fatal("Tab did not reach the discard action")
			}
			m, _ = update(m, special(tea.KeyEscape))
			assertDraft(m)

			m = showPrompt(m)
			m, _ = clickTarget(t, m, profileEditorContinue)
			assertDraft(m)

			m = showPrompt(m)
			if entry == "escape" {
				m, _ = update(m, special(tea.KeyTab))
				m, _ = update(m, tea.WindowSizeMsg{Width: 12, Height: 4})
				m, _ = update(m, special(tea.KeyEnter))
				if m.form != "profile-document" {
					t.Fatal("resize notice allowed an invisible action to discard")
				}
				m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
				m, cmd = update(m, special(tea.KeyEnter))
			} else {
				m, cmd = clickTarget(t, m, profileEditorDiscard)
			}
			if m.form != "" || m.profileDialogs.editor.inline != nil || cmd != nil || m.busy || m.focus != "profile.0" {
				t.Fatal("explicit discard should close without saving and return focus to the subscription")
			}
		})
	}
}

func TestInlineProfileEditorRevertedTextClosesWithoutConfirmation(t *testing.T) {
	const original = "mode: rule\n"
	m := replaceInlineProfileText(inlineProfileEditorFixture(t, original), "mode: direct\n")
	m = replaceInlineProfileText(m, original)
	m, cmd := update(m, special(tea.KeyEscape))
	if m.form != "" || m.profileDialogs.editor.inline != nil || cmd != nil {
		t.Fatal("a draft restored to the original text should close immediately")
	}
}

func TestInlineProfileEditorHeaderOnlyUsesShortMenuWording(t *testing.T) {
	const source = "mode: rule\n"
	for _, tc := range []struct{ lang, title, old string }{
		{i18n.English, "Edit · Office display name", "Edit profile ·"},
		{i18n.Chinese, "编辑 · Office display name", "编辑订阅 ·"},
	} {
		m := inlineProfileEditorFixture(t, source)
		m.locale = i18n.New(tc.lang)
		m.layout()
		plain := ansi.Strip(m.View().Content)
		if !strings.Contains(plain, tc.title) || strings.Contains(plain, tc.old) ||
			m.profileDialogs.editor.inline.area.Value() != source || !hasAction(m.targets, profileEditorText) {
			t.Fatal("inline source title, body, or editor access changed:", tc.lang)
		}
	}
}
