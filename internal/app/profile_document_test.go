package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func editProfileOverrides(t *testing.T, a *App, id string, edited []byte) error {
	t.Helper()
	if id != "" {
		id = testProfileID(t, a, id)
	}
	doc, err := a.GetProfileDocument(t.Context(), id, ProfileOverrides)
	testutil.NoError(t, err)
	return a.SaveProfileDocument(t.Context(), doc, edited)
}

func TestDocumentSourceEditingUsesOriginalOrPrivateRevision(t *testing.T) {
	for _, kind := range []string{"local", "remote"} {
		t.Run(kind, func(t *testing.T) {
			a, svc := installedApp(t)
			const source = "rules: ['MATCH,DIRECT']\n"
			const updated = "rules: ['MATCH,REJECT']\n"
			initial := []byte(source)
			path := filepath.Join(t.TempDir(), "source.yaml")
			write(t, path, initial)
			addr := path
			if kind == "remote" {
				server, _, _ := namingServer(t, namingResponse{body: source})
				a.HTTP = server.Client()
				addr = server.URL + "/private?token=secret"
			}
			testutil.NoError(t, createTestProfile(t.Context(), a, ProfileDraft{Name: "work", Address: addr}))
			if kind == "local" {
				initial = []byte("# latest disk contents\n" + source)
				write(t, path, initial)
			}
			doc, err := a.GetProfileDocument(t.Context(), testProfileID(t, a, "work"), ProfileConfiguration)
			if err != nil || !bytes.Equal(doc.Bytes, initial) || doc.Remote != (kind == "remote") || (doc.LocalPath == path) != (kind == "local") {
				t.Fatal("incorrect editor source", err)
			}
			_, index, _ := a.library().Load()
			testutil.NoError(t, a.SaveProfileDocument(t.Context(), doc, doc.Bytes))
			if _, next, _ := a.library().Load(); !bytes.Equal(index, next) {
				t.Fatal("unchanged exit published metadata")
			}
			if kind == "local" {
				if err := a.SaveProfileDocument(t.Context(), doc, []byte(updated)); err == nil {
					t.Fatal("edited bytes did not match original file")
				}
				write(t, path, []byte(updated))
			}
			testutil.NoError(t, a.SaveProfileDocument(t.Context(), doc, []byte(updated)))
			lib, _, err := a.library().Load()
			if err != nil || lib.Profiles[fixtureProfileID(lib, "work")].Spec.Revision != digest([]byte(updated)) || len(svc.actions) != 0 {
				t.Fatal("edit not saved independently", err)
			}
			if old, err := a.library().ReadSource(testProfileID(t, a, "work"), digest([]byte(source))); err == nil || old != nil {
				t.Fatal("managed current source unexpectedly retained the previous revision", err)
			}
			if kind == "remote" {
				testutil.NoError(t, a.Refresh(t.Context(), "work"))
				if got, e := a.GetProfileDocument(t.Context(), testProfileID(t, a, "work"), ProfileConfiguration); e != nil || string(got.Bytes) != source {
					t.Fatal("provider did not replace edited subscription", e)
				}
			}
		})
	}
}

