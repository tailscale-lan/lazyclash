package cli

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
)

func TestStatusHelpAndCompletionOnlyOfferJSON(t *testing.T) {
	home := filepath.Join(t.TempDir(), "absent")
	for _, lang := range []string{"en", "zh-Hans"} {
		for _, args := range [][]string{{"status", "--help"}, {"__complete", "status", "--"}} {
			out, _, err := localizedInstanceCLI(t, home, append([]string{"--lang", lang}, args...)...)
			if err != nil || !strings.Contains(out, "--json") || strings.Contains(out, "--generations") {
				t.Fatalf("%s %v: %v, %s", lang, args, err, out)
			}
		}
	}
}

func TestCoreHelpAndCompletionsAreReadOnly(t *testing.T) {
	home := filepath.Join(t.TempDir(), "absent")
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"core"}, []string{"运行管理", "开机自启", "安装与更新", "enable", "disable", "upgrade"}},
		{[]string{"help", "core", "uninstall"}, []string{"自动停止", "关闭自启", "保留订阅", "-y, --yes", "跳过卸载确认"}},
		{[]string{"on", "--help"}, []string{"Bash", "source", "提示符"}},
		{[]string{"help", "off"}, []string{"清除 lazyclash", "恢复原有绕过列表", "--stop", "所有终端和应用"}},
		{[]string{"__complete", "core", ""}, []string{"start\t", "enable\t", "disable\t", "uninstall\t"}},
		{[]string{"core", "enable", "--help"}, []string{"开启 systemd 开机自启", "保持内核当前运行状态", "内置监护进程"}},
		{[]string{"help", "core", "disable"}, []string{"关闭 systemd 开机自启", "保持内核当前运行状态", "内置监护进程"}},
	} {
		out, _, err := localizedInstanceCLI(t, home, append([]string{"--lang", "zh-Hans"}, tc.args...)...)
		if err != nil || strings.Contains(out, "__shell") || strings.Contains(out, "__service") {
			t.Fatalf("%v: %v, %s", tc.args, err, out)
		}
		// Help may wrap long examples. Completion delimiters are literal.
		if tc.args[0] != "__complete" {
			out = strings.Join(strings.Fields(out), " ")
		}
		for _, want := range tc.want {
			if !strings.Contains(out, want) {
				t.Errorf("%v missing %q: %s", tc.args, want, out)
			}
		}
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Fatalf("help or completion initialized an instance: %v", err)
	}
}

func TestHelpUsesRealCommandMetadataWithoutRunningHandlers(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("CLICOLOR_FORCE", "1") // Even forcing color must not decorate a pipe.
	t.Setenv("NO_COLOR", "")
	for _, args := range [][]string{{"-h"}, {"--help"}, {"help"}, {"inspect", "-h"}, {"help", "check"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			home := filepath.Join(t.TempDir(), "not-created")
			root := newCommand(home, "", args)
			root.Version = "application-owned-version"
			root.AddGroup(&cobra.Group{ID: "fixture", Title: "Fixture section"})
			root.PersistentFlags().String("fixture-root", "", "Shared fixture flag")
			ran := false
			target := &cobra.Command{
				Use: "inspect", Short: "Fixture description", Aliases: []string{"check"}, GroupID: "fixture",
				PreRun: func(*cobra.Command, []string) { ran = true },
				Run:    func(*cobra.Command, []string) { ran = true },
			}
			target.Flags().String("fixture-leaf", "", "Leaf fixture flag")
			root.AddCommand(target)
			count := len(root.Commands())
			var out, stderr bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&stderr)
			testutil.NoError(t, root.ExecuteContext(context.Background()))
			text := out.String()
			if ran || stderr.Len() != 0 || strings.Contains(text, "\x1b") ||
				!strings.Contains(text, "Usage") || !strings.Contains(text, "--fixture-root") ||
				!strings.Contains(text, "Fixture description") || !strings.Contains(text, "--lang") {
				t.Fatalf("invalid help from real command tree: stdout=%q stderr=%q executed=%v", text, stderr.String(), ran)
			}
			switch args[len(args)-1] {
			case "check":
				if !strings.Contains(text, "lazyclash inspect") || !strings.Contains(text, "--fixture-leaf") {
					t.Fatalf("alias did not resolve to the actual leaf: %q", text)
				}
			default:
				if len(args) == 1 && !strings.Contains(text, "Fixture section") {
					t.Fatalf("registered command group was not rendered: %q", text)
				}
			}
			if len(root.Commands()) != count || root.Version != "application-owned-version" {
				t.Fatal("Help modified the application's command tree or version")
			}
			if _, err := os.Stat(home); !os.IsNotExist(err) {
				t.Fatal("help initialized the instance", err)
			}
		})
	}
}

