package tui

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestEditorPreferenceCanBeSetAndReturnedToAutomatic(t *testing.T) {
	dir := t.TempDir()
	testutil.NoError(t, os.WriteFile(filepath.Join(dir, "vi"), []byte("#!/bin/sh\n"), 0700))
	t.Setenv("PATH", dir)
	t.Setenv("VISUAL", "vi -f")
	t.Setenv("EDITOR", "")
	b := &fakeBackend{}
	m := ready(b)
	m.page = "settings"
	m.focus = "editor.configure"
	for _, value := range []string{"vi -f", ""} {
		m, _ = update(m, special(tea.KeyEnter))
		if m.form != "editor-preference" || m.input.Value() != b.prefs.Editor {
			t.Fatal("editor form lost current selection")
		}
		if m.input.Placeholder != "vi -f" {
			t.Fatalf("empty editor preference did not show the effective command: %q", m.input.Placeholder)
		}
		m.input.SetValue(value)
		var cmd tea.Cmd
		m, cmd = update(m, special(tea.KeyEnter))
		if cmd == nil {
			t.Fatalf("saving %q returned no command: busy=%v failure=%s", value, m.busy, m.failure)
		}
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			msg = batch[0]()
		}
		updated, _ := update(m, msg)
		if updated.form != "" || updated.editorPreference != value || b.prefs.Editor != value {
			t.Fatalf("editor preference did not persist: %q", value)
		}
		// Start another model to verify startup reads the saved command.
		m = ready(b)
		m.page, m.focus = "settings", "editor.configure"
		if m.editorPreference != value {
			t.Fatal("reopened TUI did not read preference")
		}
	}
}

func TestEditorRowFocusAfterMouseAndKeyboardActivation(t *testing.T) {
	const editor = "editor.configure"
	m := ready(&fakeBackend{})
	directionCleanup(t, &m)
	m.page, m.focus = "settings", "settings.language"
	m.layout()
	row := func() string {
		hit := findTarget(t, m, editor)
		return ansi.Cut(strings.Split(m.screen, "\n")[hit.Y], hit.X, hit.X+hit.W)
	}
	normal := row()
	cancel := func() {
		t.Helper()
		if m.form != "editor-preference" {
			t.Fatal("editor dialog did not open")
		}
		m, _ = update(m, special(tea.KeyEscape))
		if m.form != "" || m.focus != editor {
			t.Fatalf("cancel should return to the editor row, got form %q, focus %q", m.form, m.focus)
		}
	}
	m, _ = clickTarget(t, m, editor)
	m, _ = update(m, key("x"))
	cancel()
	if row() != normal {
		t.Fatal("mouse-opened editor left a visible focus marker or background after cancel")
	}

	m, _ = update(m, special(tea.KeyTab))
	if m.focus == editor {
		t.Fatal("Tab did not advance from the editor row")
	}
	m, _ = update(m, shiftTab())
	focused := row()
	if m.focus != editor || !strings.HasPrefix(ansi.Strip(focused), "›") {
		t.Fatal("tabbing back did not visibly focus the editor row")
	}
	m, _ = update(m, special(tea.KeyEnter))
	cancel()
	if row() != focused {
		t.Fatal("keyboard-opened editor lost its visible focus after cancel")
	}
	m, _ = clickTarget(t, m, editor)
	cancel()
	if row() != normal {
		t.Fatal("clicking the keyboard-focused editor should return it to its normal appearance")
	}
	m, _ = update(m, special(tea.KeyEnter))
	cancel()
	if row() != focused {
		t.Fatal("reopening with Enter should restore visible keyboard focus")
	}
}