func TestDocumentSaveRestoresRuntimeAndLibraryAndRetriesOriginalEdit(t *testing.T) {
	a, svc := installedApp(t)
	applyFixtureProfile(t, a, "work")
	svc.active = true
	doc, err := a.GetProfileDocument(t.Context(), testProfileID(t, a, "work"), ProfileOverrides)
	testutil.NoError(t, err)
	before, target, _ := a.load()
	_, index, _ := a.library().Load()
	puts := 0
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		resp := proxyTestResponse(r, `{"version":"v1.19.33"}`)
		if r.Method == http.MethodPut {
			puts++
			if puts == 1 {
				resp.StatusCode = 400
			} else {
				resp.StatusCode = 204
			}
		}
		return resp, nil
	})}
	raw := []byte("rules: ['DOMAIN,second.invalid,REJECT', 'MATCH,DIRECT']")
	if err := a.SaveProfileDocument(t.Context(), doc, raw); err == nil {
		t.Fatal("rejected reload reported success")
	}
	_, after, _ := a.library().Load()
	if m, old, err := a.load(); err != nil || old != target || m.SHA != before.SHA || !bytes.Equal(index, after) || puts != 2 || len(svc.actions) > 0 {
		t.Fatal("failed edit did not restore original recipe and library", err)
	}
	if err := a.SaveProfileDocument(t.Context(), doc, raw); err != nil || puts != 3 {
		t.Fatal("failed edit could not retry unchanged editor session", err)
	}
	if err := a.SaveProfileDocument(t.Context(), doc, []byte("log-level: warning")); err == nil {
		t.Fatal("stale editor overwrote later revision")
	}
	assertMissing(t, filepath.Join(a.Home, "profile-edit-pending.json"))
}

func TestWriteLocalProfileDocumentRollsBackAndCanRetry(t *testing.T) {
	a, svc := installedApp(t)
	path := filepath.Join(t.TempDir(), "office.yaml")
	original := []byte("rules: ['MATCH,DIRECT']\n")
	edited := []byte("rules: ['DOMAIN,office.example,REJECT', 'MATCH,DIRECT']\n")
	write(t, path, original)
	testutil.NoError(t, addTestSubscription(t.Context(), a, "work", path))
	base := filepath.Join(a.Home, "installation")
	earlier := filepath.Join(base, retentionTarget(t, a))
	testutil.NoError(t, a.Apply(t.Context(), "work"))
	doc, err := a.GetProfileDocument(t.Context(), testProfileID(t, a, "work"), ProfileConfiguration)
	testutil.NoError(t, err)
	_, oldTarget, _ := a.load()
	_, oldIndex, _ := a.library().Load()
	history := filepath.Join(base, generationHistoryFile)
	committed := read(t, history)
	unchanged := func(want []byte) {
		t.Helper()
		_, index, err := a.library().Load()
		if _, target, loadErr := a.load(); err != nil || loadErr != nil || target != oldTarget || !bytes.Equal(index, oldIndex) {
			t.Fatal("failed save changed the runtime or library", err, loadErr)
		}
		if !bytes.Equal(read(t, path), want) {
			t.Fatal("failed save changed the source")
		}
		if !bytes.Equal(read(t, history), committed) || existingDir(earlier) != nil {
			t.Fatal("failed save changed generation history")
		}
		assertMissing(t, filepath.Join(a.Home, profileSourceEditJournalName))
	}
	if err := a.WriteProfileDocument(t.Context(), doc, []byte("rules: [broken")); err == nil {
		t.Fatal("invalid source was accepted")
	}
	unchanged(original)
	concurrent := []byte("# other editor\n" + string(original))
	write(t, path, concurrent)
	customRulesDiagnostic(t, a.WriteProfileDocument(t.Context(), doc, edited), "diagnostic.profile.documentConflict")
	unchanged(concurrent)
	write(t, path, original)

	svc.active = true
	puts := 0
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		resp := proxyTestResponse(r, `{"version":"v1.19.33"}`)
		if r.Method == http.MethodPut {
			puts++
			resp.StatusCode = http.StatusNoContent
			if puts == 1 {
				resp.StatusCode = http.StatusBadRequest
			}
		}
		return resp, nil
	})}
	if err := a.WriteProfileDocument(t.Context(), doc, edited); err == nil || puts != 2 {
		t.Fatalf("failed reload = %v, PUTs = %d", err, puts)
	}
	unchanged(original)
	if err := a.WriteProfileDocument(t.Context(), doc, edited); err != nil || puts != 3 {
		t.Fatalf("retry = %v, PUTs = %d", err, puts)
	}
	next, _, err := a.load()
	if err != nil || next.Build.Recipe.Revision != digest(edited) || !bytes.Equal(read(t, path), edited) {
		t.Fatal("retry should publish the same source and runtime revision", err)
	}
	assertMissing(t, filepath.Join(a.Home, profileSourceEditJournalName))
	assertMissing(t, earlier)
	if !bytes.Equal(read(t, filepath.Join(base, oldTarget, generationRecipeSourceFile)), original) {
		t.Fatal("successful retry lost its predecessor")
	}
}

