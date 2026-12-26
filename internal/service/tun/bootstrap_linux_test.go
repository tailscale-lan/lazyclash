package tun

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/testutil"
	"github.com/nelvko/lazyclash/internal/version"
)

func TestBootstrapCommandPinsCallerAndDoesNotExposeTheKey(t *testing.T) {
	c := NewClient("lazyclash-test", strings.Repeat("f", 24), strings.Repeat("a", 48))
	t.Setenv("PATH", "/untrusted")
	t.Setenv("HOME", "/untrusted")
	t.Setenv("BASH_ENV", "/untrusted")
	t.Setenv("CURL_CA_BUNDLE", "/untrusted")
	cmd, err := c.bootstrapCommand(t.Context(), "/usr/bin/sudo")
	testutil.NoError(t, err)
	image, err := os.ReadFile("/proc/self/exe")
	testutil.NoError(t, err)
	if cmd.Dir != "/" || cmd.Path != "/usr/bin/sudo" || len(cmd.Args) != 13 ||
		cmd.Args[1] != "--" || !filepath.IsAbs(cmd.Args[2]) || filepath.Base(cmd.Args[2]) != "sh" ||
		!slices.Equal(cmd.Args[3:], []string{"-c", bootstrapScript, "lazyclash-tun-install", strconv.Itoa(os.Getpid()), hash(string(image)), version.Current, runtime.GOARCH, c.Service, c.Instance, hash(c.Key)}) {
		t.Fatal("unexpected first-use sudo command")
	}
	if strings.Contains(strings.Join(cmd.Args, " "), c.Key) || strings.Contains(strings.Join(cmd.Env, " "), "/untrusted") {
		t.Fatal("bootstrap leaked the key or inherited untrusted paths")
	}
}

func TestBootstrapReleaseTag(t *testing.T) {
	for _, tag := range []string{"v0.1.0", "v1.2.3-rc.1", "v10.0.21-beta.1"} {
		if !version.IsReleaseTag(tag) {
			t.Errorf("rejected %q", tag)
		}
	}
	for _, tag := range []string{"", "dev", "latest", "1.0.0", "v1.2.3/../v2.0.0", "v1.2.3?tag=a", "v1.2.3\n", "v1.2.03"} {
		if version.IsReleaseTag(tag) {
			t.Errorf("accepted %q", tag)
		}
	}
}

// Exercise the embedded installer as a normal user. Redirect only the test
// copy to a private fixture tree. No filesystem or URL override is available
// to the installed program.
func TestBootstrapVerificationAndCleanup(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("run the unprivileged installer fixture as an ordinary user")
	}
	const image = "#!/bin/sh\nprintf '%s\\n' \"$SUDO_UID\" \"$SUDO_USER\" \"$@\"\n"
	digest := hash(image)
	for _, tc := range []struct {
		name, tag, expected, reply string
		code                       int
	}{
		{"dev", "dev", digest, "", 0},
		{"release", "v1.2.3", digest, digest + "\n", 0},
		{"image changed", "dev", hash("changed"), "", 65},
		{"wrong release", "v1.2.3", digest, hash("other") + "\n", 65},
		{"extra data", "v1.2.3", digest, digest + "\nextra", 65},
		{"offline", "v1.2.3", digest, "", 69},
		{"unsafe directory", "dev", digest, "", 73},
		{"existing symlink", "dev", digest, "", 73},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, body string) {
				t.Helper()
				testutil.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0700))
			}
			write("client", image)
			write("reply", tc.reply)
			write("curl", `#!/bin/sh
set -eu
test "$1" = -qfsSL
while [ "$1" != --output ]; do shift; done
test "$3" = https://github.com/tailscale-lan/lazyclash/releases/download/v1.2.3/lazyclash_linux_arm64.sha256
test -s reply
cat reply > "$2"
`)
			testutil.NoError(t, os.Mkdir(filepath.Join(dir, "libexec"), 0755))
			if tc.name == "unsafe directory" {
				testutil.NoError(t, os.Chmod(filepath.Join(dir, "libexec"), 0777))
			}
			if tc.name == "existing symlink" {
				testutil.NoError(t, os.Symlink("missing", filepath.Join(dir, "libexec/lazyclash-tun")))
			}
			script := strings.NewReplacer(
				"cd /\n", "",
				"for dir in / /usr /usr/local /usr/local/libexec;", "for dir in libexec;",
				"/usr/local/libexec/", "libexec/",
				"/proc/$1/exe", "client",
				`"$(id -u)" = 0`, `"$(id -u)" = "$(id -u)"`,
				`"$(stat -c %u "$dir")" = 0`, fmt.Sprintf(`"$(stat -c %%u "$dir")" = %d`, os.Geteuid()),
				"LC_ALL=C curl ", "LC_ALL=C ./curl ",
			).Replace(bootstrapScript)
			if strings.Contains(script, "/usr/local/libexec") || strings.Contains(script, "LC_ALL=C curl ") {
				t.Fatal("unisolated fixture")
			}
			cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", script, "test", "1", tc.expected, tc.tag, "arm64", "lazyclash-test", "instance", "key-digest")
			cmd.Dir = dir
			cmd.Env = []string{"SUDO_UID=123", "SUDO_USER=fixture"}
			out, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.code {
				t.Fatalf("exit %v, want %d: %s", err, tc.code, out)
			}
			if err != nil {
				want := map[int]string{65: "tunDigest", 69: "tunDownload", 73: "tunInstall"}[tc.code]
				for installing, code := range map[bool]string{true: want, false: "tunDenied"} {
					d, ok := AuthorizationError(err, installing).(*diag.Error)
					if !ok || d.Code != "diagnostic.runtime."+code {
						t.Fatalf("wrong result for install=%v status=%d: %v", installing, tc.code, d)
					}
				}
			}
			if tc.code == 0 && string(out) != "123\nfixture\n__tun\ngrant\nlazyclash-test\ninstance\nkey-digest\n" || tc.code != 0 && len(out) != 0 {
				t.Fatalf("unexpected staged invocation %q", out)
			}
			entries, err := os.ReadDir(filepath.Join(dir, "libexec"))
			if err != nil || len(entries) != 0 && !(tc.name == "existing symlink" && len(entries) == 1 && entries[0].Type()&os.ModeSymlink != 0) {
				t.Fatalf("staging leaked or helper overwritten: %v %v", entries, err)
			}
		})
	}
}
