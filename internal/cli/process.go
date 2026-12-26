package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/nelvko/lazyclash/internal/service/tun"
	"github.com/nelvko/lazyclash/internal/tui"
)

// Run handles process signals for the product and the isolated CLI fixture.
func Run(home, name string, args []string) int {
	if len(args) > 0 && args[0] == "__tun" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := tun.Run(ctx, args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)

	ctx, childHasTerminal := tui.TrackTerminalHandoff(ctx)
	done := make(chan error, 1)
	go func() { done <- executeInstance(ctx, home, name, args) }()
	for {
		select {
		case err := <-done:
			return ExitCode(err)
		case sig := <-signals:
			if sig == os.Interrupt && childHasTerminal() {
				continue // The foreground prompt handles its own Ctrl+C.
			}
			cancel()
			<-done // Allow commands to finish rollback and restore the terminal.
			return 128 + int(sig.(syscall.Signal))
		}
	}
}
