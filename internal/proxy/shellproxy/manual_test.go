package shellproxy

import (
	"os/exec"
	"testing"
)

func TestManualCommandsRestoreOnlyOwnedVariables(t *testing.T) {
	for _, shell := range []string{"dash", "nu"} {
		t.Run(shell, func(t *testing.T) {
			path, err := exec.LookPath(shell)
			if err != nil {
				t.Skipf("%s unavailable", shell)
			}
			apply := ManualCommand(shell, 17891, false, "office.test")
			update := ManualCommand(shell, 17892, false)
			restore := ManualCommand(shell, 0, true)
			var args []string
			if shell == "dash" {
				args = []string{"-c", "set -eu\n" + `http_proxy='private $value'
export HTTPS_PROXY=corporate NO_PROXY='corporate, localhost' https_proxy=''
` + apply + "\n" + `test "$HTTPS_PROXY" = http://127.0.0.1:17891
test "$https_proxy" = "$HTTPS_PROXY"
test "$no_proxy" = "$NO_PROXY" && test "$no_proxy" = "corporate,localhost,127.0.0.1,::1,office.test"
unset all_proxy
NO_PROXY=edited
` + update + "\n" + `test "$HTTPS_PROXY" = http://127.0.0.1:17892
test "${all_proxy+x}" = "" && test "$NO_PROXY" = edited
` + restore + "\n" + `test "$HTTPS_PROXY" = corporate && test "$NO_PROXY" = edited
test "${https_proxy+x}:$https_proxy" = 'x:' && test "${ALL_PROXY+x}" = ''
test "$http_proxy" = 'private $value' && ! printenv http_proxy
test "${no_proxy+x}" = ''
` + restore}
			} else {
				args = []string{"-n", "-c", "$env.HTTPS_PROXY = 'corporate'; $env.NO_PROXY = 'before'\n" + apply + "\n" + `if $env.HTTPS_PROXY != 'http://127.0.0.1:17891' { exit 1 }
if $env.NO_PROXY != 'before,localhost,127.0.0.1,::1,office.test' { exit 4 }
hide-env all_proxy
$env.NO_PROXY = 'edited'
` + update + "\n" + `if $env.HTTPS_PROXY != 'http://127.0.0.1:17892' { exit 2 }
` + restore + "\n" + `if ($env.HTTPS_PROXY != 'corporate') or ($env.NO_PROXY != 'edited') or ($env.all_proxy? != null) or ($env.http_proxy? != null) { exit 3 }
` + restore}
			}
			cmd := exec.Command(path, args...)
			cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=/usr/bin:/bin"}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		})
	}
}

func TestDashManualBypassRestoresBothLists(t *testing.T) {
	path, err := exec.LookPath("dash")
	if err != nil {
		t.Skip("dash unavailable")
	}
	cmd := exec.Command(path, "-c", `set -eu
export no_proxy='intranet, localhost' NO_PROXY='office, intranet'
`+ManualCommand("dash", 17891, false)+"\n"+`test "$no_proxy" = 'intranet,localhost,office,127.0.0.1,::1'
test "$NO_PROXY" = "$no_proxy"
`+ManualCommand("dash", 0, true)+"\n"+`test "$no_proxy" = 'intranet, localhost'
test "$NO_PROXY" = 'office, intranet'`)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

func TestNuManualRestoresMixedCaseProxy(t *testing.T) {
	path, err := exec.LookPath("nu")
	if err != nil {
		t.Skip("nu unavailable")
	}
	cmd := exec.Command(path, "-n", "-c", ManualCommand("nu", 17891, false)+"\n"+`
if (^printenv Http_Proxy) != 'http://127.0.0.1:17891' { exit 1 }
$env.No_Proxy = 'edited'
`+ManualCommand("nu", 17892, false)+"\n"+`
if (^printenv Http_Proxy) != 'http://127.0.0.1:17892' { exit 2 }
`+ManualCommand("nu", 0, true)+"\n"+`
if (^printenv Http_Proxy) != 'corporate' or (^printenv No_Proxy) != 'edited' { exit 3 }
`)
	cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=/usr/bin:/bin", "Http_Proxy=corporate", "No_Proxy=office"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}
