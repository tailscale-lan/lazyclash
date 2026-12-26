package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestPublicCommandTreeAndUsageExitCode(t *testing.T) {
	root := testCommand()
	public := func(command *cobra.Command) []string {
		var names []string
		for _, child := range command.Commands() {
			if !child.Hidden {
				names = append(names, child.Name())
			}
		}
		return names
	}
	if got := strings.Join(public(root), " "); got != "on off status core doctor upgrade about completion help" {
		t.Fatal("unexpected release commands:", got)
	}
	core, _, _ := root.Find([]string{"core"})
	if got := strings.Join(public(core), " "); got != "start stop restart enable disable install upgrade uninstall" {
		t.Fatal("unexpected core commands:", got)
	}
	unit, _, _ := root.Find([]string{"__service"})
	for _, flag := range []string{"home", "service-name"} {
		if unit.Flags().Lookup(flag) == nil || !unit.Hidden {
			t.Fatal("missing private systemd flag", flag)
		}
	}
	for _, args := range [][]string{
		{}, {"init"}, {"service", "start"}, {"env", "--unset"}, {"core", "install", "check"}, {"core", "install", "upgrade"},
		{"status", "--generations"}, {"status", "--generations", "--json"},
		{"install"}, {"upgrade"}, {"upgrade", "--check", "--yes"}, {"uninstall"}, {"start"}, {"stop"}, {"restart"},
		{"core", "on"}, {"core", "autostart", "on"}, {"core", "enable", "on"}, {"core", "disable", "--now"},
		{"on", "--stop"}, {"on", "now"}, {"off", "stop"}, {"core", "stop", "--stop"},
		{"shell"}, {"shell", "install"}, {"completion", "unknown"}, {"help", "profile"},
		{"core", "install", "--remember-download-settings"}, {"--home", "/example", "status"},
		{"core", "start", "--service-name", "lazyclash-test"}, {"core", "upgrade"}, {"core", "upgrade", "--check", "--yes"},
	} {
		cmd := testCommand(args...)
		cmd.SetArgs(args)
		cmd.SetIn(strings.NewReader("yes\n"))
		var out bytes.Buffer
		cmd.SetOut(&out)
		if code := ExitCode(cmd.Execute()); code != 2 || out.Len() != 0 {
			t.Errorf("%q: code=%d stdout=%q", args, code, out.String())
		}
	}
	for _, args := range [][]string{{"core"}, {"help", "core", "start"}, {"completion"}, {"help"}, {"--version"}} {
		cmd := testCommand(args...)
		var out bytes.Buffer
		cmd.SetOut(&out)
		if err := cmd.Execute(); err != nil || out.Len() == 0 {
			t.Errorf("%q: output=%q err=%v", args, out.String(), err)
		}
	}
}

func testCommand(args ...string) *cobra.Command {
	return newCommand("", "", args)
}
