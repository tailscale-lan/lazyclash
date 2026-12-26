// Package document handles YAML viewing, editing, search and configuration diffs.
package document

import (
	"cmp"
	"fmt"
	"image"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	SearchID  = "runtime-config.search"
	CloseID   = "runtime-config.close"
	CompactID = "runtime-config.compact"
	RawDiffID = "runtime-config.raw-diff"
)

const PreviewLimit = 96 << 10

// PreviewText bounds display work without truncating the original bytes used
// for editing, saving, or opening the full document.
func PreviewText[T string | []byte](raw T) (string, bool) {
	end := min(PreviewLimit, len(raw))
	for end > 0 && end < len(raw) && !utf8.RuneStart(raw[end]) {
		end--
	}
	return strings.TrimSuffix(layout.CleanMultiline(string(raw[:end])), "\n"), end < len(raw)
}

type Viewer struct {
	Viewport viewport.Model
	Lines    []string // Terminal-safe YAML also used as the viewport's search document.
	styled   []string // Same lines with YAML token foregrounds, for display.
	surface  string   // Optional preview surface; full documents use the YAML editor background.
	Digits   int
	Input    textinput.Model
	Query    string
	Matches  []Match
	Current  int // Bubbles v2.2.2 keeps its selected index private. Mirror it for the gutter and counter.
	Expanded bool
	Diff     *DiffModes
}

type pageContent struct {
	lines, styled []string
	surface       string
}

// Only expanded diffs have a second representation. Each mode keeps its
// own viewport offset, and the active search is recalculated on a switch.
type DiffModes struct {
	alternate pageContent
	offset    image.Point
	Raw       bool
	Focus     string
}

// Positions are zero-based terminal cells. The end column is exclusive.
type Match struct{ Line, Start, End int }

func NewViewer(source string) Viewer {
	v := NewPlainViewer(source)
	v.styled = strings.Split(Highlight(source), "\n")
	return v
}

func NewPlainViewer(source string) Viewer {
	v := Viewer{Viewport: viewport.New(), Lines: strings.Split(source, "\n"), Input: textinput.New()}
	v.Input.SetVirtualCursor(false)
	v.Digits = len(strconv.Itoa(len(v.Lines)))
	v.Viewport.SetContentLines(v.Lines)
	v.styled = v.Lines
	return v
}

func NewCompactViewer(source string, replacements map[int]Replacement) Viewer {
	v := NewPlainViewer(source)
	v.surface = theme.GridCardBackground
	v.styled = StyleCompactDiff(v.Lines, replacements)
	return v
}

func (v *Viewer) SelectDiffMode(raw bool) {
	d := v.Diff
	if d == nil {
		return
	}
	d.Focus = CompactID
	if raw {
		d.Focus = RawDiffID
	}
	v.Input.SetValue(v.Query)
	v.Input.Blur()
	if d.Raw == raw {
		return
	}
	next, offset := d.alternate, d.offset
	d.alternate = pageContent{lines: v.Lines, styled: v.styled, surface: v.surface}
	d.offset = image.Pt(v.Viewport.XOffset(), v.Viewport.YOffset())
	d.Raw = raw
	v.Lines, v.styled, v.surface = next.lines, next.styled, next.surface
	v.Digits = len(strconv.Itoa(len(v.Lines)))
	v.Viewport.SetContentLines(v.Lines)
	v.Viewport.SetXOffset(offset.X)
	v.Viewport.SetYOffset(offset.Y)
	v.Search()
}

func (v *Viewer) SetSize(width, height int) {
	// Bubbles v2.2.2 clamps XOffset against Width without subtracting its
	// gutter. Scroll within the text width and add the gutter when drawing.
	if v.Lines != nil {
		width -= v.Digits + 3
	}
	v.Viewport.SetWidth(width)
	v.Viewport.SetHeight(height)
	v.Viewport.SetYOffset(v.Viewport.YOffset())
	v.Viewport.SetXOffset(v.Viewport.XOffset())
}

