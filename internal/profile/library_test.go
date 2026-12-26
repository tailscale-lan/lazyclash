package profile

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	primaryID   = "1234000000000001"
	secondaryID = "1234000000000002"
)

func TestLibraryAllocatesStableIDsAndResolvesExactIDsBeforeNames(t *testing.T) {
	r := Repository{Root: t.TempDir()}
	lib := Library{Profiles: map[string]Record{
		primaryID:   {Name: "Café"},
		secondaryID: {Name: primaryID},
	}}
	orphanID := "1234000000000003"
	testutil.NoError(t, os.MkdirAll(filepath.Join(r.Root, profilesDirectory, orphanID), 0700))
	random := bytes.NewBuffer([]byte{
		0x12, 0x34, 0, 0, 0, 0, 0, 1, // indexed
		0x12, 0x34, 0, 0, 0, 0, 0, 3, // exists on disk, no index entry
		0x12, 0x34, 0, 0, 0, 0, 0, 4,
	})
	if id, err := r.newID(lib, random); err != nil || id != "1234000000000004" || !ValidID(id) {
		t.Fatalf("generated id = %q, %v", id, err)
	}
	for _, value := range []string{"fallback", "default", "global", "../outside.yaml", "123400000000000", "A234000000000001"} {
		if ValidID(value) {
			t.Errorf("insecure or invalid ID accepted: %q", value)
		}
	}
	for reference, want := range map[string]string{primaryID: primaryID, " " + primaryID: secondaryID, " CAFE\u0301 ": primaryID} {
		if got, err := lib.ResolveID(reference); err != nil || got != want {
			t.Errorf("ResolveID(%q) = %q, %v; want %q", reference, got, err, want)
		}
	}
}

func savedFixture(name string, raw []byte) Record {
	return Record{
		Spec: Spec{Core: "mihomo", Revision: Hash(raw), Source: string(raw)},
		Name: name, NameSource: NameCustom, NameBase: name, Address: "https://example.invalid/private-token",
		UpdatedAt: time.Date(2026, 10, 30, 0, 0, 0, 0, time.UTC),
	}
}

func publishedRepository(t *testing.T) (Repository, Library, []byte, []byte) {
	t.Helper()
	r := Repository{Root: filepath.Join(t.TempDir(), "data")}
	lib, old, err := r.Load()
	if err != nil || old != nil || len(lib.Profiles) != 0 {
		t.Fatal("fresh repository is not empty", err)
	}
	source := []byte("proxies: [{name: initial, type: direct}]\n")
	lib.Profiles[primaryID] = savedFixture("Primary", source)
	testutil.NoError(t, r.Save(lib, old))
	lib, old, err = r.Load()
	testutil.NoError(t, err)
	return r, lib, old, source
}

func TestRepositoryPersistsSeparateYAMLAndKeepsOnlyMetadataInIndex(t *testing.T) {
	r, lib, expected, source := publishedRepository(t)
	entry := lib.Profiles[primaryID]
	entry.Spec.Customization = Customization{
		Override: Override{Overrides: "# profile override\nlog-level: error\n", OverridesDisabled: true},
		Rules:    "# rule comment\nappend:\n  - MATCH,DIRECT\n",
		Proxies:  "# proxy comment\nappend: [{name: direct, type: direct}]\n",
		Groups:   "# group comment\nprepend:\n  - {name: selected, type: select, proxies: [DIRECT]}\n",
	}
	lib.Profiles[primaryID] = entry
	lib.Global = Override{Overrides: "# global override\nipv6: false\n"}
	testutil.NoError(t, r.Save(lib, expected))
	reopened, index, err := r.Load()
	if err != nil || reopened.DocumentError(primaryID) != nil || reopened.DocumentError("") != nil ||
		reopened.Profiles[primaryID] != entry || reopened.Global != lib.Global {
		t.Fatal("the individual raw documents did not reopen", err)
	}
	if strings.Contains(string(index), "comment") || strings.Contains(string(index), "log-level") ||
		strings.Contains(string(index), "ipv6") || !strings.Contains(string(index), `"overrides_disabled": true`) {
		t.Fatal("YAML leaked into metadata or the enabled flag was lost")
	}
	for _, doc := range []struct{ path, want string }{
		{filepath.Join(profilesDirectory, primaryID, "source.yaml"), string(source)},
		{filepath.Join(profilesDirectory, primaryID, "rules.yaml"), entry.Spec.Rules},
		{filepath.Join(profilesDirectory, primaryID, "proxies.yaml"), entry.Spec.Proxies},
		{filepath.Join(profilesDirectory, primaryID, "groups.yaml"), entry.Spec.Groups},
		{filepath.Join(profilesDirectory, primaryID, "overrides", "default.yaml"), entry.Spec.Overrides},
		{filepath.Join(profilesDirectory, "global", "overrides", "default.yaml"), lib.Global.Overrides},
	} {
		path := filepath.Join(r.Root, doc.path)
		got, err := os.ReadFile(path)
		if err != nil || string(got) != doc.want {
			t.Fatalf("%s does not contain the exact input: %v", doc.path, err)
		}
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("%s is not private: %v", doc.path, err)
		}
	}
	if _, err := os.Stat(filepath.Join(r.Root, profilesDirectory, pendingDocuments)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("successful save kept its undo data", err)
	}
}

