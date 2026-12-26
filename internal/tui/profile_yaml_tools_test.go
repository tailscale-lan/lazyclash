package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func editableYAMLFixture(t *testing.T, inline bool) (Model, func(Model) *document.Editor, string, string, string) {
	t.Helper()
	if inline {
		m := inlineProfileEditorFixture(t, "mode: rule\n")
		m, _ = update(m, tea.WindowSizeMsg{Width: 154, Height: 42})
		return m, func(m Model) *document.Editor { return m.profileDialogs.editor.inline.area }, profileEditorText, profileEditorCancel, profileEditorSave
	}
	m, backend := customizationFixtureModel(t)
	m, _ = update(m, tea.WindowSizeMsg{Width: 154, Height: 42})
	m = openWorkspaceEditorFromCard(t, m, "rules")
	for _, id := range []string{yamlToolZoom, yamlToolPaste, yamlToolFormat} {
		if hasAction(m.targets, id) {
			t.Fatalf("form editor unexpectedly exposes YAML tool %q", id)
		}
	}
	m, _ = clickTarget(t, m, overrides.YAMLTabID)
	if backend.saveCount != 0 {
		t.Fatal("opening YAML saved the draft")
	}
	return m, func(m Model) *document.Editor { return &m.profileDialogs.customization.Editor.YAML }, overrides.YAMLTextID, overrides.BackID, overrides.SaveID
}

func TestEditableYAMLZoomPreservesTheDraftAndRestoresAtNarrowWidth(t *testing.T) {
	for _, inline := range []bool{false, true} {
		name := "incremental"
		if inline {
			name = "inline source"
		}
		t.Run(name, func(t *testing.T) {
			m, editor, textID, cancelID, saveID := editableYAMLFixture(t, inline)
			doc := editor(m).Model
			editor(m).MoveToEnd()
			m, _ = update(m, paste("# unsaved draft\n"))
			editor(m).SelectAll()
			selection, row, col := editor(m).SelectedText(), editor(m).Line(), editor(m).Column()
			value, focusBefore := editor(m).Value(), editor(m).Focused()
			assertEditor := func(m Model) {
				t.Helper()
				draft := editor(m)
				if draft.Model != doc || draft.Value() != value || draft.SelectedText() != selection ||
					draft.Line() != row || draft.Column() != col || m.busy {
					t.Fatalf("zoom replaced, saved, or moved the draft: value=%q selection=%q cursor=%d,%d", draft.Value(), draft.SelectedText(), draft.Line(), draft.Column())
				}
				if inline && !m.profileDialogs.editor.inline.dirty || !inline && !m.profileDialogs.customization.HasUnstagedYAML() {
					t.Fatal("zoom cleared the unsaved state")
				}
			}
			assertTools := func(m Model, zoomed bool) layout.Region {
				t.Helper()
				zoom := findTarget(t, m, yamlToolZoom)
				paste := findTarget(t, m, yamlToolPaste)
				format := findTarget(t, m, yamlToolFormat)
				cancel := findTarget(t, m, cancelID)
				save := findTarget(t, m, saveID)
				if zoom.Y != paste.Y || paste.Y != format.Y || zoom.H != 1 || paste.H != 1 || format.H != 1 {
					t.Fatalf("all three tools must share a single terminal row: %+v %+v %+v", zoom, paste, format)
				}
				if zoom.X >= paste.X || paste.X >= format.X || cancel.X >= save.X ||
					format.Y > cancel.Y || format.Y == cancel.Y && format.X+format.W > cancel.X {
					t.Fatalf("tools or edit actions lost their groups: %+v %+v %+v %+v %+v", zoom, paste, format, cancel, save)
				}
				key, glyph := "yaml_editor.zoom", "⛶"
				if zoomed {
					key, glyph = "yaml_editor.unzoom", "❐"
				}
				if zoom.Tooltip.MessageKey != key || !zoom.Tooltip.OnFocus ||
					!strings.Contains(ansi.Strip(m.screen), glyph) {
					t.Fatalf("zoom state is not identifiable: %+v", zoom)
				}
				return zoom
			}
			before := findTarget(t, m, textID)
			m, _ = click(m, assertTools(m, false))
			if full := findTarget(t, m, textID); full.W != m.width-4 || full.W <= before.W || full.H <= before.H {
				t.Fatalf("zoom made no space: old=%+v expanded=%+v", before, full)
			}
			assertEditor(m)
			if editor(m).Focused() != focusBefore {
				t.Fatal("mouse zoom moved keyboard focus")
			}
			assertTools(m, true)

			m, _ = update(m, tea.WindowSizeMsg{Width: 35, Height: 14})
			assertEditor(m)
			assertTools(m, true)
			m, _ = update(m, special(tea.KeyTab))
			focused := m.profileDialogs.customization.Page.Focus
			if inline {
				focused = m.profileDialogs.editor.inline.focus
			}
			if focused != yamlToolZoom {
				t.Fatalf("Tab skipped the leftmost tool: %q", focused)
			}
			m, _ = update(m, special(tea.KeyEnter))
			assertEditor(m)
			if hasAction(m.targets, yamlToolZoom) || !editor(m).Focused() {
				t.Fatal("restore at already-full size left a redundant control or stranded focus")
			}
			for _, id := range []string{yamlToolPaste, yamlToolFormat, cancelID, saveID} {
				findTarget(t, m, id)
			}
			if hasAction(m.targets, profileEditorExternal) {
				t.Fatal("the optional override tool leaked into a source or incremental editor")
			}
		})
	}
}

