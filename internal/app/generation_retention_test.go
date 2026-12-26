package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func retentionTarget(t *testing.T, a *App) string {
	t.Helper()
	target, err := os.Readlink(filepath.Join(a.Home, "installation", "current"))
	testutil.NoError(t, err)
	return target
}

func changeRetentionMode(t *testing.T, a *App, mode string) string {
	t.Helper()
	before := retentionTarget(t, a)
	testutil.NoError(t, a.SetMode(t.Context(), mode))
	after := retentionTarget(t, a)
	if after == before {
		t.Fatal("mode change did not publish a new generation")
	}
	return after
}

func TestGenerationRetentionRepeatedChangesKeepOnlyLatestPair(t *testing.T) {
	a, _ := installedApp(t)
	addFixtureProfile(t, a, "active")
	current := retentionTarget(t, a)
	for i := range 20 {
		previous := current
		current = changeRetentionMode(t, a, []string{"global", "direct"}[i%2])
		want := []string{filepath.Base(previous), filepath.Base(current)}
		slices.Sort(want)
		if got := profileGenerationNames(t, a); !slices.Equal(got, want) {
			t.Fatalf("change %d: retained %v, want %v", i+1, got, want)
		}
	}
}

func TestGenerationRetentionKeepsLastSuccessfulPairAndUnpublishedFiles(t *testing.T) {
	a, _ := installedApp(t)
	addFixtureProfile(t, a, "active")
	base := filepath.Join(a.Home, "installation")
	first := retentionTarget(t, a)
	previous := changeRetentionMode(t, a, "global")
	// A newer, internally consistent candidate is not the previous commit.
	unpublished := stageFixtureGeneration(t, a).New
	current := changeRetentionMode(t, a, "direct")
	var pin os.FileInfo
	for _, target := range []string{previous, current} {
		m, _, err := a.loadGeneration(target)
		testutil.NoError(t, err)
		rebuilt, err := a.buildAppliedRecipe(t.Context(), m)
		if err != nil || digest(rebuilt.config) != m.SHA {
			t.Fatal("retained generation cannot reproduce its configuration", err)
		}
		info, err := os.Lstat(filepath.Join(base, target, generationRecipeSourceFile))
		if err != nil || !info.Mode().IsRegular() || pin != nil && os.SameFile(pin, info) {
			t.Fatal("each retained generation needs its own regular source file", err)
		}
		pin = info
	}
	if _, _, err := a.loadGeneration(unpublished); err != nil {
		t.Fatal("lost an unpublished generation", err)
	}
	assertMissing(t, filepath.Join(base, first))
	want := []string{filepath.Base(previous), filepath.Base(current), filepath.Base(unpublished)}
	slices.Sort(want)
	if got := profileGenerationNames(t, a); !slices.Equal(got, want) {
		t.Fatalf("remaining generations = %v, want %v", got, want)
	}
}

