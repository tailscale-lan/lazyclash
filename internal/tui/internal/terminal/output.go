// Package terminal keeps Bubble Tea's cell grid and the physical cursor aligned.
package terminal

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/charmbracelet/x/term"
	"golang.org/x/text/width"
)

// NewProgram uses the same grapheme widths as layout, including over SSH and
// on terminals that don't advertise Unicode core mode.
func NewProgram(m tea.Model, w io.Writer, opts ...tea.ProgramOption) *tea.Program {
	if f, ok := w.(term.File); ok && term.IsTerminal(f.Fd()) && os.Getenv("TERM") != "dumb" {
		w = frameOutput{f}
		m = startup{m}
	}
	return tea.NewProgram(m, append(opts, tea.WithOutput(w))...)
}

// The output adapter provides grapheme positioning. Report that capability to
// Bubble Tea before loading data: its default per-rune buffer can clip a row
// containing ZWJ emoji before Write ever sees the missing cells. The embedded
// Update returns the original model from the first update onward.
type startup struct{ tea.Model }

func (m startup) Init() tea.Cmd {
	return tea.Sequence(func() tea.Msg {
		return tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeSet}
	}, m.Model.Init())
}

// ExecProcess gives interactive processes the real terminal. Passing a
// frameOutput to os/exec would put a pipe between the process and its TTY.
func ExecProcess(cmd *exec.Cmd, done tea.ExecCallback) tea.Cmd {
	if cmd.Stdout == nil {
		cmd.Stdout = os.Stdout
	}
	return tea.ExecProcess(cmd, done)
}

// Keep the terminal descriptor visible for sizing and color detection.
type frameOutput struct{ term.File }

// Unwrap returns the original output for text written outside the cell grid.
func Unwrap(w io.Writer) io.Writer {
	if out, ok := w.(frameOutput); ok {
		return out.File
	}
	return w
}

func (out frameOutput) Write(frame []byte) (int, error) {
	data := anchorCells(frame)
	n, err := out.File.Write(data)
	if n != len(data) {
		if err == nil {
			err = io.ErrShortWrite
		}
		return 0, err
	}
	return len(frame), err
}

// Multi-codepoint graphemes may be rendered as separate characters. Symbols,
// private-use glyphs and East Asian ambiguous characters can also vary even
// when the local width tables agree. Kitty image cells encode coordinates in
// combining marks and must reach the terminal unchanged.
func needsAnchor(cluster []byte) bool {
	r, size := utf8.DecodeRune(cluster)
	if r == kitty.Placeholder || r == utf8.RuneError && size == 1 {
		return false
	}
	if len(cluster) > size {
		return true
	}
	if r < utf8.RuneSelf || unicode.Is(unicode.Braille, r) {
		return false
	}
	return unicode.IsSymbol(r) || unicode.IsPunct(r) || unicode.Is(unicode.Co, r) ||
		width.LookupRune(r).Kind() == width.EastAsianAmbiguous
}

// Bubble Tea emits 7-bit VT controls. A UTF-8 payload can contain 0x9c
// inside a rune, which a byte-oriented decoder treats as an 8-bit ST.
func controlLen(b []byte) int {
	if len(b) >= 2 && b[0] == ansi.ESC {
		switch b[1] {
		case ']', 'P', '_', '^', 'X':
			for i := 2; i < len(b); i++ {
				switch b[i] {
				case ansi.ESC:
					return i // The ST or next escape is decoded separately.
				case ansi.BEL:
					if b[1] == ']' {
						return i + 1
					}
				case ansi.CAN, ansi.SUB:
					return i + 1
				}
			}
			return len(b)
		}
	}
	_, _, n, _ := ansi.DecodeSequence(b, 0, nil)
	return max(1, n)
}

// Bubble Tea flushes complete frames. Decode controls separately so that
// hyperlinks, clipboard data and graphics never acquire cursor commands.
func anchorCells(frame []byte) []byte {
	var buf bytes.Buffer
	start := 0
	for pos := 0; pos < len(frame); {
		rest := frame[pos:]
		if rest[0] < ' ' || rest[0] == ansi.DEL {
			pos += controlLen(rest)
			continue
		}
		// An ASCII base can begin a keycap emoji or a combining sequence.
		if rest[0] < utf8.RuneSelf && (len(rest) == 1 || rest[1] < utf8.RuneSelf) {
			pos++
			continue
		}
		cluster, cells := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		if cells > 0 && needsAnchor(cluster) {
			if start == 0 {
				buf.Grow(len(frame) + 128)
			}
			buf.Write(frame[start:pos])
			// Fill the second cell in the active background even if the
			// terminal paints only one. Always advance from the same origin.
			if cells == 2 {
				buf.WriteString(ansi.SaveCursor + "  " + ansi.RestoreCursor)
			}
			buf.WriteString(ansi.SaveCursor)
			buf.Write(cluster)
			buf.WriteString(ansi.RestoreCursor)
			buf.WriteString(ansi.CursorForward(cells))
			start = pos + len(cluster)
		}
		pos += len(cluster)
	}
	if start == 0 {
		return frame
	}
	buf.Write(frame[start:])
	return buf.Bytes()
}
