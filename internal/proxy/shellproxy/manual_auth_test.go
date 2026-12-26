package shellproxy

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	_ "embed"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

//go:embed testdata/manual_auth_pty.py
var manualAuthPTYDriver string

func TestManualAuthenticatedCommand(t *testing.T) {
	for _, shell := range []string{"dash", "nu"} {
		for _, port := range []int{0, -1, 65536} {
			if got := ManualAuthenticatedCommand(shell, port); got != "" {
				t.Errorf("%s generated an invalid port %d", shell, port)
			}
		}
	}
	if s := ManualAuthenticatedCommand("other", 17891); s != "" {
		t.Error("generated an authenticated command for an unknown shell")
	}
}

func TestManualAuthenticatedCommandPTY(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 unavailable")
	}
	const authority = "user:fixtureSecret$(false)%40@127.0.0.1:"
	invalid := []string{
		"", "http://" + authority + "17892",
		"http://user:fixtureSecret@localhost:17891", "socks5h://" + authority + "17891",
		"http://user:fixtureSecret@elsewhere@127.0.0.1:17891", "http://user:%xx@127.0.0.1:17891",
		"http://" + authority + "17891/path", "http://fixtureSecret@127.0.0.1:17891",
	}
	for _, shell := range []string{"dash", "nu"} {
		t.Run(shell, func(t *testing.T) {
			path, err := exec.LookPath(shell)
			if err != nil {
				t.Skip(shell + " unavailable")
			}
			apply := ManualAuthenticatedCommand(shell, 17891, "office.test")
			again := ManualAuthenticatedCommand(shell, 17892)
			restore := ManualCommand(shell, 0, true)
			checkInvalid := "test \"$HTTP_PROXY\" = corporate && test \"${all_proxy+x}\" = '' || exit 11"
			if shell == "nu" {
				checkInvalid = `if $env.HTTP_PROXY != 'corporate' or ($env.all_proxy? != null) { exit 11 }`
			}
			var program strings.Builder
			for range invalid {
				program.WriteString(apply + "\n" + checkInvalid + "\n")
			}
			args := []string{path}
			if shell == "dash" {
				program.WriteString("set -ax\n" + apply + "\nset +ax\n" +
					"test \"$HTTP_PROXY\" = 'http://" + authority + "17891' && test \"$ALL_PROXY\" = 'socks5h://" + authority + "17891' || exit 12\n" +
					"NO_PROXY=edited; unset https_proxy\n" + again + "\n" +
					"test \"$HTTP_PROXY\" = 'http://" + authority + "17892' || exit 13\n" +
					"set -x\n" + restore + "\nset +x\n" +
					"test \"$HTTP_PROXY\" = corporate && test \"$NO_PROXY\" = edited && test \"${https_proxy+x}${all_proxy+x}\" = '' || exit 14\n")
			} else {
				args = append(args, "-n")
				program.WriteString(apply + "\n" +
					"if $env.HTTP_PROXY != 'http://" + authority + "17891' or $env.all_proxy != 'socks5h://" + authority + "17891' { exit 12 }\n" +
					"$env.NO_PROXY = 'edited'; hide-env https_proxy\n" + again + "\n" +
					"if $env.HTTP_PROXY != 'http://" + authority + "17892' { exit 13 }\n" + restore + "\n" +
					"if $env.HTTP_PROXY != 'corporate' or $env.NO_PROXY != 'edited' or ($env.https_proxy? != null) or ($env.all_proxy? != null) { exit 14 }\n")
			}
			dir := t.TempDir()
			script := filepath.Join(dir, "exercise."+shell)
			testutil.NoError(t, os.WriteFile(script, []byte(program.String()), 0600))
			entries, err := json.Marshal(append(invalid, "http://"+authority+"17891", "http://"+authority+"17892"))
			testutil.NoError(t, err)
			args = append([]string{"-c", manualAuthPTYDriver, string(entries)}, args...)
			cmd := exec.Command(python, append(args, script)...)
			cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "TERM=xterm", "HTTP_PROXY=corporate"}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		})
	}
}