func TestGenerationRetentionPreservesChangedHistory(t *testing.T) {
	for _, change := range []string{"manifest while current", "config and matching manifest", "replaced directory",
		"replaced file", "extra file", "symlink", "hard link", "permissions"} {
		t.Run(change, func(t *testing.T) {
			a, _ := installedApp(t)
			addFixtureProfile(t, a, "active")
			dir := filepath.Join(a.Home, "installation", retentionTarget(t, a))
			meta := filepath.Join(dir, "manifest.json")
			cfg := filepath.Join(dir, "config.yaml")
			source := filepath.Join(dir, generationRecipeSourceFile)
			if change == "manifest while current" {
				write(t, meta, append(read(t, meta), '\n'))
			}
			changeRetentionMode(t, a, "global")
			outside := filepath.Join(t.TempDir(), "other")
			var err error
			switch change {
			case "config and matching manifest":
				old := read(t, cfg)
				next := append(old, '\n')
				write(t, cfg, next)
				write(t, meta, bytes.Replace(read(t, meta), []byte(digest(old)), []byte(digest(next)), 1))
			case "replaced directory":
				testutil.NoError(t, os.Rename(dir, outside))
				testutil.NoError(t, os.Mkdir(dir, 0700))
				// Keep the original child inodes and permissions.
				for _, path := range []string{meta, cfg, source} {
					testutil.NoError(t, os.Rename(filepath.Join(outside, filepath.Base(path)), path))
				}
			case "replaced file":
				write(t, outside, read(t, source))
				err = os.Rename(outside, source)
			case "extra file":
				write(t, filepath.Join(dir, "user-file"), []byte("keep"))
			case "symlink":
				testutil.NoError(t, os.Rename(source, outside))
				err = os.Symlink(outside, source)
			case "hard link":
				err = os.Link(source, outside)
			case "permissions":
				err = os.Chmod(source, 0400)
			}
			testutil.NoError(t, err)
			files, err := os.ReadDir(dir)
			testutil.NoError(t, err)
			before := make(map[string][]byte)
			for _, file := range files {
				name := filepath.Join(dir, file.Name())
				before[name] = read(t, name)
			}
			changeRetentionMode(t, a, "direct")
			for name, data := range before {
				if !bytes.Equal(read(t, name), data) {
					t.Fatal("cleanup modified an untrusted generation")
				}
			}
		})
	}
}

func TestGenerationRetentionProtectsLocalSubscriptionUntilReleased(t *testing.T) {
	for _, kind := range []string{"direct", "directory symlink", "through parent"} {
		t.Run(kind, func(t *testing.T) {
			a, _ := installedApp(t)
			addFixtureProfile(t, a, "active")
			dir := filepath.Join(a.Home, "installation", retentionTarget(t, a))
			parent := dir
			if kind != "direct" {
				parent = filepath.Join(t.TempDir(), "link")
				testutil.NoError(t, os.Symlink(dir, parent))
			}
			source := filepath.Join(parent, generationRecipeSourceFile)
			if kind == "through parent" {
				write(t, filepath.Join(a.Home, "fixture.yaml"), read(t, source))
				source = parent + "/../../../fixture.yaml"
			}
			testutil.NoError(t, addTestSubscription(t.Context(), a, "other", source))
			changeRetentionMode(t, a, "global")
			changeRetentionMode(t, a, "direct")
			if err := a.Refresh(t.Context(), "other"); err != nil {
				t.Fatal("a local subscription lost its source", err)
			}
			testutil.NoError(t, a.DeleteProfileWithReplacement(t.Context(), testProfileID(t, a, "other"), ""))
			changeRetentionMode(t, a, "rule")
			assertMissing(t, dir)
		})
	}
}

func TestGenerationRetentionBindsPathCheckToValidatedConfig(t *testing.T) {
	a, _ := installedApp(t)
	m, current, err := a.load()
	testutil.NoError(t, err)
	_, path, _ := a.paths()
	cfg := read(t, path)
	candidate := &geoCandidate{assetFreeSHA: digest(cfg)}
	configWithPaths := append(cfg, []byte("\ntls: {private-key: /other/key}\n")...)
	tx, err := a.stageGeneration(current, m, configWithPaths, candidate)
	testutil.NoError(t, err)
	defer tx.discard()
	if tx.files.NoAssets {
		t.Fatal("the rollback configuration's path check was reused for a different input")
	}
}