func TestRepositoryStaleEditCannotReplaceNewerProfiles(t *testing.T) {
	r, stale, staleIndex, source := publishedRepository(t)
	latest, expected, err := r.Load()
	testutil.NoError(t, err)
	latest.Profiles[secondaryID] = savedFixture("Secondary", source)
	testutil.NoError(t, r.Save(latest, expected))
	_, committed, err := r.Load()
	testutil.NoError(t, err)
	delete(stale.Profiles, primaryID)
	if err := r.Save(stale, staleIndex); err == nil {
		t.Fatal("stale editor discarded a newer profile")
	}
	reopened, actual, err := r.Load()
	if err != nil || !bytes.Equal(actual, committed) || len(reopened.Profiles) != 2 {
		t.Fatal("failed stale edit changed the committed library", err)
	}
}

func TestRepositoryStaleDocumentCannotOverwriteNewerYAMLWithUnchangedIndex(t *testing.T) {
	r, stale, oldIndex, _ := publishedRepository(t)
	latest, base, err := r.Load()
	testutil.NoError(t, err)
	entry := latest.Profiles[primaryID]
	entry.Spec.Rules = "# newest selection\nappend: [MATCH,DIRECT]\n"
	latest.Profiles[primaryID] = entry
	testutil.NoError(t, r.Save(latest, base))
	staleEntry := stale.Profiles[primaryID]
	staleEntry.Spec.Rules = "# old editor\n"
	stale.Profiles[primaryID] = staleEntry
	if err := r.Save(stale, oldIndex); err == nil {
		t.Fatal("refreshed raw document was overwritten from an old editor")
	}
	next, actual, err := r.Load()
	if err != nil || !bytes.Equal(oldIndex, actual) || next.Profiles[primaryID].Spec.Rules != entry.Spec.Rules {
		t.Fatal("document-only save modified metadata or lost the newest raw YAML", err)
	}
	entry.Spec.Rules = ""
	next.Profiles[primaryID] = entry
	testutil.NoError(t, r.Save(next, actual))
	if _, err := os.Stat(filepath.Join(r.Root, profilesDirectory, primaryID, "rules.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("empty optional document remained on disk", err)
	}
}

func TestRepositoryExternalIndexEditIsPreserved(t *testing.T) {
	r, lib, old, _ := publishedRepository(t)
	path := filepath.Join(r.Root, IndexFile)
	edited := []byte("user inspection: private-token\n")
	testutil.NoError(t, os.WriteFile(path, edited, 0600))
	if err := r.Save(lib, old); err == nil {
		t.Fatal("saved over an external edit")
	}
	if _, _, err := r.Load(); err == nil || strings.Contains(err.Error(), "private-token") {
		t.Fatal("damaged index was accepted or its content leaked", err)
	}
	actual, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(actual, edited) {
		t.Fatal("damaged index was rewritten instead of preserved", err)
	}
}

func TestOldLibraryIsNotReadOrWritten(t *testing.T) {
	r := Repository{Root: t.TempDir()}
	old := filepath.Join(r.Root, "configuration", "library.json")
	testutil.NoError(t, os.MkdirAll(filepath.Dir(old), 0700))
	private := []byte("old private data, not a valid new index\n")
	testutil.NoError(t, os.WriteFile(old, private, 0600))
	lib, index, err := r.Load()
	if err != nil || index != nil || len(lib.Profiles) != 0 {
		t.Fatal("old library was consulted", err)
	}
	testutil.NoError(t, r.Save(lib, index))
	if got, err := os.ReadFile(old); err != nil || !bytes.Equal(got, private) {
		t.Fatal("old library was overwritten or removed", err)
	}
}

func TestRepositoryRejectsUnrecognizedIndexAndEmbeddedYAML(t *testing.T) {
	for _, field := range []string{"default", "mode", "edits", "overrides", "rules", "proxies", "groups", "source"} {
		t.Run(field, func(t *testing.T) {
			r, _, index, _ := publishedRepository(t)
			var data map[string]any
			testutil.NoError(t, json.Unmarshal(index, &data))
			if field == "default" {
				data[field] = `private-rule`
			} else {
				data["profiles"].(map[string]any)[primaryID].(map[string]any)["spec"].(map[string]any)[field] = `private-rule`
			}
			invalid, err := json.Marshal(data)
			testutil.NoError(t, err)
			path := filepath.Join(r.Root, IndexFile)
			testutil.NoError(t, os.WriteFile(path, invalid, 0600))
			if _, _, err := r.Load(); err == nil || strings.Contains(err.Error(), "private-rule") {
				t.Fatal("unsupported structure was accepted or its data leaked", err)
			}
			if actual, err := os.ReadFile(path); err != nil || !bytes.Equal(actual, invalid) {
				t.Fatal("unsupported structure was silently rewritten", err)
			}
		})
	}
}

func TestSourceStagingAndInterruptedPromotionPreservePublishedSource(t *testing.T) {
	r, lib, index, original := publishedRepository(t)
	next := []byte("proxies: [{name: candidate, type: direct}]\n")
	revision, cleanup, err := r.StageSource(primaryID, Hash(original), next)
	testutil.NoError(t, err)
	defer cleanup()
	if revision != Hash(next) {
		t.Fatal("staging returned the wrong revision")
	}
	scope := filepath.Join(r.Root, profilesDirectory, primaryID)
	candidate := filepath.Join(scope, sourceCandidateFile)
	if got, err := os.ReadFile(candidate); err != nil || !bytes.Equal(got, next) {
		t.Fatal("candidate bytes changed", err)
	}
	if info, err := os.Stat(candidate); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("candidate did not get private permissions", err)
	}
	if got, err := r.ReadSource(primaryID, Hash(original)); err != nil || !bytes.Equal(got, original) {
		t.Fatal("staging changed the published source", err)
	}
	cleanup()
	entry := lib.Profiles[primaryID]
	entry.Spec.Revision, entry.Spec.Source = revision, string(next)
	lib.Profiles[primaryID] = entry
	newIndex, err := encodeIndex(lib)
	testutil.NoError(t, err)
	src := documentKey{primaryID, sourceDocument}
	tx := documentTransaction{PreviousIndex: Hash(index), NextIndex: Hash(newIndex)}
	testutil.NoError(t, r.prepareTransaction(&tx, []documentChange{{src, original, next}}))
	testutil.NoError(t, r.replaceDocument(src, original, next))
	// A later invocation recovers from interruption between source promotion
	// and the catalog commit.
	reopened, actual, err := (Repository{Root: r.Root}).Load()
	if err != nil || !bytes.Equal(index, actual) || reopened.Profiles[primaryID].Spec.Revision != Hash(original) {
		t.Fatal("interruption committed a candidate", err)
	}
	if got, err := r.ReadSource(primaryID, Hash(original)); err != nil || !bytes.Equal(got, original) {
		t.Fatal("interruption lost the last source", err)
	}
}

