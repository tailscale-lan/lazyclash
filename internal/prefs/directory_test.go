package prefs

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"os"
	"path/filepath"
	"testing"
)

func TestSettingsDirectoryScope(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SUDO_USER", "ordinary-user")
	data := filepath.Join(t.TempDir(), "lazyclash")
	for _, tc := range []struct {
		name, override, xdg, platform string
		uid                           int
		want                          string
	}{
		{"absolute", "", home + "/config/../config", "linux", 1000, filepath.Join(home, "config", "lazyclash")},
		{"relative", "", "rel", "linux", 1000, filepath.Join(home, ".config", "lazyclash")},
		{"unset", "", "", "darwin", 501, filepath.Join(home, ".config", "lazyclash")},
		{"linux-system", "", home + "/config", "linux", 0, data},
		{"explicit", data, home + "/config", "linux", 1000, data},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", tc.xdg)
			got, err := directory(tc.override, data, tc.platform, tc.uid)
			if got != tc.want || err != nil {
				t.Fatalf("dir=%s, want %s (%v)", got, tc.want, err)
			}
			if _, err := os.Stat(got); !os.IsNotExist(err) {
				t.Fatal("lookup created directory", err)
			}
		})
	}
}

func TestSettingsRejectUnknownKeysWithoutOverwriting(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	path := filepath.Join(dir, Filename)
	for _, raw := range []string{`{"retiredField":true}`, `{"Theme":"dark"}{}`} {
		testutil.NoError(t, os.WriteFile(path, []byte(raw), 0600))
		if err := Edit(t.Context(), home, dir, func(v *Values) error { v.Theme = ThemeLight; return nil }); err == nil {
			t.Fatal("invalid settings rewritten")
		}
		if after, err := os.ReadFile(path); err != nil || string(after) != raw {
			t.Fatal("original settings changed", err)
		}
	}
}