func TestGenerationRetentionRequiresSettledCommit(t *testing.T) {
	a, _ := installedApp(t)
	base := filepath.Join(a.Home, "installation")
	first := filepath.Join(base, retentionTarget(t, a))
	changeRetentionMode(t, a, "global")
	tx := stageFixtureGeneration(t, a)
	testutil.NoError(t, tx.publish())
	// The pointer alone is not a successful commit. Neither inspection nor
	// an inner transaction may act on behalf of the last pending journal.
	history := filepath.Join(base, generationHistoryFile)
	before := read(t, history)
	for _, name := range []string{applyJournalName, coreJournalName, installJournalName, removalJournalName, profileEditJournalName, profileSourceEditJournalName} {
		path := filepath.Join(a.Home, name)
		write(t, path, []byte("interrupted"))
		a.retainGenerations(tx.Old, tx.files)
		if got := generationReport(t, a); got.Count != 3 || !bytes.Equal(before, read(t, history)) || string(read(t, path)) != "interrupted" {
			t.Fatalf("retirement with pending %s: %+v", name, got)
		}
		testutil.NoError(t, os.Remove(path))
	}
	pending := filepath.Join(a.Home, "profiles", ".pending")
	testutil.NoError(t, os.MkdirAll(pending, 0700))
	a.retainGenerations(tx.Old, tx.files)
	if err := os.Remove(pending); err != nil {
		t.Fatal("retention touched an unfinished library write", err)
	}
	if got := generationReport(t, a); got.Count != 3 || !bytes.Equal(before, read(t, history)) {
		t.Fatal("observation changed history without a transaction")
	}
	a.retainGenerations(tx.Old, tx.files)
	assertMissing(t, first)
}

func TestGenerationRetentionPreservesLastSuccessAcrossPointerChange(t *testing.T) {
	a, _ := installedApp(t)
	base := filepath.Join(a.Home, "installation")
	first := retentionTarget(t, a)
	second := changeRetentionMode(t, a, "global")
	testutil.NoError(t, store.Switch(filepath.Join(base, "current"), first, second))
	changeRetentionMode(t, a, "direct")
	for _, target := range []string{first, second} {
		if _, _, err := a.loadGeneration(target); err != nil {
			t.Fatal("an unexpected pointer switch lost a possible predecessor", err)
		}
	}
	changeRetentionMode(t, a, "global")
	if got := generationReport(t, a); got.Count != 2 {
		t.Fatal("newly confirmed pair did not allow retirement", got)
	}
}

func TestGenerationRetentionPreservesEmergencyGenerations(t *testing.T) {
	a, _ := installedApp(t)
	addFixtureProfile(t, a, "active")
	m, target, err := a.load()
	testutil.NoError(t, err)
	m.Build = nil
	raw, err := json.Marshal(m)
	testutil.NoError(t, err)
	write(t, filepath.Join(a.Home, "installation", target, "manifest.json"), raw)
	incomplete := changeRetentionMode(t, a, "global")
	changeRetentionMode(t, a, "direct")
	changeRetentionMode(t, a, "rule")
	if _, _, err := a.loadGeneration(incomplete); err != nil {
		t.Fatal("a generation without its pinned recipe cannot be retired", err)
	}
}

func TestGenerationRetentionNeverRecreatesMissingEvidence(t *testing.T) {
	for _, kind := range []string{"lost", "modified", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			a, _ := installedApp(t)
			base := filepath.Join(a.Home, "installation")
			first := retentionTarget(t, a)
			changeRetentionMode(t, a, "global")
			path := filepath.Join(base, generationHistoryFile)
			testutil.NoError(t, os.Remove(path))
			switch kind {
			case "modified":
				write(t, path, []byte("external"))
			case "symlink":
				outside := fixtureFile(t, "history", []byte("external"))
				testutil.NoError(t, os.Symlink(outside, path))
			}
			changeRetentionMode(t, a, "direct")
			changeRetentionMode(t, a, "rule")
			changeRetentionMode(t, a, "global")
			if _, _, err := a.loadGeneration(first); err != nil {
				t.Fatal("retired an unverified generation", err)
			}
			if kind != "lost" && string(read(t, path)) != "external" {
				t.Fatal("overwrote an unknown history file")
			}
		})
	}
}