func lineNumbers(digits, selectedLine int, surface string) viewport.GutterFunc {
	return func(g viewport.GutterContext) string {
		if g.Soft || g.Index >= g.TotalLines {
			return strings.Repeat(" ", digits+3)
		}
		mark, ink := "│", theme.Muted
		if g.Index == selectedLine {
			mark, ink = widget.IconFocus, theme.Focus
		}
		return theme.Render(fmt.Sprintf("%*d %s ", digits, g.Index+1, mark), ink, surface, false)
	}
}

func (v *Viewer) UpdateInput(msg tea.Msg) tea.Cmd {
	if !v.Input.Focused() {
		return nil
	}
	var cmd tea.Cmd
	v.Input, cmd = v.Input.Update(msg)
	return cmd
}

func (v *Viewer) Search() {
	v.Query = v.Input.Value()
	v.Input.Blur()
	v.Matches = nil
	v.Current = 0
	v.Viewport.ClearHighlights()
	if v.Query == "" {
		return
	}
	var ranges [][]int
	lineOffset := 0
	for row, line := range v.Lines {
		// Advance once through the graphemes as successive byte matches are
		// found. A match inside a combining sequence selects its whole cell.
		pos, col, left := 0, 0, 0
		advance := func() {
			cluster, width := ansi.FirstGraphemeCluster(line[pos:], ansi.GraphemeWidth)
			pos += len(cluster)
			left, col = col, col+width
		}
		for offset := 0; ; {
			i := strings.Index(line[offset:], v.Query)
			if i < 0 {
				break
			}
			start := offset + i
			offset = start + len(v.Query)
			ranges = append(ranges, []int{lineOffset + start, lineOffset + offset})
			for pos <= start {
				advance()
			}
			startCol := left
			for pos < offset {
				advance()
			}
			v.Matches = append(v.Matches, Match{row, startCol, col})
		}
		lineOffset += len(line) + 1 // Source lines are separated by LF.
	}
	if len(ranges) == 0 {
		return
	}
	top := v.Viewport.YOffset()
	v.Current = sort.Search(len(v.Matches), func(i int) bool { return v.Matches[i].Line >= top })
	v.Viewport.SetHighlights(ranges)
	if v.Current == len(v.Matches) {
		// SetHighlights leaves the selection unset when every hit is above top.
		v.Viewport.HighlightNext()
		v.Current = 0
	}
	v.fitMatchWidth()
}

func (v *Viewer) Jump(delta int) {
	count := len(v.Matches)
	if count == 0 {
		return
	}
	if delta > 0 {
		v.Viewport.HighlightNext()
	} else {
		v.Viewport.HighlightPrevious()
	}
	v.Current = (v.Current + delta + count) % count
	v.fitMatchWidth()
}

func (v *Viewer) fitMatchWidth() {
	// The native jump positions the document. Keep as much of a long hit
	// as fits, including when the literal only matched part of a grapheme.
	hit := v.Matches[v.Current]
	left, width := v.Viewport.XOffset(), v.Viewport.Width()
	if hit.Start < left || hit.End > left+width {
		v.Viewport.SetXOffset(min(hit.Start, hit.End-width))
	}
}

// Native scrolling can reselect a hit. Browse on a copy so wheel and arrow
// keys move the document while n/N continue from the last selected occurrence.
func (v *Viewer) Scroll(msg tea.Msg) tea.Cmd {
	scroll := v.Viewport
	scroll.ClearHighlights()
	scroll, cmd := scroll.Update(msg)
	v.Viewport.SetXOffset(scroll.XOffset())
	v.Viewport.SetYOffset(scroll.YOffset())
	return cmd
}

func (v *Viewer) View() string {
	return v.documentViewWithGutter(nil)
}

