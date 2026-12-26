package cli

import (
	"bufio"
	"context"
	"io"
	"strings"

	"github.com/muesli/cancelreader"
)

func readConfirmation(ctx context.Context, in io.Reader) (bool, error) {
	reader, err := cancelreader.NewReader(in)
	if err != nil {
		return false, err
	}
	defer reader.Close()
	// Interrupt a blocked terminal read and finish cancellation before Close.
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		reader.Cancel()
		close(done)
	})
	defer func() {
		if !stop() {
			<-done
		}
	}()
	scanner := bufio.NewScanner(reader)
	read := scanner.Scan()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if !read {
		return false, scanner.Err()
	}
	answer := strings.ToLower(strings.TrimSpace(scanner.Text()))
	return answer == "y" || answer == "yes", nil
}