func TestGenerationRetentionPreservesDetachedFilesAndAllowsUninstall(t *testing.T) {
	a, _ := installedApp(t)
	first := retentionTarget(t, a)
	changeRetentionMode(t, a, "global")
	retired := filepath.Join(a.Home, retiringGeneration)
	testutil.NoError(t, os.Mkdir(retired, 0700))
	partial := filepath.Join(retired, "config.yaml")
	write(t, partial, []byte("untouched"))
	changeRetentionMode(t, a, "direct")
	if got := generationReport(t, a); !got.Incomplete || got.Count != 3 {
		t.Fatalf("unreported interrupted retirement: %+v", got)
	}
	if _, _, err := a.loadGeneration(first); err != nil {
		t.Fatal("cleanup did not preserve its original when detach failed", err)
	}
	if err := a.RemoveCore(t.Context()); err != nil {
		t.Fatal("partial retirement blocked uninstall", err)
	}
	if string(read(t, partial)) != "untouched" {
		t.Fatal("uninstall adopted an incomplete retirement")
	}
}

func TestGenerationRetentionInterruptedAfterDetach(t *testing.T) {
	a, _ := installedApp(t)
	first := filepath.Join(a.Home, "installation", retentionTarget(t, a))
	changeRetentionMode(t, a, "global")
	tx := stageFixtureGeneration(t, a)
	testutil.NoError(t, tx.publish())
	slot := filepath.Join(a.Home, retiringGeneration)
	testutil.NoError(t, detachGeneration(first, slot))
	testutil.NoError(t, os.Remove(filepath.Join(slot, "manifest.json")))
	partial := filepath.Join(slot, "config.yaml")
	before := read(t, partial)
	changeRetentionMode(t, a, "direct")
	changeRetentionMode(t, a, "rule")
	if got := generationReport(t, a); !got.Incomplete || got.Count != 4 || got.Current != 1 {
		t.Fatalf("an interrupted removal was not preserved: %+v", got)
	}
	if err := a.RemoveCore(t.Context()); err != nil {
		t.Fatal("an interrupted removal blocked uninstall", err)
	}
	if !bytes.Equal(before, read(t, partial)) {
		t.Fatal("unexpected change to the detached configuration")
	}
}

func TestGenerationRetentionProtectsAliasesInBothConfigs(t *testing.T) {
	a, _ := installedApp(t)
	addFixtureProfile(t, a, "active")
	dir := filepath.Join(a.Home, "installation", retentionTarget(t, a))
	alias := filepath.Join(t.TempDir(), "asset")
	testutil.NoError(t, os.Symlink(dir, alias))
	changeRetentionMode(t, a, "global")
	override := "proxies:\n  - name: local\n    type: ssh\n    server: localhost\n    port: 22\n    username: fixture\n    private-key: " + filepath.Join(alias, generationRecipeSourceFile) + "\n"
	testutil.NoError(t, editProfileOverrides(t, a, "active", []byte(override)))
	read(t, filepath.Join(dir, "config.yaml"))
	testutil.NoError(t, editProfileOverrides(t, a, "active", nil))
	read(t, filepath.Join(dir, "config.yaml"))
	changeRetentionMode(t, a, "rule")
	assertMissing(t, dir)
}

func TestGenerationRetentionCannotRecordCommit(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("requires directory write permissions to be enforced")
	}
	a, _ := installedApp(t)
	base := filepath.Join(a.Home, "installation")
	record := filepath.Join(base, generationHistoryFile)
	before := read(t, record)
	tx := stageFixtureGeneration(t, a)
	testutil.NoError(t, tx.publish())
	testutil.NoError(t, os.Chmod(base, 0555))
	a.retainGenerations(tx.Old, tx.files)
	testutil.NoError(t, os.Chmod(base, 0700))
	if retentionTarget(t, a) != tx.New || !bytes.Equal(before, read(t, record)) {
		t.Fatal("failed history write changed the committed selection or original record")
	}
	changeRetentionMode(t, a, "global")
	changeRetentionMode(t, a, "direct")
	if _, _, err := a.loadGeneration(tx.New); err != nil {
		t.Fatal("a later cleanup adopted a generation without evidence", err)
	}
}