func TestInterruptedLocalProfileDocumentWriteRestoresOnlyItsOwnChanges(t *testing.T) {
	for _, laterEdit := range []bool{false, true} {
		a, _ := installedApp(t)
		path := filepath.Join(t.TempDir(), "office.yaml")
		original := []byte("rules: ['MATCH,DIRECT']\n")
		edited := []byte("rules: ['MATCH,REJECT']\n")
		write(t, path, original)
		testutil.NoError(t, addTestSubscription(t.Context(), a, "work", path))
		journal := profileSourceEdit{
			ID: testProfileID(t, a, "work"), Path: path, PreviousRevision: digest(original), Revision: digest(edited),
			Original: original, Mode: 0600,
		}
		raw, err := json.Marshal(journal)
		testutil.NoError(t, err)
		file := filepath.Join(a.Home, profileSourceEditJournalName)
		write(t, file, raw)
		want, disk := original, edited
		if laterEdit {
			disk = []byte("# unsaved by another editor\n" + string(edited))
			want = disk
		}
		write(t, path, disk)
		testutil.NoError(t, a.locked(t.Context(), func() error { return nil }))
		if !bytes.Equal(read(t, path), want) {
			t.Fatalf("unexpected source after recovery with later edit = %t", laterEdit)
		}
		assertMissing(t, file)
	}
}

