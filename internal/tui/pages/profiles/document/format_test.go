package document

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestYAMLEditorFormatsOrderedYAMLAndPreservesValuesAliasesAndComments(t *testing.T) {
	const source = "# header\nz: &options\n    first: 0x20 # integer\n    text: 'false'\n    literal: |\n        wide 香港\n    nested: [yes, false, null, 1.00]\na: *options\nrules:\n    - DOMAIN,a.invalid,DIRECT\n    - MATCH,REJECT\n"
	const want = "# header\nz: &options\n  first: 0x20 # integer\n  text: 'false'\n  literal: |\n    wide 香港\n  nested: [yes, false, null, 1.00]\na: *options\nrules:\n  - DOMAIN,a.invalid,DIRECT\n  - MATCH,REJECT\n"
	got, failure := FormatYAML(source)
	if failure != "" || got != want {
		t.Fatalf("format failure %q, output:\n%s", failure, got)
	}
	if got, failure := FormatYAML(got); failure != "" || got != want {
		t.Fatal("formatting already formatted YAML was not idempotent")
	}
}

func TestYAMLEditorRefusesUnsafeFormattingWithoutChangingSelection(t *testing.T) {
	for _, tc := range []struct{ name, source, failure string }{
		{"invalid", "a: [\n", FormatInvalid},
		{"duplicate", "a: true\na: false\n", FormatInvalid},
		{"bad-alias", "a: *missing\n", FormatInvalid},
		{"multiple", "a: true\n---\nb: false\n", FormatUnsafe},
		{"markers", "---\na: true\n...\n", FormatUnsafe},
		{"lost comment on key", "a: # keep this comment\n  {}\n", FormatUnsafe},
		{"too large", "# " + strings.Repeat("a", formatLimit) + "\n", formatTooLarge},
		{"comments only", "# keep this\n\n", ""},
		{"blank", "\n\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			editor := NewEditor(tc.source)
			editor.SelectAll()
			sel := editor.SelectionState()
			changed, failure := editor.Format()
			if changed || failure != tc.failure || editor.Value() != tc.source || editor.SelectionState() != sel {
				t.Fatalf("unsafe/no-op formatting changed its draft or selection (changed=%v, key=%q) output=%q", changed, failure, editor.Value())
			}
		})
	}
}

func TestYAMLEditorFormatUndoOnlyBeforeNextEdit(t *testing.T) {
	const source = "rules:\n    - DOMAIN,测试.invalid,DIRECT\n"
	for _, editAfterFormat := range []bool{false, true} {
		e := NewEditor(source)
		e.SetWidth(23)
		e.Focus()
		e.moveFormatCaret(source, 1, 12)
		before := e.SelectionState().caret
		if changed, failure := e.Format(); !changed || failure != "" {
			t.Fatalf("format did not run: %q", failure)
		}
		formatted := e.SelectionState().caret
		if e.Value() != "rules:\n  - DOMAIN,测试.invalid,DIRECT\n" || formatted.Row != before.Row || formatted.Col != before.Col-2 {
			t.Fatalf("format did not keep the logical text position: before %+v, after %+v", before, formatted)
		}
		if editAfterFormat {
			e.Handle(tea.PasteMsg{Content: "TEST"}, e.Value())
		}
		beforeUndo := e.Value()
		e.Handle(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl}, beforeUndo)
		if !editAfterFormat && (e.Value() != source || e.SelectionState().caret != before || e.formatUndo != nil) {
			t.Fatal("scoped undo did not recover previous text and caret")
		}
		if editAfterFormat && (e.Value() != beforeUndo || e.formatUndo != nil) {
			t.Fatal("scoped undo discarded a subsequent edit")
		}
	}
}
