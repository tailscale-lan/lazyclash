package tui

import (
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
)

func TestProfilePasteMouseInsertsAtCursor(t *testing.T) {
	for _, width := range []int{120, 60, 40, 24} {
		model := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, width, 24)
		model.activate("profiles.url")
		model, _ = update(model, tea.PasteMsg{Content: "https://example.invalid/.yaml"})
		model, _ = update(model, special(tea.KeyEnd))
		for range len(".yaml") {
			model, _ = update(model, special(tea.KeyLeft))
		}
		field := findTarget(t, model, "profiles.url")
		paste := findTarget(t, model, "profiles.url.paste")
		if paste.Tooltip.MessageKey != "profiles.paste" || !paste.Tooltip.OnFocus {
			t.Fatal("expected the short paste action on hover and focus")
		}
		if width == 24 {
			if paste.Y != field.Y+field.H || paste.X+paste.W != field.X+field.W {
				t.Fatalf("narrow field did not wrap the paste button to its right edge: %+v %+v", field, paste)
			}
		} else if paste.Y != field.Y+1 || paste.X <= field.X+2+field.InputWidth || paste.X+paste.W >= field.X+field.W {
			t.Fatalf("width %d: paste button overlaps the editor or frame: %+v %+v", width, field, paste)
		}

		reply := tea.ClipboardMsg{Content: "测试-q123", Selection: ansi.SystemClipboard}
		model, _ = update(model, reply)
		if model.profilesUI.URL.Value() != "https://example.invalid/.yaml" {
			t.Fatal("an unsolicited clipboard reply changed the URL")
		}
		model, command := click(model, paste)
		if command == nil || model.profilesUI.PasteDeadline.IsZero() || model.focus != "profiles.url" {
			t.Fatalf("width %d: paste click did not request clipboard access and focus the URL", width)
		}
		model, _ = update(model, reply)
		if model.profilesUI.URL.Value() != "https://example.invalid/测试-q123.yaml" || model.busy || model.page != "profiles" ||
			model.focus != "profiles.url" || !model.profilesUI.PasteDeadline.IsZero() {
			t.Fatalf("width %d: reply did not edit the URL in place: %q", width, model.profilesUI.URL.Value())
		}
	}
}

func TestProfilePasteFailurePreservesDraftAndAllowsTerminalPaste(t *testing.T) {
	for _, scenario := range []string{"empty reply", "timeout"} {
		t.Run(scenario, func(t *testing.T) {
			model := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, 160, 24)
			model.activate("profiles.url")
			model, _ = update(model, tea.PasteMsg{Content: "https://example.invalid/"})
			model, _ = update(model, special(tea.KeyTab))
			model, _ = update(model, special(tea.KeyTab))
			model, _ = update(model, special(tea.KeyEnter))
			deadline := model.profilesUI.PasteDeadline
			if deadline.IsZero() || model.busy {
				t.Fatal("Enter on the paste button did not begin a clipboard request")
			}
			if scenario == "empty reply" {
				model, _ = update(model, tea.ClipboardMsg{Selection: ansi.SystemClipboard})
			} else {
				model, _ = update(model, profiles.PasteTimeout{Deadline: deadline})
			}
			model, _ = update(model, tea.ClipboardMsg{Content: "late", Selection: ansi.SystemClipboard})
			if model.profilesUI.URL.Value() != "https://example.invalid/" || model.busy {
				t.Fatal("clipboard failure changed the URL or submitted it")
			}
			if !strings.Contains(ansi.Strip(model.View().Content), model.tr("profiles.clipboard_unavailable")) {
				t.Fatalf("clipboard failure omitted the terminal shortcut hint:\n%s", ansi.Strip(model.View().Content))
			}

			model, _ = update(model, tea.PasteMsg{Content: "manual"})
			if model.profilesUI.URL.Value() != "https://example.invalid/manual" || model.profilesUI.PasteUnavailable {
				t.Fatal("terminal paste did not edit the URL and clear the clipboard hint")
			}
		})
	}
}

func TestProfilePasteDiscardsAbandonedRequest(t *testing.T) {
	model := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, 120, 24)
	model, _ = clickTarget(t, model, "profiles.url.paste")
	oldDeadline := model.profilesUI.PasteDeadline
	model, _ = update(model, special(tea.KeyTab))
	model.activate("profiles.url")
	model, _ = update(model, tea.ClipboardMsg{Content: "abandoned", Selection: ansi.SystemClipboard})
	if model.profilesUI.URL.Value() != "" {
		t.Fatal("a reply after leaving and returning to the field changed the draft")
	}

	model, _ = clickTarget(t, model, "profiles.url.paste")
	model, _ = update(model, profiles.PasteTimeout{Deadline: oldDeadline})
	if model.profilesUI.PasteDeadline.IsZero() || model.profilesUI.PasteUnavailable {
		t.Fatal("an old timer ended the next request")
	}
	model, _ = update(model, tea.PasteMsg{Content: "manual"})
	model, _ = update(model, tea.ClipboardMsg{Content: "late", Selection: ansi.SystemClipboard})
	if model.profilesUI.URL.Value() != "manual" || model.profilesUI.PasteUnavailable {
		t.Fatal("a late reply interfered with terminal paste")
	}
}
