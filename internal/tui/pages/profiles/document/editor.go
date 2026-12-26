package document

import (
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Bubbles textarea v2.2.2 bounds loaded and pasted text to this many lines.
const MaxLines = 10000

type Editor struct {
	*textarea.Model
	source     string
	styled     []string
	browsing   bool
	browseTop  int
	formatUndo *formatUndo
}

func NewEditor(text string) Editor {
	area := widget.NewTextarea(text, "", 5)
	area.ShowLineNumbers = true
	area.MoveToBegin()
	return Editor{Model: area}
}

func (e *Editor) SetValue(text string) {
	e.browsing = false
	e.formatUndo = nil
	e.Model.SetValue(text)
}

func (e *Editor) Scroll(delta int) bool {
	before := e.ScrollYOffset()
	e.scrollTo(before + delta)
	top := e.ScrollYOffset()
	if top == before {
		return false
	}
	e.browsing, e.browseTop = true, top
	return true
}

func (e *Editor) scrollTo(top int) {
	row := top - e.ScrollYOffset()
	if row == 0 {
		return
	}
	if row > 0 {
		row += e.Height() - 1
	}
	// Bubbles v2.2.2 keeps the caret in view after a direct wheel event.
	// A model copy shares its viewport. Reveal a temporary position on
	// the copy without changing the actual caret or selection.
	view := *e.Model
	view.BeginSelection(0, row)
	view.SetHeight(view.Height())
}

func (e *Editor) clampScrollEnd() {
	top := e.ScrollYOffset()
	if top == 0 {
		return
	}
	// PositionAt resolves a filler row to EOF. Use that row to keep the
	// viewport full after deleting text or growing the visible area.
	view := *e.Model
	bottom := view.Height() - 1
	view.BeginSelection(0, bottom)
	if view.Line() != view.LineCount()-1 {
		return
	}
	view.SetVirtualCursor(false)
	view.Focus()
	end := view.Cursor().Position.Y
	if end < bottom {
		e.scrollTo(max(0, top+end-bottom))
	}
}

func (e *Editor) Handle(msg tea.Msg, before string) (tea.Cmd, string) {
	if key, ok := msg.(tea.KeyPressMsg); ok && key.String() == "ctrl+z" && e.formatUndo != nil {
		undo := e.formatUndo
		e.SetValue(undo.original)
		e.moveFormatCaret(undo.original, undo.caret.Row, undo.caret.Col)
		return nil, ""
	}
	if paste, ok := msg.(tea.PasteMsg); ok {
		paste.Content = strings.ReplaceAll(strings.ReplaceAll(paste.Content, "\r\n", "\n"), "\r", "\n")
		selected := e.SelectedText()
		// Bubbles expands every tab to four spaces when inserting.
		if len(before)-len(selected)+len(paste.Content)+3*strings.Count(paste.Content, "\t") > profile.MaxDocumentSize ||
			e.LineCount()-strings.Count(selected, "\n")+strings.Count(paste.Content, "\n") > MaxLines {
			return nil, "profile_editor.inline_paste_limit"
		}
		msg = paste
	}
	row, col := e.Line(), e.Column()
	var cmd tea.Cmd
	*e.Model, cmd = e.Model.Update(msg)
	changed := e.Value() != before
	if changed {
		e.formatUndo = nil
	}
	if e.browsing && (e.Line() != row || e.Column() != col || changed) {
		e.browsing = false
	}
	return cmd, ""
}

func (e *Editor) Lines(width, rows int) []string {
	previousWidth := e.Width()
	styleTextarea(e.Model, theme.YAMLEditorBackground, width)
	resized := e.Width() != previousWidth || e.Height() != rows
	if !e.browsing || resized {
		e.SetHeight(rows)
	}
	if e.browsing {
		e.scrollTo(e.browseTop)
	}
	source := e.Value()
	changed := source != e.source
	if resized || changed {
		e.clampScrollEnd()
	}
	if e.browsing {
		e.browseTop = e.ScrollYOffset()
	}
	lines := renderTextarea(e.Model, theme.YAMLEditorBackground)
	if changed {
		e.source = source
		e.styled = nil
		if styled := Highlight(source); styled != source {
			e.styled = strings.Split(styled, "\n")
		}
	}
	textX := width - e.Width() - TextareaInset
	for y, line := range lines {
		if e.styled != nil {
			pos := e.PositionAt(0, y)
			line = paintYAMLEditorLine(line, e.styled[pos.Row], textX, pos.Col)
		}
		lines[y] = paintYAMLEditorGutter(line, textX, width)
	}
	return lines
}

func yamlGutterDivider(surface string) string {
	return theme.Render("│ ", theme.Divider, surface, false)
}

func paintYAMLEditorGutter(line string, textX, width int) string {
	const start = TextareaInset
	if textX <= start+2 || textX >= width {
		return line
	}
	// Bubbles reserves one blank on either side of its right-aligned
	// number. Reuse those cells for a rule and a gap after the number.
	// The first text cell, native cursor and mouse offset do not move.
	return layout.Slice(line, 0, start) +
		layout.Slice(line, start+1, textX-1) +
		yamlGutterDivider(theme.YAMLEditorBackground) +
		layout.Slice(line, textX, width)
}

// Color the cells already laid out by Bubbles. Keep its gutter, wrapping,
// cursor, and selection styles so display and mouse positions stay in sync.
func paintYAMLEditorLine(visible, styled string, x, offset int) string {
	if !strings.ContainsRune(styled, '\x1b') {
		return visible
	}
	source := uv.NewStyledString(styled).Lines(ansi.GraphemeWidth)[0]
	for len(source) > 0 && offset > 0 {
		offset -= utf8.RuneCountInString(source[0].Content)
		source = source[1:]
	}
	if offset != 0 {
		return visible
	}
	line := uv.NewStyledString(visible).Lines(ansi.GraphemeWidth)[0]
	foreground := lipgloss.Color(theme.Foreground)
	background := lipgloss.Color(theme.YAMLEditorBackground)
	column := 0
	for i := range line {
		cell := &line[i]
		if column >= x {
			if len(source) == 0 || cell.Content != source[0].Content || cell.Width != source[0].Width {
				break
			}
			if cell.Style.Fg == foreground && cell.Style.Bg == background && source[0].Style.Fg != nil {
				cell.Style.Fg = source[0].Style.Fg
			}
			source = source[1:]
		}
		column += cell.Width
	}
	return line.Render()
}

type SelectionState struct {
	caret      textarea.Position
	start, end textarea.Position
	selected   bool
}

func (e *Editor) SelectionState() SelectionState {
	start, end, selected := e.Selection()
	return SelectionState{caret: textarea.Position{Row: e.Line(), Col: e.Column()}, start: start, end: end, selected: selected}
}