func TestEditorDialogKeepsFeedbackAboveActionButtons(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		m := ready(&fakeBackend{})
		m.page, m.focus, m.locale = "settings", "editor.configure", i18n.New(language)
		m.openEditorPreference()
		m.input.SetValue("nvim -f")
		for _, size := range [][2]int{{160, 45}, {40, 16}, {24, 10}, {24, 7}} {
			m.width, m.height = size[0], size[1]
			for _, failure := range []string{"", m.tr("editor.unavailable")} {
				m.failure = failure
				view, hits := m.renderProfileForm("")
				assertCanvas(t, view, m.width, m.height)
				field := findTarget(t, Model{targets: hits}, "import-input")
				lines := strings.Split(ansi.Strip(view), "\n")
				for i, line := range lines {
					lines[i] = strings.TrimSpace(ansi.Cut(line, field.X, field.X+field.W))
				}
				icon := findTarget(t, Model{targets: hits}, layout.TooltipPrefix+formInputID)
				if !strings.HasPrefix(lines[icon.Y], m.tr("settings.editorCommand")+" ⓘ") || icon.Tooltip.Text != m.tr("settings.editorHint") {
					t.Fatalf("%s %v: missing editor help: %q", language, size, lines)
				}
				if failure == "" {
					if !strings.Contains(strings.Join(lines, "\n"), m.tr("settings.editorBlank")) || strings.Contains(ansi.Strip(view), "$VISUAL") {
						t.Fatalf("%s %v: expected only the short editor rule: %q", language, size, lines)
					}
				} else if feedback := lines[field.Y+field.H]; feedback == "" || !strings.HasPrefix(failure, strings.TrimSuffix(feedback, "…")) {
					t.Fatalf("%s %v: missing error below field: %q", language, size, feedback)
				}
				cancel := findTarget(t, Model{targets: hits}, formCancelID)
				save := findTarget(t, Model{targets: hits}, formSubmitID)
				if cancel.Y <= field.Y+field.H || save.Y < cancel.Y || save.Y == cancel.Y && save.X <= cancel.X {
					t.Fatalf("%s %v: misplaced dialog actions: %v %v", language, size, cancel, save)
				}
				if strings.Contains(ansi.Strip(view), "Enter") {
					t.Fatalf("%s %v: keyboard hints inside dialog", language, size)
				}
			}
		}
	}
}

func TestEditorButtonsAndKeyHintsFollowFocus(t *testing.T) {
	b := &fakeBackend{}
	m := ready(b)
	m.page, m.focus = "settings", "editor.configure"
	m.width, m.height = 80, 24
	m.layout()
	m, _ = clickTarget(t, m, "editor.configure")
	m, _ = update(m, paste("vi"))
	check := func(id, label string) {
		t.Helper()
		rows := strings.Split(ansi.Strip(m.screen), "\n")
		hint := "Enter " + m.tr(label)
		if m.inputFocus != id || !strings.Contains(rows[len(rows)-1], hint) ||
			strings.Contains(strings.Join(rows[:len(rows)-1], "\n"), hint) {
			t.Fatalf("expected %s once at screen bottom for %s:\n%s", hint, id, strings.Join(rows, "\n"))
		}
	}
	check(formInputID, "profile_settings.save")
	m, _ = update(m, special(tea.KeyTab))
	check(formClearID, "navigation.hints.clear")
	m, _ = update(m, special(tea.KeyEnter))
	if m.inputFocus != formInputID || m.input.Value() != "" {
		t.Fatal("clearing the field did not return to editing")
	}
	m, _ = update(m, special(tea.KeyTab))
	check(formCancelID, "profiles.create_cancel")
	m, _ = update(m, paste("ignored"))
	if m.input.Value() != "" || m.View().Cursor != nil {
		t.Fatal("a footer button accepted text input")
	}
	m, _ = update(m, special(tea.KeyTab))
	check(formSubmitID, "profile_settings.save")
	m, _ = update(m, shiftTab())
	check(formCancelID, "profiles.create_cancel")
	m, _ = update(m, special(tea.KeyEnter))
	if m.form != "" || m.focus != "editor.configure" {
		t.Fatal("cancel did not restore the settings row")
	}

	m.keyHints.hidden = true
	m, _ = update(m, special(tea.KeyEnter), paste("vi -f"))
	if strings.Contains(ansi.Strip(m.screen), "Enter "+m.tr("profile_settings.save")) {
		t.Fatal("hidden footer still painted a shortcut")
	}
	m, save := clickTarget(t, m, formSubmitID)
	if save == nil || !m.busy {
		t.Fatal("clicking Save did not start the write")
	}
	msg := save()
	if batch, ok := msg.(tea.BatchMsg); ok {
		msg = batch[0]()
	}
	m, _ = update(m, msg)
	if m.form != "" || b.prefs.Editor != "vi -f" || m.focus != "editor.configure" {
		t.Fatal("mouse save did not persist the command and return to its row")
	}
}
