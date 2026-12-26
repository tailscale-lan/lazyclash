package shellproxy

import (
	_ "embed"
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/proxy"
)

//go:embed scripts/manual-dash.sh
var dashManual string

//go:embed scripts/manual.nu
var nuManual string

//go:embed scripts/manual-auth-dash.sh
var dashAuthenticatedSetup string

//go:embed scripts/manual-auth.nu
var nuAuthenticatedSetup string

func ManualShell(shell string) bool { return shell == "dash" || shell == "nu" }

// ManualCommand returns a self-contained command for the target shell. Only a
// validated port and bypass entries are substituted. Original values stay in that shell.
func ManualCommand(shell string, port int, restore bool, bypass ...string) string {
	if restore {
		if !ManualShell(shell) {
			return ""
		}
		_, undo := manualScripts(shell)
		return strings.TrimSpace(undo)
	}
	return manualApply(shell, port, false, bypass)
}

// ManualAuthenticatedCommand prompts for userinfo inside the receiving shell.
// The command embeds the port and bypass entries and prompts separately for credentials.
func ManualAuthenticatedCommand(shell string, port int, bypass ...string) string {
	return manualApply(shell, port, true, bypass)
}

func manualScripts(shell string) (string, string) {
	script := dashManual
	if shell == "nu" {
		script = nuManual
	}
	apply, undo, _ := strings.Cut(script, "\n# RESTORE\n")
	return apply, undo
}

func manualApply(shell string, port int, authenticated bool, bypass []string) string {
	if !ManualShell(shell) || port < 1 || port > 65535 {
		return ""
	}
	custom, err := proxy.NormalizeBypass(proxy.TerminalBypass, strings.Join(bypass, ","))
	if err != nil {
		return ""
	}
	apply, _ := manualScripts(shell)
	list := proxy.MergeBypass(proxy.Bypass, custom)
	apply = strings.ReplaceAll(apply, "@BYPASS@", list)
	setup := "    __lc_http=http://127.0.0.1:@PORT@"
	if shell == "nu" {
		setup = "    let http_url = 'http://127.0.0.1:@PORT@'"
	}
	if authenticated {
		// RFC 3986 userinfo, requiring a username and password. An unescaped
		// colon can occur within a password. Percent encodings must be complete.
		const userChar = "([A-Za-z0-9._~!$&'()*+,;=-]|%[0-9A-Fa-f]{2})"
		const passChar = "([A-Za-z0-9._~!$&'()*+,;=:-]|%[0-9A-Fa-f]{2})"
		const pattern = "^http://" + userChar + "+:" + passChar + "+@127[.]0[.]0[.]1:@PORT@$"
		setup = strings.ReplaceAll(dashAuthenticatedSetup, "@AUTH_PATTERN@", integrationQuote(pattern, "dash"))
		if shell == "nu" {
			setup = strings.ReplaceAll(nuAuthenticatedSetup, "@AUTH_PATTERN@", "r#'"+pattern+"'#")
		}
	}
	apply = strings.ReplaceAll(apply, "@PROXY_SETUP@", strings.TrimRight(setup, "\n"))
	return strings.TrimSpace(strings.ReplaceAll(apply, "@PORT@", strconv.Itoa(port)))
}
