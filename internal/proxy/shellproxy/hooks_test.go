package shellproxy

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func hookQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }

// These tests exercise the actual installed script text with an attach fixture.
// Real calling-shell identity and pending migration are covered separately.
func hookFixture(t *testing.T, shell string) (script, dir string) {
	t.Helper()
	dir = t.TempDir()
	session := filepath.Join(dir, "session")
	testutil.NoError(t, os.Mkdir(session, 0700))
	for name, value := range map[string]string{"request": "1 1 1 127.0.0.1 17891 0\n", "endpoint": "1 1 127.0.0.1 17891\n"} {
		testutil.NoError(t, os.WriteFile(filepath.Join(session, name), []byte(value), 0600))
	}
	binary := filepath.Join(dir, "attach")
	body := "#!/bin/sh\nif [ \"$2\" = _attach ]; then printf '%s\\n' fixture " + hookQuote(session) + " " + hookQuote(filepath.Join(session, "endpoint")) + "; fi\n"
	testutil.NoError(t, os.WriteFile(binary, []byte(body), 0700))
	filename := shell + ".sh"
	if shell == "fish" {
		filename = "fish.fish"
	}
	data, err := renderIntegrationScript(filename, shell, binary)
	testutil.NoError(t, err)
	script = filepath.Join(dir, filename)
	testutil.NoError(t, os.WriteFile(script, data, 0600))
	return script, session
}
func runHookShell(t *testing.T, shell, body string) {
	t.Helper()
	path, err := exec.LookPath(shell)
	if err != nil {
		t.Skipf("%s unavailable", shell)
	}
	cmd := exec.Command(path, "-i", "-c", body)
	cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH"), "TERM=xterm", "XDG_CONFIG_HOME=" + t.TempDir()}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s failed: %v\n%s\nbody:\n%s", shell, err, output, body)
	}
}
func TestHooksOffClearsAddressesAndRestoresBypass(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			script, dir := hookFixture(t, shell)
			if shell == "fish" {
				runHookShell(t, shell, fmt.Sprintf(`for name in http_proxy https_proxy all_proxy HTTP_PROXY HTTPS_PROXY ALL_PROXY
    set -gx $name old
end
set -gu no_proxy 'corp.example'
set -gx NO_PROXY ''
source %s; or exit 1
test "$http_proxy" = http://127.0.0.1:17891; or exit 2
printf '1 2 0 127.0.0.1 0 0\n' > %s/request
__lazyclash_sync
for name in http_proxy https_proxy all_proxy HTTP_PROXY HTTPS_PROXY ALL_PROXY LAZYCLASH_SHELL_BYPASS_BASE
    not set -q $name; or exit 3
end
test "$no_proxy" = corp.example; and not set -qgx no_proxy; or exit 4
set -qgx NO_PROXY; and test "$NO_PROXY" = ''; or exit 5
set -gx HTTP_PROXY manual
printf '1 3 0 127.0.0.1 0 0\n' > %s/request
__lazyclash_sync
test "$HTTP_PROXY" = manual; or exit 6
exit 0`, hookQuote(script), hookQuote(dir), hookQuote(dir)))
			} else {
				runHookShell(t, shell, fmt.Sprintf(`export http_proxy=old https_proxy=old all_proxy=old HTTP_PROXY=old HTTPS_PROXY=old ALL_PROXY=old
no_proxy=corp.example
export NO_PROXY=''
. %s || exit 1
[ "$http_proxy" = http://127.0.0.1:17891 ] || exit 2
printf '1 2 0 127.0.0.1 0 0\n' > %s/request
__lazyclash_sync
[ -z "${http_proxy+x}${https_proxy+x}${all_proxy+x}${HTTP_PROXY+x}${HTTPS_PROXY+x}${ALL_PROXY+x}${LAZYCLASH_SHELL_BYPASS_BASE+x}" ] || exit 3
[ "$no_proxy" = corp.example ] || exit 4
python3 -c 'import os; assert "no_proxy" not in os.environ and os.environ["NO_PROXY"] == ""' || exit 5
export HTTP_PROXY=manual
printf '1 3 0 127.0.0.1 0 0\n' > %s/request
__lazyclash_sync
[ "$HTTP_PROXY" = manual ] || exit 6
exit 0`, hookQuote(script), hookQuote(dir), hookQuote(dir)))
			}
		})
	}
}

