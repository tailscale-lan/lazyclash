package profile

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func refreshRepository(t *testing.T) Repository {
	t.Helper()
	r, lib, raw, source := publishedRepository(t)
	lib.Global.Overrides = "# global\n"
	first := lib.Profiles[primaryID]
	first.Spec.Overrides, first.Spec.Rules, first.Spec.Proxies, first.Spec.Groups = "# override\n", "# rules\n", "# proxies\n", "# groups\n"
	lib.Profiles[primaryID] = first
	second := savedFixture("Other", source)
	second.UpdatedAt = second.UpdatedAt.In(time.FixedZone("provider", 5*3600+15*60))
	second.Spec.Rules = "# independent\n"
	second.Spec.OverridesDisabled = true
	lib.Profiles[secondaryID] = second
	lib.ProfileOrder = []string{secondaryID, primaryID}
	testutil.NoError(t, r.Save(lib, raw))
	return r
}

func refreshProposal(t *testing.T, r Repository) (Library, []byte) {
	t.Helper()
	lib, raw, err := r.LoadForRefresh(primaryID)
	testutil.NoError(t, err)
	record := lib.Profiles[primaryID]
	record.Spec.Source = "rules: ['MATCH,REJECT']\n"
	record.Spec.Revision = Hash([]byte(record.Spec.Source))
	record.UpdatedAt = record.UpdatedAt.Add(time.Hour)
	lib.Profiles[primaryID] = record
	return lib, raw
}

func TestRefreshReadsOnlyTargetDocumentsAndPreservesOtherProfiles(t *testing.T) {
	r := refreshRepository(t)
	original, _, err := r.Load()
	testutil.NoError(t, err)
	empty := filepath.Join(r.Root, profilesDirectory, secondaryID, "groups.yaml")
	testutil.NoError(t, os.WriteFile(empty, nil, 0600))
	index, err := r.LoadIndex()
	if err != nil || len(index.lib.observed) != 0 || !slices.Equal(index.OrderedProfileIDs(), original.ProfileOrder) {
		t.Fatal("index must include the saved order without loading documents", err)
	}
	id, err := index.ResolveID(" PRIMARY ")
	if err != nil || id != primaryID {
		t.Fatal("index resolution changed", err)
	}
	if record, ok := index.PrepareDownload(id); !ok || record.Spec.Rules != "" || record.Spec.Revision != original.Profiles[id].Spec.Revision {
		t.Fatal("unexpected document or missing source metadata")
	}
	lib, raw := refreshProposal(t, r)
	if len(lib.observed) != 5 || lib.DocumentError("") != nil || lib.DocumentError(id) != nil ||
		lib.DocumentError(secondaryID) == nil || lib.Profiles[secondaryID].Spec.Rules != "" {
		t.Fatal("refresh must observe only the global override and the four target documents")
	}
	if lib.Global != original.Global || lib.Profiles[id].Spec.Customization != original.Profiles[id].Spec.Customization {
		t.Fatal("refresh omitted validation inputs")
	}
	lib.SetName(id, NameCandidate{Name: "Other", Source: NameProvider})
	if lib.Profiles[id].Name == "Other" {
		t.Fatal("refresh did not disambiguate names across the entire index")
	}
	testutil.NoError(t, r.Save(lib, raw))
	next, _, err := r.Load()
	if err != nil || !reflect.DeepEqual(next.Profiles[secondaryID], original.Profiles[secondaryID]) || !slices.Equal(next.ProfileOrder, original.ProfileOrder) {
		t.Fatal("refresh changed an unrelated profile or the saved order", err)
	}
	if source, err := r.ReadSource(id, next.Profiles[id].Spec.Revision); err != nil || string(source) != lib.Profiles[id].Spec.Source {
		t.Fatal("refresh did not commit the target source", err)
	}
	if info, err := os.Lstat(empty); err != nil || info.Size() != 0 {
		t.Fatal("unobserved empty document changed", err)
	}
}