func (v *Viewer) YAMLView(focused bool) string {
	surface := v.Surface()
	return v.documentViewWithGutter(func(ctx viewport.GutterContext) string {
		if ctx.Index >= ctx.TotalLines {
			return strings.Repeat(" ", v.Digits+3)
		}
		number := ""
		if !ctx.Soft {
			number = strconv.Itoa(ctx.Index + 1)
		}
		ink := theme.Muted
		if focused {
			ink = theme.Accent
		}
		// Keep the same width as the ordinary viewport gutter, but put
		// the spare cell before the number instead of before the rule.
		return theme.Render(fmt.Sprintf(" %*s", v.Digits, number), ink, surface, false) + yamlGutterDivider(surface)
	})
}

func (v *Viewer) documentViewWithGutter(gutter viewport.GutterFunc) string {
	view := v.Viewport
	if v.Lines == nil {
		return view.View()
	}
	// Clear only the rendering copy. Its native match paint would replace
	// the YAML foregrounds, while the live viewport retains its selection.
	view.ClearHighlights()
	selectedLine := -1
	if len(v.Matches) != 0 {
		selectedLine = v.Matches[v.Current].Line
	}
	surface := v.Surface()
	if gutter == nil {
		gutter = lineNumbers(v.Digits, selectedLine, surface)
	}
	view.LeftGutterFunc = gutter
	view.SetWidth(view.Width() + v.Digits + 3)
	view.SetXOffset(0)
	view.StyleLineFunc = v.lineStyle
	return theme.Render(view.View(), theme.Foreground, surface, false)
}

func (v *Viewer) Surface() string {
	return cmp.Or(v.surface, theme.YAMLEditorBackground)
}

func (v *Viewer) lineStyle(row int) lipgloss.Style {
	left := v.Viewport.XOffset()
	right := left + v.Viewport.Width()
	first := sort.Search(len(v.Matches), func(i int) bool {
		hit := v.Matches[i]
		return hit.Line > row || hit.Line == row && hit.End > left
	})
	hasMatch := first < len(v.Matches) && v.Matches[first].Line == row && v.Matches[first].Start < right
	return lipgloss.NewStyle().Transform(func(string) string {
		line := v.styled[row]
		if left == 0 && !hasMatch {
			return line
		}
		// A partial wide character occupies one blank at the left edge.
		// Leaving it whole would make the viewport wrap the numbered row.
		line = layout.Slice(line, left, right)
		if !hasMatch {
			return line
		}
		cells := uv.NewStyledString(line).Lines(ansi.GraphemeWidth)[0]
		surface := lipgloss.Color(v.Surface())
		current := v.Matches[v.Current]
		col, i := left, first
		for j := range cells {
			cell := &cells[j]
			if cell.Style.Fg == nil {
				cell.Style.Fg = runtimeTextColor
			}
			cell.Style.Bg = surface
			for i < len(v.Matches) && v.Matches[i].Line == row && v.Matches[i].End <= col {
				i++
			}
			next := col + cell.Width
			if i < len(v.Matches) && v.Matches[i].Line == row && v.Matches[i].Start < next {
				cell.Style.Bg = runtimeMatchColor
			}
			if current.Line == row && current.Start < next && current.End > col {
				cell.Style.Bg, cell.Style.Underline = runtimeCurrentColor, uv.UnderlineSingle
			}
			col = next
		}
		return cells.Render()
	})
}

var (
	runtimeTextColor    = lipgloss.Color(theme.Foreground)
	runtimeMatchColor   = lipgloss.Color(theme.SelectionBackground)
	runtimeCurrentColor = lipgloss.Color(theme.ButtonSelectedBackground)
)

// Keep the raw and compact views on the same terminal-safe text boundary.
func NewDiffViewer(compact string, replacements map[int]Replacement, raw string) Viewer {
	v := NewCompactViewer(strings.TrimSuffix(layout.CleanMultiline(compact), "\n"), replacements)
	lines := strings.Split(strings.TrimSuffix(layout.CleanMultiline(raw), "\n"), "\n")
	v.Diff = &DiffModes{
		alternate: pageContent{lines: lines, styled: styleDiff(lines)},
		Focus:     CloseID,
	}
	return v
}
