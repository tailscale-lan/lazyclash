package tui

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"strings"
	"testing"
	"unicode/utf8"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestRuntimeYAMLHighlightingPreservesSourceAndUsesTheme(t *testing.T) {
	source := "# example\n'配置: 键': [true, -12, \"12\", null]\nurl: https://example.invalid:443/a#b  # note\ntext: |-\n  port: 8080 # literal\n  第二行\n\n"
	styled := document.Highlight(source)
	if ansi.Strip(styled) != source {
		t.Fatal("highlighting changed the YAML source")
	}
	rows := strings.Split(source, "\n")
	m := Model{width: 72, height: len(rows), screen: styled, colorProfile: colorprofile.TrueColor}
	for _, preference := range []string{prefs.ThemeDark, prefs.ThemeLight} {
		m.theme = preference
		cells := themeViewCells(m)
		for _, tc := range []struct {
			row                int
			value, dark, light string
		}{
			{0, "# example", theme.Muted, theme.MistMuted},
			{1, "键", theme.Accent, theme.MistBlue},
			{1, "true", theme.Warning, theme.MistAmber},
			{1, "-12", theme.Warning, theme.MistAmber},
			{1, "\"12\"", theme.Success, theme.MistGreen},
			{1, "null", theme.Warning, theme.MistAmber},
			{2, "#b", theme.Success, theme.MistGreen},
			{2, "# note", theme.Muted, theme.MistMuted},
			{4, "# literal", theme.Success, theme.MistGreen},
			{5, "第二行", theme.Success, theme.MistGreen},
		} {
			before, _, _ := strings.Cut(rows[tc.row], tc.value)
			want := tc.dark
			if preference == prefs.ThemeLight {
				want = tc.light
			}
			expectThemeColor(t, tc.value, cells.CellAt(ansi.StringWidth(before), tc.row).Style.Fg, want)
		}
	}
	m.noColor = true
	plain := m
	plain.screen = source
	if got := m.View().Content; got != plain.View().Content || strings.ContainsRune(got, '\x1b') {
		t.Fatal("no-color mode must display the original plain text")
	}

	// Begin inside a block scalar with both the first lines and the left
	// edge clipped. The visible content still owns its string color.
	v := viewport.New(viewport.WithWidth(4), viewport.WithHeight(1))
	v.SetContent(styled)
	v.SetYOffset(4)
	v.SetXOffset(8)
	m = Model{width: 4, height: 1, screen: v.View(), theme: prefs.ThemeDark, colorProfile: colorprofile.TrueColor}
	if ansi.Strip(m.screen) != "8080" {
		t.Fatalf("clipped viewport shows %q", ansi.Strip(m.screen))
	}
	expectThemeColor(t, "scrolled block scalar", themeViewCells(m).CellAt(0, 0).Style.Fg, theme.Success)
}

func TestYAMLHighlightingSurvivesWhitespaceOnlyLinesAndUnfinishedValues(t *testing.T) {
	rows := []string{"", "  ", "rules:", "  prepend: []", " ", "  append:", "    - \"DOMAIN,unsaved.example,DIRECT"}
	source := strings.Join(rows, "\n")
	styled := document.Highlight(source)
	if got := ansi.Strip(styled); got != source {
		t.Fatalf("highlighting changed draft text: %q", got)
	}
	screen := uv.NewScreenBuffer(80, len(rows))
	uv.NewStyledString(styled).Draw(screen, screen.Bounds())
	expectThemeColor(t, "top-level key after blank line", screen.CellAt(0, 2).Style.Fg, theme.Accent)
	expectThemeColor(t, "nested key after blank line", screen.CellAt(2, 5).Style.Fg, theme.Accent)
	if got := screen.CellAt(6, 6).Style.Fg; got != nil {
		t.Fatalf("unfinished value got unexpected color: %v", got)
	}
}