func TestDocumentEffectiveEqualityDoesNotContactService(t *testing.T) {
	a, svc := installedApp(t)
	path := fixtureFile(t, "src.yaml", []byte("rules: ['MATCH,DIRECT']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "work", path))
	testutil.NoError(t, a.Apply(t.Context(), "work"))
	doc, err := a.GetProfileDocument(t.Context(), testProfileID(t, a, "work"), ProfileConfiguration)
	testutil.NoError(t, err)
	svc.verifyErr = errors.New("must not contact service")
	a.Validate = func(context.Context, string, string, string) error {
		t.Fatal("identical effective config launched engine")
		return nil
	}
	raw := append([]byte("mixed-port: 7899\n# different source\n"), doc.Bytes...)
	write(t, path, raw)
	testutil.NoError(t, a.SaveProfileDocument(t.Context(), doc, raw))
	if m, _, err := a.load(); err != nil || m.Build.Recipe.Revision != digest(raw) {
		t.Fatal("mixed-port-only change lost new pin", err)
	}
}

func TestLocalDocumentRejectsManagedAliasesAndHardLinks(t *testing.T) {
	a, _ := installedApp(t)
	path := fixtureFile(t, "source.yaml", []byte("rules: ['MATCH,DIRECT']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "work", path))
	snapshot := savedSourcePath(t, a, "work")
	links := t.TempDir()
	testutil.NoError(t, os.Symlink(filepath.Dir(snapshot), filepath.Join(links, "dir")))
	hard := filepath.Join(links, "hard.yaml")
	testutil.NoError(t, os.Link(snapshot, hard))
	for _, addr := range []string{snapshot, filepath.Join(links, "dir", filepath.Base(snapshot)), hard} {
		testutil.NoError(t, setTestProfileAddress(t.Context(), a, "work", addr))
		if _, err := a.GetProfileDocument(t.Context(), testProfileID(t, a, "work"), ProfileConfiguration); err == nil {
			t.Fatal("exposed managed input for in-place editing")
		}
	}
}

func TestLocalDocumentAllowsUserSubscriptionsInsideHome(t *testing.T) {
	a, _ := installedApp(t)
	dir := filepath.Join(a.Home, "subscriptions")
	testutil.NoError(t, os.MkdirAll(dir, 0700))
	path := filepath.Join(dir, "office.yaml")
	write(t, path, []byte("rules: ['MATCH,DIRECT']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "work", path))
	doc, err := a.GetProfileDocument(t.Context(), testProfileID(t, a, "work"), ProfileConfiguration)
	if err != nil || doc.LocalPath != path {
		t.Fatal("user source was not editable", err)
	}
	changed := []byte("rules: ['MATCH,REJECT']\n")
	write(t, path, changed)
	testutil.NoError(t, a.SaveProfileDocument(t.Context(), doc, changed))
	for _, name := range []string{".lock", "settings.json", "runtime-state.json", "stop-intent.json", profileEditJournalName} {
		reserved := filepath.Join(a.Home, name)
		if name != ".lock" {
			write(t, reserved, []byte("{}"))
		}
		if err := a.editableOriginal(reserved); err == nil {
			t.Fatalf("managed %s exposed for editing", name)
		}
	}
}

func TestProfileEditRecoveryRejectsRemovedBuiltinScope(t *testing.T) {
	a, _ := testApp(t)
	file := filepath.Join(a.Home, profileEditJournalName)
	raw := []byte(`{"Installation":"current","Applied":"default","Scope":"default","OldBuild":"before","NewBuild":"after"}`)
	write(t, file, raw)
	customRulesDiagnostic(t, a.recoverProfileEdit(), "diagnostic.profile.editRecovery")
	if !bytes.Equal(read(t, file), raw) {
		t.Fatal("unsupported journal was not preserved")
	}
}

func TestInterruptedProfileEditsReconcileIndexToConfirmedGeneration(t *testing.T) {
	for _, step := range []string{"before-index", "after-index", "confirmed", "external-change"} {
		t.Run(step, func(t *testing.T) {
			a, _ := installedApp(t)
			applyFixtureProfile(t, a, "work")
			m, target, _ := a.load()
			lib, old, _ := a.library().Load()
			id := fixtureProfileID(lib, "work")
			prev := lib.Profiles[id]
			next := prev
			next.Spec.Overrides = "log-level: debug"
			lib.Profiles[fixtureProfileID(lib, "work")] = next
			built, err := a.buildProfile(t.Context(), lib, id, m, false)
			testutil.NoError(t, err)
			cfg, record := built.config, built.recipe
			p := profileEditJournal{
				Installation: m.ID, Applied: id, Scope: id,
				OldBuild: m.Build.fingerprint(), NewBuild: record.fingerprint(),
				Previous: profileEditState{Record: prev}, NewState: editState(lib, id).fingerprint(),
			}
			raw, _ := json.Marshal(p)
			file := filepath.Join(a.Home, "profile-edit-pending.json")
			write(t, file, raw)
			if step != "before-index" {
				if step == "external-change" {
					next.Description = "independent edit"
					lib.Profiles[fixtureProfileID(lib, "work")] = next
				}
				testutil.NoError(t, a.library().Save(lib, old))
			}
			if step == "confirmed" {
				m.Build = &record
				testutil.NoError(t, a.publishProfileRefresh(t.Context(), target, m, cfg))
			}
			if err := a.locked(t.Context(), func() error { return nil }); (err != nil) != (step == "external-change") {
				t.Fatal(step, err)
			}
			current, _, err := a.library().Load()
			testutil.NoError(t, err)
			want := prev
			if step == "confirmed" || step == "external-change" {
				want = next
			}
			if current.Profiles[fixtureProfileID(current, "work")] != want {
				t.Fatal("unexpected record after recovery")
			}
			if step != "external-change" {
				assertMissing(t, file)
			}
		})
	}
}

func TestEditorRejectsInvalidAndOversizedEditsWithoutPublishing(t *testing.T) {
	a, _ := installedApp(t)
	addFixtureProfile(t, a, "work")
	for _, kind := range []ProfileDocumentKind{ProfileConfiguration, ProfileOverrides} {
		doc, err := a.GetProfileDocument(t.Context(), testProfileID(t, a, "work"), kind)
		testutil.NoError(t, err)
		_, old, _ := a.library().Load()
		for _, edited := range [][]byte{[]byte("yaml: [invalid"), bytes.Repeat([]byte("x"), profile.MaxDocumentSize+1)} {
			if err := a.SaveProfileDocument(t.Context(), doc, edited); err == nil {
				t.Fatal("invalid edit accepted", kind)
			}
			_, after, _ := a.library().Load()
			if !bytes.Equal(old, after) {
				t.Fatal("invalid edit published to library")
			}
		}
	}
}

func TestDocumentBindsSavedRecipeAndChecksSelectionAtSave(t *testing.T) {
	a, svc := installedApp(t)
	addFixtureProfile(t, a, "first")
	addFixtureProfile(t, a, "second")
	testutil.NoError(t, a.Apply(t.Context(), "first"))
	doc, err := a.GetProfileDocument(t.Context(), testProfileID(t, a, "first"), ProfileOverrides)
	testutil.NoError(t, err)
	testutil.NoError(t, a.Apply(t.Context(), "second"))
	reloads := observeActiveRefresh(t, a, svc, nil)
	before, target, _ := a.load()
	raw := []byte("log-level: debug")
	testutil.NoError(t, a.SaveProfileDocument(t.Context(), doc, raw))
	if after, current, err := a.load(); err != nil || target != current || after.Applied != before.Applied || *reloads != 0 || len(svc.actions) > 0 {
		t.Fatal("saving noncurrent item disturbed active service", err)
	}
	got, err := a.GetProfileDocument(t.Context(), testProfileID(t, a, "first"), ProfileOverrides)
	if err != nil || !bytes.Equal(got.Bytes, raw) {
		t.Fatal("noncurrent item not saved", err)
	}
	if err := a.SaveProfileDocument(t.Context(), doc, []byte("log-level: error")); err == nil {
		t.Fatal("stale document replaced saved overrides")
	}
}

func TestProfileEditRejectsUnreadableUndoRecordBeforePublishing(t *testing.T) {
	a, _ := installedApp(t)
	applyFixtureProfile(t, a, "work")
	// A legal old index can be just under the store limit while a journal
	// wrapping that record with three fingerprints exceeds it.
	lib, old, err := a.library().Load()
	testutil.NoError(t, err)
	previous := lib.Profiles[fixtureProfileID(lib, "work")]
	previous.Address = "https://example.invalid/"
	lib.Profiles[fixtureProfileID(lib, "work")] = previous
	raw, err := json.MarshalIndent(lib, "", "  ")
	testutil.NoError(t, err)
	previous.Address += strings.Repeat("x", (16<<20)-len(raw))
	lib.Profiles[fixtureProfileID(lib, "work")] = previous
	testutil.NoError(t, a.library().Save(lib, old))
	lib, old, err = a.library().Load()
	testutil.NoError(t, err)
	next := previous
	next.Address = "https://example.invalid/new"
	next.Spec.Overrides = "log-level: debug"
	lib.Profiles[fixtureProfileID(lib, "work")] = next
	_, before, err := a.load()
	testutil.NoError(t, err)
	err = a.saveProfileEdit(t.Context(), lib, old, testProfileID(t, a, "work"), previous, nil)
	customRulesDiagnostic(t, err, "diagnostic.store.fileSize")
	assertMissing(t, filepath.Join(a.Home, profileEditJournalName))
	if _, current, err := a.load(); err != nil || current != before {
		t.Fatal("rejected edit changed runtime", err)
	}
	if lib, _, err := a.library().Load(); err != nil || lib.Profiles[fixtureProfileID(lib, "work")] != previous {
		t.Fatal("rejected edit changed library", err)
	}
}

func TestLocalProfileSourceCannotOverwriteSeparateSettings(t *testing.T) {
	a, _ := testApp(t)
	a.SettingsDir = filepath.Join(a.Home, "xdg-config", "lazyclash")
	testutil.NoError(t, os.MkdirAll(a.SettingsDir, 0700))
	testutil.NoError(t, a.SaveThemePreference(t.Context(), "light"))
	alias := filepath.Join(t.TempDir(), "source-directory")
	testutil.NoError(t, os.Symlink(a.SettingsDir, alias))
	for _, dir := range []string{a.SettingsDir, alias} {
		for _, name := range []string{"settings.json", "settings.lock"} {
			if err := a.editableOriginal(filepath.Join(dir, name)); err == nil {
				t.Errorf("editable managed file %s/%s", dir, name)
			}
		}
	}
	source := fixtureFile(t, "settings.json", []byte("rules: [MATCH,DIRECT]"))
	if err := a.editableOriginal(source); err != nil {
		t.Fatal("independent source with same name blocked", err)
	}
}

func TestInlineOverrideSaveKeepsDisabledAndClearingRemovesOnlyLocalYAML(t *testing.T) {
	a, _, sourcePath := customRulesApp(t, false)
	ctx := t.Context()
	id := testProfileID(t, a, "saved")
	original := bytes.Clone(read(t, sourcePath))
	const global = "log-level: warning\n"
	const local = "log-level: debug\n"
	for _, fixture := range []struct{ scope, raw string }{{"", global}, {"saved", local}} {
		testutil.NoError(t, editProfileOverrides(t, a, fixture.scope, []byte(fixture.raw)))
	}
	testutil.NoError(t, saveTestPrependRules(t, a, "saved", "DOMAIN,original-layer.invalid,DIRECT"))
	testutil.NoError(t, a.SetProfileOverrideEnabled(ctx, id, false))
	before, err := a.GetProfileCustomization(ctx, id)
	testutil.NoError(t, err)
	doc, err := a.GetProfileDocument(ctx, id, ProfileOverrides)
	if err != nil || doc.OverrideEnabled || string(doc.Bytes) != local {
		t.Fatal("fixture should have an existing disabled local override", err)
	}
	if err := a.WriteProfileDocument(ctx, doc, []byte("log-level: [")); err == nil {
		t.Fatal("an invalid draft was accepted")
	}
	unchanged, err := a.GetProfileDocument(ctx, id, ProfileOverrides)
	if err != nil || unchanged.OverrideEnabled || !bytes.Equal(unchanged.Bytes, doc.Bytes) {
		t.Fatal("a failed draft changed the old override's contents or enabled state", err)
	}
	const edited = "log-level: error\n"
	testutil.NoError(t, a.WriteProfileDocument(ctx, doc, []byte(edited)))
	saved, err := a.GetProfileDocument(ctx, id, ProfileOverrides)
	if err != nil || saved.OverrideEnabled || string(saved.Bytes) != edited {
		t.Fatal("saving nonempty content should keep a previously disabled override disabled", err)
	}
	testutil.NoError(t, a.WriteProfileDocument(ctx, saved, []byte(" \n\t ")))
	after, err := a.GetProfileCustomization(ctx, id)
	if err != nil || after.BuildError != nil || after.HasProfileOverride || len(after.ProfileOverride) != 0 {
		t.Fatal("saving blank text did not remove the local YAML override", err, after.BuildError)
	}
	if !after.GlobalOverrideEnabled || string(after.GlobalOverride) != global ||
		before.Documents.Rules == "" || before.Documents.Rules != after.Documents.Rules ||
		before.Documents.Proxies != after.Documents.Proxies || before.Documents.Groups != after.Documents.Groups ||
		!bytes.Equal(before.Source, after.Source) || !bytes.Equal(original, read(t, sourcePath)) {
		t.Fatal("clearing a local override changed the source or another layer")
	}
}
