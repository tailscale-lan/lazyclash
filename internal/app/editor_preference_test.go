package app

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"os"
	"path/filepath"
	"testing"
)

func TestSaveEditorPreferencePreservesOtherPreferencesAndValidates(t *testing.T) {
	a := &App{Home: t.TempDir(), SettingsDir: t.TempDir()}
	program := filepath.Join(t.TempDir(), "test editor")
	testutil.NoError(t, os.WriteFile(program, []byte("#!/bin/sh\n"), 0700))
	ctx := t.Context()
	testutil.NoError(t, a.SaveLanguagePreference(ctx, "zh-Hans"))
	testutil.NoError(t, a.SaveEditorPreference(ctx, program))
	if err := a.SaveEditorPreference(ctx, "not-installed-lc-test"); err == nil {
		t.Fatal("accepted unavailable editor")
	}
	prefs, err := a.ReadPreferences(ctx)
	if err != nil || prefs.Editor != program || prefs.Language != "zh-Hans" {
		t.Fatalf("preferences: %+v (%v)", prefs, err)
	}
	testutil.NoError(t, a.SaveEditorPreference(ctx, ""))
	prefs, err = a.ReadPreferences(ctx)
	if err != nil || prefs.Editor != "" {
		t.Fatal("could not restore automatic selection")
	}
}