func TestHooksUninstallRestoresExactEnvironment(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			script, dir := hookFixture(t, shell)
			if shell == "fish" {
				runHookShell(t, shell, fmt.Sprintf(`
set -gu http_proxy 'original
quote"value'
set -gx HTTP_PROXY 'UPPER original'
set -gx https_proxy ''
set -eg all_proxy; set -eg ALL_PROXY
set -gx no_proxy 'old, localhost'
set -gx NO_PROXY 'UPPER,old'
source %s; or exit 10
test "$http_proxy" = http://127.0.0.1:17891; or exit 11
test "$ALL_PROXY" = socks5h://127.0.0.1:17891; or exit 12
test "$no_proxy" = 'old,localhost,UPPER,127.0.0.1,::1'; or exit 13
source %s; or exit 14
printf '1 2 127.0.0.1 17892\n' > %s/endpoint
__lazyclash_sync
test "$http_proxy" = http://127.0.0.1:17892; or exit 15
printf '1 2 0 127.0.0.1 17892 1\n' > %s/request
__lazyclash_sync
test "$http_proxy" = 'original
quote"value'; or exit 16
set -qgx http_proxy; and exit 17
test "$HTTP_PROXY" = 'UPPER original'; or exit 18
set -qgx HTTP_PROXY; or exit 19
set -qgx https_proxy; and test "$https_proxy" = ''; or exit 20
set -qg all_proxy; and exit 21
set -qg ALL_PROXY; and exit 22
test "$no_proxy" = 'old, localhost'; or exit 23
test "$NO_PROXY" = 'UPPER,old'; or exit 24
exit 0
`, hookQuote(script), hookQuote(script), hookQuote(dir), hookQuote(dir)))
			} else {
				runHookShell(t, shell, fmt.Sprintf(`
http_proxy='original
quote"value'; export -n http_proxy 2>/dev/null || typeset +x http_proxy
export HTTP_PROXY='UPPER original' https_proxy=''
unset all_proxy ALL_PROXY
export no_proxy='old, localhost' NO_PROXY='UPPER,old'
. %s || exit 10
[ "$http_proxy" = http://127.0.0.1:17891 ] || exit 11
[ "$ALL_PROXY" = socks5h://127.0.0.1:17891 ] || exit 12
[ "$no_proxy" = 'old,localhost,UPPER,127.0.0.1,::1' ] || exit 13
. %s || exit 14
printf '1 2 127.0.0.1 17892\n' > %s/endpoint
__lazyclash_sync
[ "$http_proxy" = http://127.0.0.1:17892 ] || exit 15
printf '1 2 0 127.0.0.1 17892 1\n' > %s/request
__lazyclash_sync
[ "$http_proxy" = 'original
quote"value' ] || exit 16
[ "$HTTP_PROXY" = 'UPPER original' ] || exit 18
[ "${https_proxy+x}" = x ] && [ "$https_proxy" = '' ] || exit 20
[ "${all_proxy+x}" != x ] || exit 21
[ "${ALL_PROXY+x}" != x ] || exit 22
[ "$no_proxy" = 'old, localhost' ] || exit 23
[ "$NO_PROXY" = 'UPPER,old' ] || exit 24
python3 -c 'import os; assert "http_proxy" not in os.environ; assert os.environ["HTTP_PROXY"] == "UPPER original"; assert os.environ["https_proxy"] == ""'
exit $?
`, hookQuote(script), hookQuote(script), hookQuote(dir), hookQuote(dir)))
			}
		})
	}
}
func TestBashHookKeepsExistingPromptAndReadonlyVariables(t *testing.T) {
	script, dir := hookFixture(t, "bash")
	runHookShell(t, "bash", fmt.Sprintf(`
PROMPT_COMMAND=': original_prompt'
http_proxy=original
readonly HTTP_PROXY=readonly_value
. %s
[ "$http_proxy" = original ] || exit 1
[ "$HTTP_PROXY" = readonly_value ] || exit 2
case "$PROMPT_COMMAND" in *': original_prompt'*) ;; *) exit 3 ;; esac
. %s
[ "$(printf '%%s' "$PROMPT_COMMAND" | python3 -c 'import sys; print(sys.stdin.read().count("__lazyclash_prompt"))')" = 1 ] || exit 4
read v rev enabled port detached error auth < %s/ack
[ "$error" = 1 ] || exit 5
false
__lazyclash_prompt "$?" && :
[ "$?" = 1 ] || exit 6
exit 0
`, hookQuote(script), hookQuote(script), hookQuote(dir)))
}
func TestHooksMissingOrCorruptRequestRetainsAppliedEnvironment(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			script, dir := hookFixture(t, shell)
			if shell == "fish" {
				runHookShell(t, shell, fmt.Sprintf(`source %s; or exit 1
printf 'broken\n' > %s/request
__lazyclash_sync
test "$http_proxy" = http://127.0.0.1:17891; or exit 2
rm %s/request
__lazyclash_sync
test "$http_proxy" = http://127.0.0.1:17891; or exit 3
exit 0`, hookQuote(script), hookQuote(dir), hookQuote(dir)))
			} else {
				runHookShell(t, shell, fmt.Sprintf(`. %s || exit 1
printf 'broken\n' > %s/request
__lazyclash_sync
[ "$http_proxy" = http://127.0.0.1:17891 ] || exit 2
rm %s/request
__lazyclash_sync
[ "$http_proxy" = http://127.0.0.1:17891 ] || exit 3
exit 0`, hookQuote(script), hookQuote(dir), hookQuote(dir)))
			}
		})
	}
}

