package tui

import (
	"reflect"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// A startup batch can contain an ordered tea.Sequence. Its message is an
// unexported slice of commands, so inspect the order without executing a TUI.
func startupQueries(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	v := reflect.ValueOf(msg)
	if !v.CanConvert(reflect.TypeFor[tea.BatchMsg]()) {
		return []tea.Msg{msg}
	}
	var queries []tea.Msg
	for _, child := range v.Convert(reflect.TypeFor[tea.BatchMsg]()).Interface().(tea.BatchMsg) {
		queries = append(queries, startupQueries(child)...)
	}
	return queries
}

func TestSSHStartupQueriesSynchronizedOutput(t *testing.T) {
	sync := tea.RawMsg{Msg: ansi.RequestModeSynchronizedOutput}
	glyphs := tea.RawMsg{Msg: switchGlyphProbe}
	graphics := tea.RequestImageSupport()
	for _, tc := range []struct {
		name string
		env  tea.EnvMsg
		want []tea.Msg
	}{
		{"generic SSH terminal", tea.EnvMsg{"SSH_TTY=/dev/pts/1", "TERM=xterm-256color"}, []tea.Msg{sync, glyphs, graphics}},
		{"Termius via SSH", tea.EnvMsg{"SSH_TTY=/dev/pts/1", "TERM=xterm-256color", "TERM_PROGRAM=Termius"}, []tea.Msg{sync, glyphs, graphics}},
		{"SSH multiplexer", tea.EnvMsg{"SSH_TTY=/dev/pts/1", "TERM=tmux-256color"}, []tea.Msg{sync}},
		{"local terminal", tea.EnvMsg{"TERM=xterm-256color"}, []tea.Msg{glyphs, graphics}},
		{"forced capsule", tea.EnvMsg{"TERM=xterm-256color", "LAZYCLASH_SWITCH_STYLE=capsule"}, []tea.Msg{graphics}},
		{"forced pixel", tea.EnvMsg{"TERM=xterm-256color", "LAZYCLASH_SWITCH_STYLE=pixel"}, nil},
		{"multiplexer with capsule", tea.EnvMsg{"TERM=xterm-256color", "ZELLIJ=1", "LAZYCLASH_SWITCH_STYLE=capsule"}, nil},
		{"console", tea.EnvMsg{"TERM=linux"}, nil},
		{"dumb terminal", tea.EnvMsg{"SSH_TTY=/dev/pts/1", "TERM=dumb"}, nil},
		{"Ghostty already probed", tea.EnvMsg{"SSH_TTY=/dev/pts/1", "TERM=xterm-ghostty"}, []tea.Msg{glyphs, graphics}},
		{"Windows Terminal already probed", tea.EnvMsg{"SSH_TTY=/dev/pts/1", "TERM=xterm-256color", "WT_SESSION="}, []tea.Msg{glyphs, graphics}},
		{"no color over SSH", tea.EnvMsg{"SSH_TTY=/dev/pts/1", "TERM=xterm-256color", "NO_COLOR=1"}, []tea.Msg{sync}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, cmd := (Model{}).Update(tc.env)
			got := startupQueries(cmd)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("startup queries = %#v, want %#v", got, tc.want)
			}
		})
	}
}
