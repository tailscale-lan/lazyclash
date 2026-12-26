package tui

import (
	"context"
	"os/exec"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/terminal"
)

type terminalHandoffKey struct{}

// TrackTerminalHandoff lets the signal handler distinguish Ctrl+C at a
// foreground authorization prompt from an interrupt of the application. The terminal
// sends SIGINT to both processes in the foreground process group.
func TrackTerminalHandoff(ctx context.Context) (context.Context, func() bool) {
	active := new(atomic.Bool)
	return context.WithValue(ctx, terminalHandoffKey{}, active), active.Load
}

func (m *Model) execAuthorization(cmd *exec.Cmd, done tea.ExecCallback) tea.Cmd {
	handoff, _ := m.opCtx.Value(terminalHandoffKey{}).(*atomic.Bool)
	if handoff != nil {
		handoff.Store(true)
	}
	return terminal.ExecProcess(cmd, func(err error) tea.Msg {
		if handoff != nil {
			handoff.Store(false)
		}
		return done(err)
	})
}
