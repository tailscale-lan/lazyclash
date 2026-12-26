//go:build linux

package shellproxy

import "testing"

func TestInteractiveInvocationRejectsNoninteractiveCommandAndScripts(t *testing.T) {
	for _, test := range []struct {
		args []string
		want bool
	}{
		{[]string{"bash"}, true}, {[]string{"-bash", "--login"}, true}, {[]string{"bash", "--norc", "-i"}, true}, {[]string{"bash", "-ic", "echo test"}, true},
		{[]string{"bash", "-c", "lazyclash"}, false}, {[]string{"bash", "script.sh"}, false}, {[]string{"zsh", "-c", "lazyclash"}, false}, {[]string{"fish", "--command", "lazyclash"}, false},
		{[]string{"bash", "-c", "lazyclash", "-i"}, false}, {[]string{"bash", "script.sh", "-i"}, false}, {[]string{"bash", "--"}, true}, {[]string{"bash", "--", "script.sh"}, false}, {[]string{"bash", "+i"}, false},
		{[]string{"bash", "--rcfile", "/tmp/rc"}, true},
		{[]string{"nu", "--env-config", "environment.nu", "--config", "config.nu"}, true},
		{[]string{"nu", "--config-home", "custom", "-e", "print 1"}, true},
		{[]string{"bash", "--config", "config.nu"}, false},
		{[]string{"dash", "--env-config", "env.nu"}, false},
		{[]string{"nu", "--config", "config.nu", "script.nu"}, false},
		{[]string{"nu", "--env-config", "env.nu", "-c", "print 1"}, false},
		{[]string{"nu", "--config", "config.nu", "--commands=print 1"}, false},
		{[]string{"nu", "--commands", "-i"}, false}, {nil, false},
	} {
		var shell string
		if len(test.args) > 0 {
			shell = test.args[0]
		}
		if got := interactiveInvocation(shell, test.args); got != test.want {
			t.Errorf("%q = %v want %v", test.args, got, test.want)
		}
	}
}