func TestYAMLHighlightingKeepsEscapedNamesAndFollowingKeys(t *testing.T) {
	raw, err := mihomo.EncodeConfigEdits(mihomo.ConfigEdits{
		Rules: mihomo.RuleEdits{
			Prepend: []string{"DOMAIN-KEYWORD,🎯,DIRECT"},
			Append:  []string{"DOMAIN,office.example,DIRECT"},
		},
	})
	testutil.NoError(t, err)
	source := string(raw)
	styled := document.Highlight(source)
	if ansi.Strip(styled) != source {
		t.Fatal("highlighting changed the escaped rule")
	}
	rows := strings.Split(source, "\n")
	screen := uv.NewScreenBuffer(80, len(rows))
	uv.NewStyledString(styled).Draw(screen, screen.Bounds())
	for y, row := range rows {
		escape := strings.Index(row, `\U0001F3AF`)
		if escape < 0 {
			continue
		}
		expectThemeColor(t, "escaped string", screen.CellAt(escape, y).Style.Fg, theme.Success)
		if y+1 >= len(rows) || rows[y+1] != "append:" {
			t.Fatalf("expected append after the escaped rule in %q", source)
		}
		expectThemeColor(t, "next mapping key", screen.CellAt(0, y+1).Style.Fg, theme.Accent)
		return
	}
	t.Fatalf("expected an escaped name in %q", source)
}

func TestYAMLEditorHighlightsWrappedTextAndPreservesSelection(t *testing.T) {
	const width = 25
	const height = 8
	source := "列表: \"" + strings.Repeat("香港", 15) + "\"\nport: 8080\n"
	editor := document.NewEditor(source)
	editor.Focus()
	render := func() uv.ScreenBuffer {
		t.Helper()
		screen := uv.NewScreenBuffer(width, height)
		lines := editor.Lines(width, height)
		plain := document.TextareaLines(editor.Model, theme.YAMLEditorBackground, width, height)
		textX := width - editor.Width() - document.TextareaInset
		for i, line := range lines {
			if ansi.Strip(ansi.Cut(line, textX, width)) != ansi.Strip(ansi.Cut(plain[i], textX, width)) {
				t.Fatalf("highlighting or gutter changed the visible text on row %d", i)
			}
		}
		uv.NewStyledString(strings.Join(lines, "\n")).Draw(screen, screen.Bounds())
		return screen
	}
	screen := render()
	textX := width - editor.Width() - document.TextareaInset
	expectThemeColor(t, "cursor over mapping key", screen.CellAt(textX, 0).Style.Fg, theme.Focus)
	if got := screen.CellAt(textX, 2).Content; got != "香" && got != "港" {
		t.Fatalf("test expected a visible continuation of the string, got %q", got)
	}
	expectThemeColor(t, "wrapped string", screen.CellAt(textX, 2).Style.Fg, theme.Success)
	editor.BeginSelection(textX-document.TextareaInset, 2)
	editor.ExtendSelection(textX-document.TextareaInset+4, 2)
	editor.EndSelection()
	screen = render()
	expectThemeColor(t, "wrapped selection", screen.CellAt(textX, 2).Style.Bg, theme.SelectionBackground)
	if editor.Value() != source || utf8.RuneCountInString(editor.SelectedText()) != 2 {
		t.Fatal("syntax display changed Bubbles' buffer or selection")
	}
}

func TestYAMLEditorRejectsTruncatingPasteBeforeReplacingSelection(t *testing.T) {
	editor := document.NewEditor("port: 8080\n")
	editor.Focus()
	editor.SelectAll()
	before := editor.Value()
	tooManyLines := strings.Repeat("# note\r\n", document.MaxLines)
	if _, failure := editor.Handle(tea.PasteMsg{Content: tooManyLines}, before); failure == "" {
		t.Fatal("expected a paste error")
	}
	if editor.Value() != before || editor.SelectedText() != before {
		t.Fatal("paste changed the buffer or selection before it was accepted")
	}
	if _, failure := editor.Handle(tea.PasteMsg{Content: "port: 9090\r\n"}, before); failure != "" || editor.Value() != "port: 9090\n" {
		t.Fatalf("valid paste did not replace the selection: %q", editor.Value())
	}
}
