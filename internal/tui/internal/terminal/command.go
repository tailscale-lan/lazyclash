package terminal

import (
	"bufio"
	"fmt"
	"io"
)

// CommandView releases the alternate screen so the terminal can wrap, scroll and select
// the original command without adding modal margins or hard line breaks.
type CommandView struct {
	Command, Prompt string
	input           io.Reader
	output          io.Writer
}

func (v *CommandView) SetStdin(r io.Reader)  { v.input = r }
func (v *CommandView) SetStdout(w io.Writer) { v.output = Unwrap(w) }
func (*CommandView) SetStderr(io.Writer)     {}
func (v *CommandView) Run() error {
	if _, err := fmt.Fprintf(v.output, "\n%s\n\n%s\n", v.Command, v.Prompt); err != nil {
		return err
	}
	_, err := bufio.NewReader(v.input).ReadString('\n')
	return err
}