func TestRefreshSaveRefusesChangesOutsideSourceAndMetadata(t *testing.T) {
	r := refreshRepository(t)
	for _, tc := range []struct {
		name string
		edit func(*Library)
	}{
		{"remove target", func(lib *Library) { delete(lib.Profiles, primaryID) }},
		{"remove other", func(lib *Library) { delete(lib.Profiles, secondaryID); lib.ProfileOrder = nil }},
		{"add", func(lib *Library) {
			lib.Profiles["0123456789abcdef"] = savedFixture("New", []byte("new\n"))
			lib.ProfileOrder = nil
		}},
		{"rename other", func(lib *Library) { lib.SetName(secondaryID, NameCandidate{"Renamed", NameCustom}) }},
		{"reorder", func(lib *Library) { slices.Reverse(lib.ProfileOrder) }},
		{"change global switch", func(lib *Library) { lib.Global.OverridesDisabled = true }},
		{"edit global document", func(lib *Library) { lib.Global.Overrides = "" }},
		{"change target switch", func(lib *Library) {
			record := lib.Profiles[primaryID]
			record.Spec.OverridesDisabled = true
			lib.Profiles[primaryID] = record
		}},
		{"remove target document", func(lib *Library) {
			record := lib.Profiles[primaryID]
			record.Spec.Proxies = ""
			lib.Profiles[primaryID] = record
		}},
		{"write unrelated document", func(lib *Library) {
			record := lib.Profiles[secondaryID]
			record.Spec.Rules = "# changed\n"
			lib.Profiles[secondaryID] = record
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lib, raw := refreshProposal(t, r)
			tc.edit(&lib)
			if err := r.Save(lib, raw); err == nil {
				t.Fatal("out-of-scope mutation accepted")
			}
			next, index, err := r.Load()
			if err != nil || !bytes.Equal(raw, index) || next.Profiles[secondaryID].Spec.Rules != "# independent\n" {
				t.Fatal("failed refresh changed saved data", err)
			}
			if _, err := r.ReadSource(primaryID, next.Profiles[primaryID].Spec.Revision); err != nil {
				t.Fatal(err)
			}
		})
	}
	if _, _, err := r.LoadForRefresh(""); err == nil {
		t.Fatal("empty target opened an unrestricted library")
	}
}

func TestRefreshSaveRechecksIndexAndSource(t *testing.T) {
	for _, changed := range []string{"index", "source"} {
		t.Run(changed, func(t *testing.T) {
			r := refreshRepository(t)
			lib, raw := refreshProposal(t, r)
			path := filepath.Join(r.Root, IndexFile)
			if changed == "source" {
				path = filepath.Join(r.Root, profilesDirectory, primaryID, "source.yaml")
			}
			edited := []byte("# preserve my edits\n")
			testutil.NoError(t, os.WriteFile(path, edited, 0600))
			if err := r.Save(lib, raw); err == nil {
				t.Fatal("refresh overwrote concurrent changes")
			}
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, edited) {
				t.Fatal("concurrent changes not preserved", err)
			}
		})
	}
}

func TestRefreshRecoversDocumentsAndOnlyRequestedCandidates(t *testing.T) {
	r := refreshRepository(t)
	for _, id := range []string{primaryID, secondaryID} {
		_, sidecar, err := r.candidatePaths(id)
		testutil.NoError(t, err)
		writeCrashReceipt(t, sidecar, sourceReceipt{
			Version: sourceCandidateVersion, Process: strings.Repeat("0", 32), Token: strings.Repeat("1", 32),
			Revision: Hash([]byte("content")), Size: len("content"),
		})
	}
	raw, err := r.readIndex()
	testutil.NoError(t, err)
	key := documentKey{primaryID, rulesDocument}
	before, after := []byte("# rules\n"), []byte("# interrupted\n")
	tx := documentTransaction{PreviousIndex: Hash(raw), NextIndex: Hash(raw)}
	testutil.NoError(t, r.prepareTransaction(&tx, []documentChange{{key, before, after}}))
	testutil.NoError(t, r.replaceDocument(key, before, after))
	index, err := r.LoadIndex()
	testutil.NoError(t, err)
	if got, err := r.readDocument(key); err != nil || !bytes.Equal(before, got) {
		t.Fatal("index opened before the interrupted transaction was recovered", err)
	}
	if _, ok := index.PrepareDownload(primaryID); !ok {
		t.Fatal("missing download target")
	}
	_, first, _ := r.candidatePaths(primaryID)
	_, second, _ := r.candidatePaths(secondaryID)
	assertCandidateAbsent(t, first)
	if _, err := os.Lstat(second); err != nil {
		t.Fatal("recovered an unrelated candidate", err)
	}
	if _, _, err := r.LoadForRefresh(secondaryID); err != nil {
		t.Fatal(err)
	}
	assertCandidateAbsent(t, second)
}