func TestFormatOnlyTransactionRecoversCommitOrRollsBackWithoutCatalogChange(t *testing.T) {
	for _, committed := range []bool{false, true} {
		r, _, index, _ := publishedRepository(t)
		key := documentKey{primaryID, rulesDocument}
		next := []byte("# preserve layout\nappend: []\n")
		tx := documentTransaction{PreviousIndex: Hash(index), NextIndex: Hash(index)}
		testutil.NoError(t, r.prepareTransaction(&tx, []documentChange{{key, nil, next}}))
		testutil.NoError(t, r.replaceDocument(key, nil, next))
		if committed {
			testutil.NoError(t, os.WriteFile(filepath.Join(r.pendingPath(), transactionCommit), []byte(transactionReceipt), 0600))
		}
		lib, got, err := r.Load()
		if err != nil || !bytes.Equal(index, got) || (lib.Profiles[primaryID].Spec.Rules == string(next)) != committed {
			t.Fatal("wrong format-only recovery decision", err)
		}
	}
}

func TestCorruptedSourceCannotBeReadOrSilentlyRepaired(t *testing.T) {
	r, lib, oldIndex, original := publishedRepository(t)
	revision := lib.Profiles[primaryID].Spec.Revision
	path := filepath.Join(r.Root, profilesDirectory, primaryID, "source.yaml")
	damaged := []byte("private-token: externally-modified\n")
	testutil.NoError(t, os.WriteFile(path, damaged, 0600))
	if _, err := r.ReadSource(primaryID, revision); err == nil || strings.Contains(err.Error(), "private-token") {
		t.Fatal("corrupted content was accepted or leaked", err)
	}
	entry := lib.Profiles[primaryID]
	entry.Spec.Source = string(original)
	lib.Profiles[primaryID] = entry
	if err := r.Save(lib, oldIndex); err == nil || strings.Contains(err.Error(), "private-token") {
		t.Fatal("publishing overwrote changed source or leaked it", err)
	}
	if actual, err := os.ReadFile(path); err != nil || !bytes.Equal(actual, damaged) {
		t.Fatal("damaged source was not preserved", err)
	}
	if _, actual, err := r.Load(); err != nil || !bytes.Equal(actual, oldIndex) {
		t.Fatal("source corruption rewrote the index", err)
	}
}

