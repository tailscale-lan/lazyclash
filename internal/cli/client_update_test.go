package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/selfupdate"
	"github.com/nelvko/lazyclash/internal/version"
)

func TestClientUpgradeCheckNoInstance(t *testing.T) {
	old := version.Current
	version.Current = "dev"
	defer func() { version.Current = old }()
	home := filepath.Join(t.TempDir(), "absent")
	out, stderr, err := localizedInstanceCLI(t, home, "upgrade", "--check")
	var release selfupdate.Result
	if err != nil || stderr != "" || json.Unmarshal([]byte(out), &release) != nil || release.Status != selfupdate.NotComparable || release.CanInstall || release.CurrentVersion != "dev" {
		t.Fatalf("check: %s %s %v", out, stderr, err)
	}
	if _, err := os.Stat(home); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("check created instance")
	}
	for _, lang := range []string{"en", "zh-Hans"} {
		out, _, err := localizedInstanceCLI(t, home, "--lang", lang, "upgrade", "--help")
		if err != nil || !strings.Contains(out, "Homebrew") || !strings.Contains(out, "npm") || !strings.Contains(out, "--yes") || strings.Contains(out, "Mihomo") {
			t.Fatalf("%s %v", out, err)
		}
	}
}
