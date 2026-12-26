package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestLanguagePreferencePersistsAndPreservesOtherPreferences(t *testing.T) {
	a, _ := testApp(t)
	network := download.Config{Method: download.MethodEnvironment}
	testutil.NoError(t, a.SaveNetworkPreferences(t.Context(), network))
	testutil.NoError(t, a.SetGuideDismissed(t.Context(), true))
	for _, language := range []string{"zh-Hans", "auto", "en"} {
		testutil.NoError(t, a.SaveLanguagePreference(t.Context(), language))
		other, err := New(a.Home, a.Name)
		testutil.NoError(t, err)
		p, err := other.ReadPreferences(t.Context())
		if err != nil || p.Language != language || p.Network != network || !p.GuideDismissed {
			t.Fatalf("preferences=%+v err=%v", p, err)
		}
		info, err := os.Stat(filepath.Join(a.SettingsDir, "settings.json"))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("permissions=%v err=%v", info, err)
		}
	}
	before := read(t, filepath.Join(a.SettingsDir, "settings.json"))
	if err := a.SaveLanguagePreference(t.Context(), "invalid"); err == nil {
		t.Fatal("unsupported language saved")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := a.SaveLanguagePreference(ctx, "zh-Hans"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
	if string(read(t, filepath.Join(a.SettingsDir, "settings.json"))) != string(before) {
		t.Fatal("failed save changed preferences")
	}
}

func TestLanguagePreferenceAcceptsLegacyFileAndPreservesDamagedFile(t *testing.T) {
	a, _ := testApp(t)
	path := filepath.Join(a.SettingsDir, "settings.json")
	write(t, path, []byte(`{"Network":{"method":"direct"},"HasRun":true}`))
	p, err := a.ReadPreferences(t.Context())
	if err != nil || p.Language != "" || !p.HasRun {
		t.Fatalf("legacy=%+v err=%v", p, err)
	}
	testutil.NoError(t, a.SaveLanguagePreference(t.Context(), "zh-Hans"))
	write(t, path, []byte("damaged user preferences"))
	if err := a.SaveLanguagePreference(t.Context(), "en"); err == nil {
		t.Fatal("damaged preferences overwritten")
	}
	if string(read(t, path)) != "damaged user preferences" {
		t.Fatal("damaged file changed")
	}
}