func TestRepositoryRejectsInvalidProfileMetadataBeforePublishing(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*Record)
	}{
		{"missing-source", func(record *Record) { record.Address = "" }},
		{"missing-core", func(record *Record) { record.Spec.Core = "" }},
		{"missing-revision", func(record *Record) { record.Spec.Revision = "" }},
		{"invalid-revision", func(record *Record) { record.Spec.Revision = "../private-token" }},
		{"oversized-overrides", func(record *Record) { record.Spec.Overrides = strings.Repeat("x", MaxDocumentSize+1) }},
		{"multiline-user-agent", func(record *Record) { record.UserAgent = "client\r\nprivate-token" }},
		{"local-user-agent", func(record *Record) { record.Address, record.UserAgent = "/profile.yaml", "client" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, lib, original, _ := publishedRepository(t)
			record := lib.Profiles[primaryID]
			tc.edit(&record)
			lib.Profiles[primaryID] = record
			if err := r.Save(lib, original); err == nil || strings.Contains(err.Error(), "private-token") {
				t.Fatal("invalid metadata was published or sensitive input leaked", err)
			}
			_, actual, err := r.Load()
			if err != nil || !bytes.Equal(actual, original) {
				t.Fatal("rejected metadata changed the committed index", err)
			}
		})
	}
}

func TestDeletingProfileRemovesOnlyItsManagedDirectory(t *testing.T) {
	r, lib, old, raw := publishedRepository(t)
	external := filepath.Join(t.TempDir(), "external.yaml")
	testutil.NoError(t, os.WriteFile(external, raw, 0600))
	entry := lib.Profiles[primaryID]
	entry.Address = external
	lib.Profiles[primaryID] = entry
	lib.Profiles[secondaryID] = savedFixture("Secondary", raw)
	lib.Global.Overrides = "ipv6: false\n"
	testutil.NoError(t, r.Save(lib, old))
	lib, old, err := r.Load()
	testutil.NoError(t, err)
	gone := filepath.Join(r.Root, profilesDirectory, primaryID)
	testutil.NoError(t, os.Symlink(external, filepath.Join(gone, "stray-link")))
	delete(lib.Profiles, primaryID)
	testutil.NoError(t, r.Save(lib, old))
	if _, err := os.Lstat(gone); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("deleted managed subscription directory remains", err)
	}
	if data, err := os.ReadFile(external); err != nil || !bytes.Equal(data, raw) {
		t.Fatal("external source changed or was removed", err)
	}
	lib, _, err = r.Load()
	if err != nil || len(lib.Profiles) != 1 || lib.Global.Overrides != "ipv6: false\n" {
		t.Fatal("global override or unrelated subscription was deleted", err)
	}
}

func TestUnrelatedUnsafeOptionalDocumentDoesNotBlockDeletion(t *testing.T) {
	r, lib, index, raw := publishedRepository(t)
	lib.Profiles[secondaryID] = savedFixture("Secondary", raw)
	testutil.NoError(t, r.Save(lib, index))
	path := filepath.Join(r.Root, profilesDirectory, primaryID, "rules.yaml")
	testutil.NoError(t, os.Symlink(filepath.Join(t.TempDir(), "private.yaml"), path))
	lib, index, err := r.Load()
	if err != nil || lib.DocumentError(primaryID) == nil || lib.DocumentError(secondaryID) != nil {
		t.Fatal("unsafe optional file was not isolated to its owner", err)
	}
	delete(lib.Profiles, secondaryID)
	if err := r.Save(lib, index); err != nil {
		t.Fatal("could not remove unaffected profile", err)
	}
	if _, err := os.Readlink(path); err != nil {
		t.Fatal("unsafe optional file was modified", err)
	}
}