func TestBashPromptArrayAndStatusPreserved(t *testing.T) {
	script, _ := hookFixture(t, "bash")
	runHookShell(t, "bash", fmt.Sprintf(`
if [ "${BASH_VERSINFO[0]}" -lt 5 ] || { [ "${BASH_VERSINFO[0]}" = 5 ] && [ "${BASH_VERSINFO[1]}" -lt 1 ]; }; then exit 0; fi
PROMPT_COMMAND=('existing_one' 'existing_two')
. %s || exit 1
. %s || exit 2
[ "${#PROMPT_COMMAND[@]}" = 3 ] || exit 3
[ "${PROMPT_COMMAND[0]}" = existing_one ] || exit 4
[ "${PROMPT_COMMAND[1]}" = existing_two ] || exit 5
false
__lazyclash_prompt "$?" && :
[ "$?" = 1 ] || exit 6
set -e
false || __lazyclash_prompt "$?" && :
exit 0
`, hookQuote(script), hookQuote(script)))
}

func TestZshPreservesExistingHooksAndDoesNotDuplicate(t *testing.T) {
	script, _ := hookFixture(t, "zsh")
	runHookShell(t, "zsh", fmt.Sprintf(`
existing_precmd() { return 0; }
precmd_functions=(existing_precmd)
. %s || exit 1
. %s || exit 2
[ "${#precmd_functions[@]}" = 2 ] || exit 3
[ "${precmd_functions[1]}" = existing_precmd ] || exit 4
[ "${precmd_functions[2]}" = __lazyclash_precmd ] || exit 5
false
__lazyclash_precmd
[ "$?" = 0 ] || exit 6
exit 0
`, hookQuote(script), hookQuote(script)))
}

func TestFishPreservesUniversalVariablesAndPrompt(t *testing.T) {
	script, dir := hookFixture(t, "fish")
	runHookShell(t, "fish", fmt.Sprintf(`
function fish_prompt; printf 'original prompt'; end
set -Ux HTTP_PROXY 'universal original'
set -Ux no_proxy 'universal.example'
source %s; or exit 1
test "$HTTP_PROXY" = http://127.0.0.1:17891; or exit 2
set -qU HTTP_PROXY; or exit 3
source %s; or exit 4
test (functions --handlers | string match -r '__lazyclash_prompt' | count) = 1; or exit 5
printf '1 2 0 127.0.0.1 17891 0\n' > %s/request
__lazyclash_sync
test -z "$HTTP_PROXY"; or exit 6
python3 -c 'import os; assert not os.getenv("HTTP_PROXY")'; or exit 7
set -qUx HTTP_PROXY; or exit 8
test "$no_proxy" = universal.example; or exit 9
test (fish_prompt) = 'original prompt'; or exit 10
set -eg HTTP_PROXY
test "$HTTP_PROXY" = 'universal original'; or exit 11
exit 0
`, hookQuote(script), hookQuote(script), hookQuote(dir)))
}

func TestHooksMissingEndpointRetainsLatestPortButOffStillClears(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			script, dir := hookFixture(t, shell)
			if shell == "fish" {
				runHookShell(t, shell, fmt.Sprintf(`
source %s; or exit 1
printf '1 2 127.0.0.1 17892\n' > %s/endpoint
__lazyclash_sync
test "$http_proxy" = http://127.0.0.1:17892; or exit 2
rm %s/endpoint
__lazyclash_sync
test "$http_proxy" = http://127.0.0.1:17892; or exit 3
printf '1 2 0 127.0.0.1 17891 0\n' > %s/request
__lazyclash_sync
not set -q http_proxy; or exit 4
exit 0
`, hookQuote(script), hookQuote(dir), hookQuote(dir), hookQuote(dir)))
			} else {
				runHookShell(t, shell, fmt.Sprintf(`
. %s || exit 1
printf '1 2 127.0.0.1 17892\n' > %s/endpoint
__lazyclash_sync
[ "$http_proxy" = http://127.0.0.1:17892 ] || exit 2
rm %s/endpoint
__lazyclash_sync
[ "$http_proxy" = http://127.0.0.1:17892 ] || exit 3
printf '1 2 0 127.0.0.1 17891 0\n' > %s/request
__lazyclash_sync
[ "${http_proxy+x}" != x ] || exit 4
exit 0
`, hookQuote(script), hookQuote(dir), hookQuote(dir), hookQuote(dir)))
			}
		})
	}
}

