package prefs

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestWebsitePreferencesPersistDefaultsEditsAndAnEmptyList(t *testing.T) {
	a := WebsiteList{Home: t.TempDir(), SettingsDir: t.TempDir()}
	path := filepath.Join(a.SettingsDir, "settings.json")
	testutil.NoError(t, os.WriteFile(path, []byte(`{"Language":"zh-Hans"}`), 0600))
	p, _, err := Read(a.SettingsDir)
	defaults := []Website{
		{Name: "GitHub", URL: "https://github.com/"},
		{Name: "Google", URL: "https://www.google.com/"},
		{Name: "Cloudflare", URL: "https://www.cloudflare.com/"},
		{Name: "Bilibili", URL: "https://www.bilibili.com/"},
	}
	if err != nil || !slices.Equal(p.Sites(), defaults) {
		t.Fatal(p.Sites(), err)
	}
	for _, site := range defaults {
		if _, err := a.Remove(t.Context(), site); err != nil {
			t.Fatal(err)
		}
	}
	testutil.NoError(t, Edit(t.Context(), a.Home, a.SettingsDir, func(v *Values) error { v.Theme = ThemeLight; return nil }))
	p, _, err = Read(a.SettingsDir)
	if err != nil || p.Websites == nil || len(p.Sites()) != 0 || p.Language != "zh-Hans" {
		t.Fatal(p, err)
	}
	want := Website{Name: "example.org", URL: "https://example.org/health"}
	got, err := a.Add(t.Context(), Website{URL: "  EXAMPLE.ORG:443/health "})
	if err != nil || !slices.Equal(got, []Website{want}) {
		t.Fatal(got, err)
	}
	p, _, err = Read(a.SettingsDir)
	if err != nil || !slices.Equal(p.Sites(), got) || p.Theme != ThemeLight {
		t.Fatal(p, err)
	}
	for _, duplicate := range []Website{
		{Name: "EXAMPLE.org", URL: "sample.org"},
		{Name: "Different name", URL: "https://EXAMPLE.org:443/health"},
	} {
		if _, err := a.Add(t.Context(), duplicate); err == nil {
			t.Fatal("duplicate accepted")
		}
	}
	if current, err := a.Remove(t.Context(), Website{Name: want.Name, URL: "https://example.org/old"}); err == nil || !slices.Equal(current, got) {
		t.Fatal("stale removal did not return the current list", current, err)
	}
	p, _, err = Read(a.SettingsDir)
	if err != nil || !slices.Equal(p.Sites(), got) {
		t.Fatal(p, err)
	}
	if _, err := a.Remove(t.Context(), want); err != nil {
		t.Fatal(err)
	}
	if current, err := a.Remove(t.Context(), want); err == nil || current == nil || len(current) > 0 {
		t.Fatal("stale removal did not return an explicitly empty list", current, err)
	}
}

func TestWebsitePreferencesKeepSavedSitesAndOrder(t *testing.T) {
	a := WebsiteList{Home: t.TempDir(), SettingsDir: t.TempDir()}
	testutil.NoError(t, os.WriteFile(filepath.Join(a.SettingsDir, "settings.json"), []byte(`{"Websites":[{"Name":"YouTube","URL":"https://www.youtube.com/"},{"Name":"GitHub","URL":"https://github.com/"}]}`), 0600))
	prefs, _, err := Read(a.SettingsDir)
	want := []Website{
		{Name: "YouTube", URL: "https://www.youtube.com/"},
		{Name: "GitHub", URL: "https://github.com/"},
	}
	if err != nil || !slices.Equal(prefs.Sites(), want) {
		t.Fatalf("saved websites = %v, want %v, err = %v", prefs.Sites(), want, err)
	}
}

func TestInvalidWebsitePreferencesAreRejectedAndPreserved(t *testing.T) {
	a := WebsiteList{Home: t.TempDir(), SettingsDir: t.TempDir()}
	for _, site := range []Website{
		{URL: "https://user:private-token@example.org"}, {URL: "https://example.org/?token=private-token"},
		{URL: "example.org/#private-token"}, {URL: "ftp://example.org"}, {URL: "example.org:65536"},
		{URL: "http://bad host/"}, {URL: "https://[nothost]/"}, {URL: ""}, {Name: "line\nprivate-token", URL: "example.org"},
	} {
		if _, err := a.Add(t.Context(), site); err == nil || strings.Contains(err.Error(), "private-token") {
			t.Fatal("invalid website accepted or sensitive input echoed")
		}
	}
	path := filepath.Join(a.SettingsDir, "settings.json")
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected preference file", err)
	}
	testutil.NoError(t, os.WriteFile(path, []byte(`{"Websites":[{"Name":"Example","URL":"https://example.org/?token=private-token"}]}`), 0600))
	before, err := os.ReadFile(path)
	testutil.NoError(t, err)
	if _, _, err := Read(a.SettingsDir); err == nil || strings.Contains(err.Error(), "private-token") {
		t.Fatal("invalid stored URL exposed")
	}
	if err := Edit(t.Context(), a.Home, a.SettingsDir, func(v *Values) error { v.Theme = ThemeDark; return nil }); err == nil {
		t.Fatal("invalid stored target accepted")
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
		t.Fatal("invalid stored target overwritten", err)
	}
}