func TestEditableYAMLUsesOnlyTheRoomAvailable(t *testing.T) {
	for _, tc := range []struct {
		inline        bool
		width, height int
	}{{false, 28, 11}, {true, 24, 9}} {
		m, editor, textID, cancelID, saveID := editableYAMLFixture(t, tc.inline)
		editor(m).MoveToEnd()
		m, _ = update(m, paste("# draft\n"))
		m.failure = "An editor status message long enough to wrap on a small terminal."
		m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
		if hasAction(m.targets, yamlToolZoom) {
			t.Fatal("a naturally full editor offered zoom")
		}
		for _, id := range []string{textID, yamlToolPaste, yamlToolFormat, cancelID, saveID} {
			findTarget(t, m, id)
		}
		if paste, format := findTarget(t, m, yamlToolPaste), findTarget(t, m, yamlToolFormat); paste.Y != format.Y {
			t.Fatalf("minimum-size editor split the tool row: %+v %+v", paste, format)
		}
	}
	m, _, textID, _, _ := editableYAMLFixture(t, false)
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 26})
	normal := findTarget(t, m, textID)
	m, _ = clickTarget(t, m, yamlToolZoom)
	full := findTarget(t, m, textID)
	if normal.W != full.W || full.H != normal.H+2 {
		t.Fatalf("height-only zoom did not correctly reclaim the header: %+v -> %+v", normal, full)
	}
}

func TestEditableYAMLToolbarUsesStableIconsAndFocusMarker(t *testing.T) {
	for _, tc := range []struct {
		inline        bool
		width, height int
	}{{false, 154, 42}, {true, 154, 42}, {false, 28, 11}, {true, 24, 9}} {
		m, editor, textID, cancelID, saveID := editableYAMLFixture(t, tc.inline)
		editor(m).MoveToEnd()
		m, _ = update(m, paste("# draft\n"))
		m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
		m.noColor = true
		m.layout()
		var geometry []layout.Region
		for _, id := range []string{yamlToolPaste, yamlToolFormat, cancelID, saveID} {
			geometry = append(geometry, findTarget(t, m, id))
		}
		paste, format := geometry[0], geometry[1]
		assertIcons := func(m Model, star string, focused bool) {
			t.Helper()
			face := func(hit layout.Region) string {
				line := strings.Split(m.screen, "\n")[hit.Y]
				return ansi.Strip(layout.Slice(line, hit.X, hit.X+hit.W))
			}
			if got := strings.Trim(face(paste), " []"); got != "⎘" || paste.Tooltip.MessageKey != "yaml_editor.paste" {
				t.Fatalf("paste is not a single accessible icon: %q", got)
			}
			starFace := face(format)
			if strings.Trim(starFace, " []›") != star || strings.Contains(starFace, "›") != focused ||
				format.Tooltip.MessageKey != "yaml_editor.format" || !format.Tooltip.OnFocus {
				t.Fatalf("format icon and focus marker should be independent: %q, expected star %q focused=%v", starFace, star, focused)
			}
			for _, original := range geometry {
				if got := findTarget(t, m, original.ID); got != original {
					t.Fatalf("icon state moved control %s: %+v -> %+v", original.ID, original, got)
				}
			}
		}
		assertIcons(m, "✧", false)
		m, _ = update(m, tea.MouseMotionMsg{X: format.X + 1, Y: format.Y})
		assertIcons(m, "✦", false)
		text := findTarget(t, m, textID)
		m, _ = update(m, tea.MouseMotionMsg{X: text.X + 1, Y: text.Y})
		assertIcons(m, "✧", false)
		if hasAction(m.targets, yamlToolZoom) {
			m, _ = update(m, special(tea.KeyTab))
		}
		m, _ = update(m, special(tea.KeyTab)) // Paste.
		m, _ = update(m, special(tea.KeyTab)) // Format.
		assertIcons(m, "✦", true)
	}
}