func TestMachineOutputAndErrorsStayOutsideHelp(t *testing.T) {
	t.Setenv("CLICOLOR_FORCE", "1")
	t.Setenv("TERM", "xterm-256color")
	for _, language := range []string{"en", "zh-Hans"} {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
		t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
		out, stderr, err := localizedInstanceCLI(t, home, "--lang", language, "status", "--json")
		if err != nil || stderr != "" || !json.Valid([]byte(out)) || strings.Contains(out, "\x1b") {
			t.Fatalf("status JSON changed: stdout=%q stderr=%q err=%v", out, stderr, err)
		}
		out, stderr, err = localizedInstanceCLI(t, home, "--lang", language, "status", "--json=not-bool")
		if code := ExitCode(err); code != 2 || out != "" || stderr == "" ||
			strings.Contains(stderr, "\x1b") || strings.Contains(stderr, "Usage") {
			t.Fatalf("wrong status error contract: code=%d stdout=%q stderr=%q", code, out, stderr)
		}
		out, stderr, err = localizedInstanceCLI(t, home, "--lang", language, "completion", "bash")
		if err != nil || stderr != "" || !strings.Contains(out, "__start_lazyclash") ||
			strings.Contains(out, "\x1b") || strings.Contains(out, "Fixture section") {
			t.Fatalf("completion output changed: stderr=%q err=%v", stderr, err)
		}
	}
}

func TestPublicHelpFitsTerminalAndPreservesLiteralValues(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		root := newCommand(t.TempDir(), "", []string{"--lang", lang})
		locale := commandLocale(root)
		var check func(*cobra.Command)
		check = func(cmd *cobra.Command) {
			for _, width := range []int{40, 60, 80, 120} {
				plain := formatHelp(cmd, locale, width, false)
				styled := formatHelp(cmd, locale, width, true)
				if strings.Contains(plain, "\x1b") || !strings.Contains(styled, "\x1b") || ansi.Strip(styled) != plain {
					t.Fatalf("%s %s %d: styled and plain help differ", lang, cmd.CommandPath(), width)
				}
				if cmd == root && width == 80 && strings.Count(plain, "\n") > 22 {
					t.Fatalf("root help exceeds one screen: %s", plain)
				}
				for line := range strings.Lines(plain) {
					line = strings.TrimSuffix(line, "\n")
					if ansi.StringWidth(line) > width || strings.TrimRight(line, " ") != line {
						t.Fatalf("%s %s %d: invalid line %q", lang, cmd.CommandPath(), width, line)
					}
				}
			}
			for _, child := range cmd.Commands() {
				if !child.Hidden {
					check(child)
				}
			}
		}
		check(root)
		for _, tc := range []struct {
			path string
			want []string
		}{
			{"core install", []string{"latest", "vX.Y.Z", "--bin <", "--core-version <", "HTTP(S)", "SOCKS5(H)"}},
			{"core upgrade", []string{"--check | --yes", "stable", "alpha", "direct", "accelerated", "environment"}},
			{"completion", []string{"<bash|zsh|fish|powershell>"}},
			{"about", []string{"cat"}},
		} {
			args := strings.Fields(tc.path)
			prefix := []string{"--lang", lang}
			a, _, err := localizedCLI(t, append(prefix, append(args, "--help")...)...)
			b, _, helpErr := localizedCLI(t, append(append(prefix, "help"), args...)...)
			if err != nil || helpErr != nil || a != b {
				t.Fatalf("%s %s: inconsistent help: %v %v\n%s\n%s", lang, tc.path, err, helpErr, a, b)
			}
			for _, value := range tc.want {
				if !strings.Contains(a, value) {
					t.Errorf("%s %s missing %q: %s", lang, tc.path, value, a)
				}
			}
		}
	}
}