func TestUpdateWebsitePreservesPositionAndOtherSessionEdits(t *testing.T) {
	a := WebsiteList{Home: t.TempDir(), SettingsDir: t.TempDir()}
	b := a
	current, err := b.Add(t.Context(), Website{URL: "status.example"})
	testutil.NoError(t, err)
	original := current[1]
	want := slices.Clone(current)
	want[1] = Website{Name: original.Name, URL: "https://google.example/check"}
	changed, err := a.Update(t.Context(), original, Website{Name: original.Name, URL: "GOOGLE.example:443/check"})
	if err != nil || !slices.Equal(changed, want) {
		t.Fatal(changed, err)
	}
	// A rename can keep the address, including after normalization.
	renamed := Website{Name: "Search", URL: want[1].URL}
	changed, err = b.Update(t.Context(), want[1], renamed)
	want[1] = renamed
	if err != nil || !slices.Equal(changed, want) {
		t.Fatal(changed, err)
	}
	for _, invalid := range []Website{
		{Name: "github", URL: "other.example"}, {Name: "Other", URL: "GITHUB.COM:443"},
		{Name: "Private", URL: "https://user:token@example.org"},
	} {
		if result, err := a.Update(t.Context(), renamed, invalid); err == nil || result != nil {
			t.Fatal("invalid update accepted", result, err)
		}
	}
	if result, err := a.Update(t.Context(), original, Website{URL: "old.example"}); err == nil || !slices.Equal(result, want) {
		t.Fatal("stale update did not return the current list", result, err)
	}
	prefs, _, err := Read(b.SettingsDir)
	if err != nil || !slices.Equal(prefs.Sites(), want) {
		t.Fatal(prefs.Websites, err)
	}
	left, err := b.Remove(t.Context(), renamed)
	testutil.NoError(t, err)
	if result, err := a.Update(t.Context(), renamed, Website{URL: "old.example"}); err == nil || !slices.Equal(result, left) {
		t.Fatal("stale update after deletion did not return the current list", result, err)
	}
}

func TestConcurrentWebsiteEditsPreserveOtherSessions(t *testing.T) {
	a := WebsiteList{Home: t.TempDir(), SettingsDir: t.TempDir()}
	b := WebsiteList{Home: t.TempDir(), SettingsDir: a.SettingsDir}
	errs := make(chan error, 2)
	go func() { _, err := a.Add(t.Context(), Website{URL: "a.example"}); errs <- err }()
	go func() { _, err := b.Add(t.Context(), Website{URL: "b.example"}); errs <- err }()
	for range 2 {
		testutil.NoError(t, <-errs)
	}
	p, _, err := Read(a.SettingsDir)
	if err != nil || len(p.Sites()) != len(DefaultWebsites())+2 {
		t.Fatal(p, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := a.Remove(ctx, p.Websites[0]); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	path := filepath.Join(a.SettingsDir, "settings.json")
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	after, _, err := Read(b.SettingsDir)
	if err != nil || !slices.Equal(after.Websites, p.Websites) {
		t.Fatal(after, err)
	}
}

func TestRelocateWebsiteKeepsOrderAcrossConcurrentChanges(t *testing.T) {
	a := WebsiteList{Home: t.TempDir(), SettingsDir: t.TempDir()}
	b := a
	initial := DefaultWebsites()
	one, two, three, four := initial[0], initial[1], initial[2], initial[3]
	five := Website{Name: "E", URL: "https://five.example/"}
	if _, err := b.Add(t.Context(), five); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		site, anchor Website
		after        bool
		want         []Website
	}{
		{one, four, false, []Website{two, three, one, four, five}},
		{five, two, true, []Website{two, five, three, one, four}},
		{two, four, true, []Website{five, three, one, four, two}},
		{four, five, false, []Website{four, five, three, one, two}},
		{three, three, true, []Website{four, five, three, one, two}},
	} {
		got, err := a.Relocate(t.Context(), step.site, step.anchor, step.after)
		if err != nil || !slices.Equal(got, step.want) {
			t.Fatal(step, got, err)
		}
		prefs, _, err := Read(b.SettingsDir)
		if err != nil || !slices.Equal(prefs.Sites(), step.want) {
			t.Fatal("relocation was not persisted", prefs.Websites, err)
		}
	}
}

func TestRelocateWebsiteRejectsStaleSourceAndNeighbor(t *testing.T) {
	initial := DefaultWebsites()
	source, anchor := initial[0], initial[2]
	for _, stale := range []Website{source, anchor} {
		for _, change := range []string{"rename", "change URL", "delete"} {
			t.Run(stale.Name+"/"+change, func(t *testing.T) {
				a := WebsiteList{Home: t.TempDir(), SettingsDir: t.TempDir()}
				b := a
				var current []Website
				var err error
				switch change {
				case "rename":
					current, err = b.Update(t.Context(), stale, Website{Name: "Renamed", URL: stale.URL})
				case "change URL":
					current, err = b.Update(t.Context(), stale, Website{Name: stale.Name, URL: "changed.example"})
				case "delete":
					current, err = b.Remove(t.Context(), stale)
				}
				testutil.NoError(t, err)
				if got, err := a.Relocate(t.Context(), source, anchor, true); err != errWebsiteMissing || !slices.Equal(got, current) {
					t.Fatal("stale drag did not return the current list", got, err)
				}
				prefs, _, err := Read(b.SettingsDir)
				if err != nil || !slices.Equal(current, prefs.Sites()) {
					t.Fatal("stale drag overwrote another session", prefs.Websites, err)
				}
			})
		}
	}
}
