package terminal

import (
	"bytes"
	"os"
	"os/exec"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/charmbracelet/x/term"
)

type frameRecorder struct {
	term.File
	data bytes.Buffer
}

func (r *frameRecorder) Write(p []byte) (int, error) { return r.data.Write(p) }

func TestAnchorWholeGraphemes(t *testing.T) {
	for _, tc := range []struct {
		text  string
		cells int
	}{
		{"⚡︎", 2}, {"⚡", 2}, {"✈️", 2}, {"🇭🇰", 2}, {"👍🏽", 2}, {"👨‍👩‍👧‍👦", 2},
		{"👩‍💻", 2}, {"1️⃣", 2}, {"🚀", 2}, {"✈︎", 1}, {"↻", 1}, {"·", 1}, {"\ue0b6", 1}, {"e\u0301", 1},
	} {
		t.Run(tc.text, func(t *testing.T) {
			in := "HK 香港" + tc.text + " 42ms"
			slot := ansi.SaveCursor + tc.text + ansi.RestoreCursor + ansi.CursorForward(tc.cells)
			if tc.cells == 2 {
				slot = ansi.SaveCursor + "  " + ansi.RestoreCursor + slot
			}
			want := "HK 香港" + slot + " 42ms"
			rec := new(frameRecorder)
			n, err := (frameOutput{rec}).Write([]byte(in))
			if err != nil || n != len(in) || rec.data.String() != want {
				t.Fatalf("wrote %d/%d, err %v, got %q, want %q", n, len(in), err, rec.data.String(), want)
			}
		})
	}
}

func TestPlainTextAndControlPayloadsPassThrough(t *testing.T) {
	const controls = "\x1b]8;;https://example.com/東夜/✜⚡︎\x1b\\link\x1b]8;;\x1b\\" +
		"\x1b]2;🚀\a\x1b_G⚡︎\x1b\\\x1bPq✈️\x1b\\\x1b]52;c;QUJD\a"
	frame := []byte(controls + string(kitty.Placeholder) + "\u0305\u0305\u0305\x1b[44m香港 台北 ABC ⠙\x1b[0m")
	if got := anchorCells(frame); !bytes.Equal(got, frame) || &got[0] != &frame[0] {
		t.Fatalf("unexpected rewrite: %q", got)
	}
}

func TestUnwrapPreservesManualText(t *testing.T) {
	rec := new(frameRecorder)
	if Unwrap(frameOutput{rec}) != rec || Unwrap(rec) != rec {
		t.Fatal("manual text must bypass cell positioning")
	}
}

func TestExecOnTerminalPreservesStdout(t *testing.T) {
	cmd := new(exec.Cmd)
	ExecProcess(cmd, nil)
	if cmd.Stdout != os.Stdout {
		t.Fatal("interactive process lost the terminal")
	}
	var buf bytes.Buffer
	cmd.Stdout = &buf
	ExecProcess(cmd, nil)
	if cmd.Stdout != &buf {
		t.Fatal("overrode explicit command output")
	}
}