func TestHooksUnsetVariablesWithNounset(t *testing.T) {
	for _, shell := range []string{"bash", "zsh"} {
		t.Run(shell, func(t *testing.T) {
			script, _ := hookFixture(t, shell)
			runHookShell(t, shell, fmt.Sprintf("set -u\n. %s || exit 1\n[ \"$http_proxy\" = http://127.0.0.1:17891 ] || exit 2\nexit 0", hookQuote(script)))
		})
	}
}

func TestReadonlyPromptConfigurationDoesNotClaimLoaded(t *testing.T) {
	for _, shell := range []string{"bash", "zsh"} {
		t.Run(shell, func(t *testing.T) {
			script, _ := hookFixture(t, shell)
			setup := "readonly PROMPT_COMMAND=': original'"
			if shell == "zsh" {
				setup = "typeset -ar precmd_functions=(original)"
			}
			runHookShell(t, shell, fmt.Sprintf("%s\n. %s && exit 1\n[ \"${LAZYCLASH_SHELL_SESSION+x}\" != x ] || exit 2\n[ \"${http_proxy+x}\" != x ] || exit 3\nexit 0", setup, hookQuote(script)))
		})
	}
}

func TestHooksOffKeepsLaterEditsAndDeletionsAcrossPortChanges(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			script, dir := hookFixture(t, shell)
			if shell == "fish" {
				runHookShell(t, shell, fmt.Sprintf(`set -gx HTTPS_PROXY company
source %s; or exit 1
set -gx NO_PROXY edited; set -gx http_proxy manual; set -eg all_proxy
printf '1 2 127.0.0.1 17892\n' > %s/endpoint
__lazyclash_sync
test "$HTTPS_PROXY" = http://127.0.0.1:17892; or exit 2
printf '1 2 0 127.0.0.1 0 0\n' > %s/request
__lazyclash_sync
not set -q HTTPS_PROXY; and test "$http_proxy" = manual; and test "$NO_PROXY" = edited; and not set -q all_proxy
exit $status`, hookQuote(script), hookQuote(dir), hookQuote(dir)))
			} else {
				runHookShell(t, shell, fmt.Sprintf(`export HTTPS_PROXY=company
. %s || exit 1
export NO_PROXY=edited http_proxy=manual; unset all_proxy
printf '1 2 127.0.0.1 17892\n' > %s/endpoint
__lazyclash_sync
[ "$HTTPS_PROXY" = http://127.0.0.1:17892 ] || exit 2
printf '1 2 0 127.0.0.1 0 0\n' > %s/request
__lazyclash_sync
[ "${HTTPS_PROXY+x}" != x ] && [ "$http_proxy" = manual ] && [ "$NO_PROXY" = edited ] && [ "${all_proxy+x}" != x ]
exit $?`, hookQuote(script), hookQuote(dir), hookQuote(dir)))
			}
		})
	}
}

func TestNewShellHooksWaitForLiveDefaultAndStopProbingAfterApply(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			script, dir := hookFixture(t, shell)
			writes := map[string]string{
				"request":  "1 1 1 127.0.0.1 0 0\n",
				"endpoint": "1 1 127.0.0.1 0\n",
			}
			for name, contents := range writes {
				testutil.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(contents), 0600))
			}
			binary := filepath.Join(filepath.Dir(dir), "attach")
			fixture, err := os.ReadFile(binary)
			testutil.NoError(t, err)
			fixture = append(fixture, []byte("if [ \"$2\" = _ready ]; then\ncd "+hookQuote(dir)+" || exit 1\necho probe >> calls\n[ -e ready ] || exit 1\nprintf '1 2 127.0.0.1 17891\\n' > endpoint\nprintf '1 2 1 127.0.0.1 17891 0\\n' > request\nfi\n")...)
			testutil.NoError(t, os.WriteFile(binary, fixture, 0700))
			if shell == "fish" {
				runHookShell(t, shell, fmt.Sprintf(`set -gx HTTPS_PROXY corporate
source %s
test "$HTTPS_PROXY" = corporate; or exit 1
sleep 1
touch %s/ready
__lazyclash_sync
test "$HTTPS_PROXY" = http://127.0.0.1:17891; or exit 2
__lazyclash_sync
`, hookQuote(script), hookQuote(dir)))
			} else {
				runHookShell(t, shell, fmt.Sprintf(`export HTTPS_PROXY=corporate
. %s
[ "$HTTPS_PROXY" = corporate ] || exit 1
sleep 1
touch %s/ready
__lazyclash_sync
[ "$HTTPS_PROXY" = http://127.0.0.1:17891 ] || exit 2
__lazyclash_sync
`, hookQuote(script), hookQuote(dir)))
			}
			calls, err := os.ReadFile(filepath.Join(dir, "calls"))
			if err != nil || string(calls) != "probe\nprobe\n" {
				t.Fatalf("probes %q: %v", calls, err)
			}
		})
	}
}
