package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/testutil"
	"github.com/nelvko/lazyclash/internal/version"
)

func TestAboutPlainOutputAndAliasAreReadOnly(t *testing.T) {
	t.Setenv("CLICOLOR_FORCE", "1")
	t.Setenv("LC_ALL", "C")
	home := filepath.Join(t.TempDir(), "no-instance")
	for _, name := range []string{"about", "cat"} {
		for lang, hint := range map[string]string{"en": "press S to switch between day and night", "zh-Hans": "按 S 切换昼夜"} {
			help, _, err := localizedInstanceCLI(t, home, name, "--lang", lang, "--help")
			if err != nil || !strings.Contains(strings.Join(strings.Fields(help), " "), hint) {
				t.Fatalf("%s --help (%s): %q, %v", name, lang, help, err)
			}
		}
		out, stderr, err := localizedInstanceCLI(t, home, name, "--lang", "zh-Hans")
		if err != nil || stderr != "" || out != "lazyclash "+version.Display()+"\n在终端里轻松管理 Mihomo\nhttps://github.com/tailscale-lan/lazyclash\n" {
			t.Fatalf("%s: stdout=%q stderr=%q err=%v", name, out, stderr, err)
		}
		if output, _, err := localizedInstanceCLI(t, home, name, "extra"); ExitCode(err) != 2 || output != "" {
			t.Fatalf("%s accepted an argument: %q %v", name, output, err)
		}
	}
	help, _, err := localizedInstanceCLI(t, home, "--help")
	if err != nil || !strings.Contains(help, "\n  about ") || strings.Contains(help, "\n  cat ") {
		t.Fatalf("expected only the public command in help: %s, %v", help, err)
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Fatalf("About created instance data: %v", err)
	}
}

func TestAboutUsesOnlyDisplayPreferences(t *testing.T) {
	home := t.TempDir()
	saved := []byte("{\"Language\":\"zh-Hans\",\"Theme\":\"light\",\"unrelated\":true}")
	file := filepath.Join(home, prefs.Filename)
	testutil.NoError(t, os.WriteFile(file, saved, 0600))
	root := newCommand(home, "", []string{"about"})
	locale, theme := commandAppearance(root)
	if theme != "light" || locale.Language() != "zh-Hans" {
		t.Fatalf("got %q theme and %s locale", theme, locale.Language())
	}
	got, _, err := localizedInstanceCLI(t, home, "--lang", "en", "about")
	if err != nil || !strings.Contains(got, "A terminal client for Mihomo") {
		t.Fatalf("explicit override: %q, %v", got, err)
	}
	if out, _, err := localizedInstanceCLI(t, home, "-v"); err != nil || out != version.Display()+"\n" {
		t.Fatalf("unexpected version: %q, %v", out, err)
	}
	if entries, err := os.ReadDir(home); err != nil || len(entries) != 1 {
		t.Fatal("About should not lock or recover the instance")
	}
	if after, err := os.ReadFile(file); err != nil || string(after) != string(saved) {
		t.Fatal("About changed settings")
	}
}
