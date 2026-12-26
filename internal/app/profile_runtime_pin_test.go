package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/testutil"
)

const runtimePinFixtureID = "0123456789abcdef"

func writeAppliedPinFixture(t *testing.T, a *App) (manifest, string) {
	t.Helper()
	m, old, err := a.load()
	testutil.NoError(t, err)
	const source = "# private runtime input\nrules: ['DOMAIN,runtime-pin.invalid,DIRECT', 'MATCH,REJECT']\n"
	m.Applied = runtimePinFixtureID
	m.Build = &buildRecord{Profile: runtimePinFixtureID, Recipe: &pinnedProfileRecipe{
		Core: "mihomo", Revision: digest([]byte(source)), Source: source,
	}}
	built, err := a.buildAppliedRecipe(t.Context(), m)
	testutil.NoError(t, err)
	next, err := a.writeGeneration(filepath.Join(a.Home, "installation"), m, built.config)
	testutil.NoError(t, err)
	if old == next {
		t.Fatal("expected a separate generation")
	}
	return m, next
}

func TestSubscriptionRuntimeReadsOnlyItsPrivateGenerationPin(t *testing.T) {
	a, _ := installedApp(t)
	m, generation := writeAppliedPinFixture(t, a)
	base := filepath.Join(a.Home, "installation", generation)
	path := filepath.Join(base, generationRecipeSourceFile)
	if raw := read(t, path); string(raw) != m.Build.Recipe.Source {
		t.Fatalf("unexpected runtime pin: %q", raw)
	}
	if info, err := os.Lstat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("recipe source is not private: %v, %v", info, err)
	}
	if raw := read(t, filepath.Join(base, "manifest.json")); bytes.Contains(raw, []byte("runtime-pin.invalid")) {
		t.Fatal("manifest duplicates the private source bytes")
	}
	// The writable subscription is absent from the library altogether. A
	// different same-ID managed file cannot change this single-generation pin.
	managed := filepath.Join(a.Home, "profiles", runtimePinFixtureID, "source.yaml")
	testutil.NoError(t, os.MkdirAll(filepath.Dir(managed), 0700))
	write(t, managed, []byte("rules: ['DOMAIN,new-unselected.invalid,DIRECT', 'MATCH,REJECT']\n"))
	for _, test := range []string{"changed saved file", "deleted saved file"} {
		t.Run(test, func(t *testing.T) {
			applied, _, err := a.loadGeneration(generation)
			testutil.NoError(t, err)
			built, err := a.buildAppliedRecipe(t.Context(), applied)
			if err != nil || !bytes.Contains(built.config, []byte("runtime-pin.invalid")) || bytes.Contains(built.config, []byte("new-unselected.invalid")) {
				t.Fatalf("generation did not rebuild its own accepted source: %s, %v", built.config, err)
			}
		})
		if test == "changed saved file" {
			testutil.NoError(t, os.Remove(managed))
		}
	}
}

func TestGenerationPinTamperingPreventsRecoveryAndRemoval(t *testing.T) {
	for _, change := range []string{"changed", "missing", "symlink"} {
		t.Run(change, func(t *testing.T) {
			a, _ := installedApp(t)
			owner, generation := writeAppliedPinFixture(t, a)
			dir := filepath.Join(a.Home, "installation", generation)
			path := filepath.Join(dir, generationRecipeSourceFile)
			metadataSHA := digest(read(t, filepath.Join(dir, "manifest.json")))
			configSHA := digest(read(t, filepath.Join(dir, "config.yaml")))
			if _, err := a.generationGuard(generation); err != nil {
				t.Fatal(err)
			}
			if _, err := a.removalTree(owner, nil); err != nil {
				t.Fatal("ordinary installation removal did not recognize the pin", err)
			}
			testutil.NoError(t, os.Remove(path))
			switch change {
			case "changed":
				write(t, path, []byte("rules: []\n"))
			case "symlink":
				target := filepath.Join(t.TempDir(), "original.yaml")
				write(t, target, []byte(owner.Build.Recipe.Source))
				testutil.NoError(t, os.Symlink(target, path))
			}
			if _, _, err := a.loadGeneration(generation); err == nil {
				t.Fatal("accepted an unavailable or modified pin")
			}
			if _, err := a.generationGuard(generation); err == nil {
				t.Fatal("rollback guard accepted an unavailable or modified pin")
			}
			if _, err := a.removalTree(owner, nil); err == nil {
				t.Fatal("uninstall accepted an unavailable or modified pin")
			}
			if err := removeStagedGeneration(dir, metadataSHA, configSHA); err == nil {
				t.Fatal("recovery removed a modified generation")
			}
			if _, err := os.Stat(filepath.Join(dir, "config.yaml")); err != nil {
				t.Fatal("recovery removed a file it could not verify:", err)
			}
		})
	}
}

func TestScopedYAMLFormattingDoesNotChangePinnedRecipeIdentity(t *testing.T) {
	a, _ := installedApp(t)
	const rule = "DOMAIN,test.invalid,DIRECT"
	formats := []string{"prepend: ['" + rule + "']\n", "# annotation\nprepend:\n  - '" + rule + "'\nappend: []\nremove: []\n"}
	var fingerprints []string
	for _, raw := range formats {
		const source = "rules: ['MATCH,REJECT']\n"
		lib := profile.Library{Profiles: map[string]profile.Record{runtimePinFixtureID: {Spec: profile.Spec{
			Core: "mihomo", Revision: digest([]byte(source)), Source: source, Customization: profile.Customization{Rules: raw},
		}}}}
		r, _, err := a.recipeRecord(lib, runtimePinFixtureID)
		testutil.NoError(t, err)
		if r.Recipe == nil || !strings.Contains(r.Recipe.Edits, rule) || strings.Contains(r.Recipe.Edits, "annotation") {
			t.Fatal("runtime recipe did not compile only the semantic patch")
		}
		fingerprints = append(fingerprints, r.fingerprint())
	}
	if fingerprints[0] != fingerprints[1] {
		t.Fatal("format-only edit changed runtime identity")
	}
}