func TestEditableYAMLFormatKeepsCommentsAndStagesOnlyTheCurrentEditor(t *testing.T) {
	for _, inline := range []bool{false, true} {
		m, editor, _, _, saveID := editableYAMLFixture(t, inline)
		m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
		input := "# preserved comment\nprepend:    []\nappend: []\nremove: []\n"
		key := "prepend: []"
		if inline {
			input, key = "# preserved comment\nmode:    rule\n", "mode: rule"
		}
		m, _ = update(m, tea.PasteMsg{Content: input})
		m, cmd := clickTarget(t, m, yamlToolFormat)
		value := editor(m).Value()
		if cmd != nil || m.busy || m.failure != "" || !strings.Contains(value, key) ||
			!strings.Contains(value, "# preserved comment") || value == input {
			t.Fatalf("inline=%v format did not change only the draft: %q, failure %q", inline, value, m.failure)
		}
		findTarget(t, m, saveID)
		m, _ = update(m, tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
		if editor(m).Value() != input || m.busy {
			t.Fatalf("inline=%v undo did not restore the text before formatting: %q", inline, editor(m).Value())
		}
		m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
		m, _ = update(m, paste("invalid: [\n"))
		m, _ = clickTarget(t, m, yamlToolFormat)
		if editor(m).Value() != "invalid: [\n" || m.failure == "" || m.busy {
			t.Fatalf("inline=%v invalid YAML was modified, saved, or not reported: %q", inline, editor(m).Value())
		}
	}
}

func TestEditableYAMLPasteToolUsesTerminalReplyAndUpdatesOnlyItsDraft(t *testing.T) {
	for _, inline := range []bool{false, true} {
		m, editor, _, _, saveID := editableYAMLFixture(t, inline)
		editor(m).SelectAll()
		before := editor(m).Value()
		m, cmd := clickTarget(t, m, yamlToolPaste)
		if cmd == nil || editor(m).Value() != before || editor(m).SelectedText() != before {
			t.Fatalf("inline=%v paste did not wait for a reply with the selection intact", inline)
		}
		input := "prepend: []\r\nappend: []\r\n# pasted YAML\r\n"
		// Never execute the clipboard command during a test. Deliver a
		// synthetic terminal reply through the same Update route.
		m, _ = update(m, tea.ClipboardMsg{Selection: ansi.SystemClipboard, Content: input})
		if got := editor(m).Value(); got != strings.ReplaceAll(input, "\r\n", "\n") || m.busy {
			t.Fatalf("inline=%v terminal reply did not replace the selected draft: %q", inline, got)
		}
		findTarget(t, m, saveID)
	}
}

func TestEditableYAMLFormatSilentlyKeepsValidYAMLWhenFormattingIsUnsafe(t *testing.T) {
	// yaml.v3 would discard the comment when re-emitting an empty mapping.
	const unsafe = "a: # preserve this comment\n  {}\n"
	const invalid = "mode: [\n"
	for _, tc := range []struct {
		name, input, hint string
		inline            bool
	}{
		{"inline unsafe", unsafe, "", true},
		{"inline invalid", invalid, document.FormatInvalid, true},
		{"incremental unsafe", unsafe, "", false},
		{"incremental invalid", invalid, document.FormatInvalid, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, editor, _, _, _ := editableYAMLFixture(t, tc.inline)
			editor(m).SelectAll()
			m, _ = update(m, tea.PasteMsg{Content: tc.input})
			draft := editor(m)
			draft.SelectAll()
			before := draft.SelectionState()
			m, cmd := clickTarget(t, m, yamlToolFormat)
			if cmd != nil || m.busy || editor(m).Value() != tc.input || editor(m).SelectionState() != before {
				t.Fatalf("refused format touched the draft, caret or selection, or started an operation: %q", editor(m).Value())
			}
			expected := ""
			if tc.hint != "" {
				expected = m.tr(tc.hint)
			}
			if m.failure != expected {
				t.Fatalf("got warning %q, want %q", m.failure, expected)
			}
			visible := ansi.Strip(m.View().Content)
			if expected != "" && !strings.Contains(visible, expected) {
				t.Fatal("editor no longer renders the actual format error")
			}
		})
	}
}
