package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestScopedProfileYAMLSavePreservesDraftBytesWithoutReapplyingRecipe(t *testing.T) {
	a, svc := installedApp(t)
	const source = "rules: ['MATCH,DIRECT']\n"
	external := filepath.Join(t.TempDir(), "source.yaml")
	write(t, external, []byte(source))
	saved, err := a.SaveProfile(t.Context(), ProfileDraft{Name: "storage-fixture", Address: external})
	testutil.NoError(t, err)
	id := saved.ID
	if !regexp.MustCompile(`^[a-f0-9]{16}$`).MatchString(id) {
		t.Fatalf("expected an opaque 16-hex identifier, got %q", id)
	}
	dir := filepath.Join(a.Home, "profiles", id)
	readPath := func(relative, exact string) {
		t.Helper()
		if got := string(read(t, filepath.Join(dir, relative))); got != exact {
			t.Fatalf("%s bytes = %q, want %q", relative, got, exact)
		}
	}
	readPath("source.yaml", source)
	if _, err := os.Stat(filepath.Join(a.Home, "configuration", "snapshots")); !os.IsNotExist(err) {
		t.Fatalf("unexpected permanent download snapshot: %v", err)
	}
	for _, name := range []string{"rules.yaml", "proxies.yaml", "groups.yaml", "overrides/default.yaml"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("unexpected empty document %s: %v", name, err)
		}
	}
	testutil.NoError(t, a.Apply(t.Context(), id))
	get := func() ProfileCustomization {
		t.Helper()
		d, err := a.GetProfileCustomization(t.Context(), id)
		testutil.NoError(t, err)
		return d
	}
	save := func(d ProfileCustomization, kind, raw string) ProfileCustomization {
		t.Helper()
		d.YAMLKind, d.YAMLText = kind, raw
		result, err := a.SaveProfileCustomization(t.Context(), d)
		testutil.NoError(t, err)
		return result
	}

	const initialRule = "append:\n    - 'DOMAIN,fixture.invalid,DIRECT'\n"
	const authoredRule = "# kept exactly\nappend: ['DOMAIN,fixture.invalid,DIRECT']\n"
	initial := save(get(), "rules", initialRule)
	readPath("rules.yaml", initialRule)
	_, oldGeneration, err := a.load()
	testutil.NoError(t, err)
	beforeIndex := read(t, filepath.Join(a.Home, profile.IndexFile))
	beforeConfig := read(t, filepath.Join(a.Home, "installation", "current", "config.yaml"))

	// The active service must not be contacted or republished for comments,
	// indentation, style changes, or flow vs block notation alone.
	svc.active = true
	calls := 0
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return proxyTestResponse(r, `{"version":"v1.19.33"}`), nil
	})}
	result := save(initial, "rules", authoredRule)
	if result.Reloaded || calls != 0 || result.Pending || result.Documents.Rules != authoredRule || get().Documents.Rules != authoredRule {
		t.Fatalf("format-only save changed runtime or did not reopen exact text: reload %v, calls %d, pending %v", result.Reloaded, calls, result.Pending)
	}
	readPath("rules.yaml", authoredRule)
	_, currentGeneration, err := a.load()
	if err != nil || currentGeneration != oldGeneration ||
		!bytes.Equal(beforeConfig, read(t, filepath.Join(a.Home, "installation", "current", "config.yaml"))) {
		t.Fatalf("format-only save republished runtime configuration: %v", err)
	}
	afterIndex := read(t, filepath.Join(a.Home, profile.IndexFile))
	if !bytes.Equal(beforeIndex, afterIndex) || bytes.Contains(afterIndex, []byte("fixture.invalid")) || bytes.Contains(afterIndex, []byte("kept exactly")) {
		t.Fatal("format-only save changed the metadata index or put YAML into it")
	}
	initial.YAMLKind, initial.YAMLText = "rules", "# older stale editor\n"
	_, err = a.SaveProfileCustomization(t.Context(), initial)
	customRulesDiagnostic(t, err, "diagnostic.profile.customizationConflict")
	readPath("rules.yaml", authoredRule)
	svc.active = false
	const proxy = "prepend: [{name: Fixture, type: direct}] # node comment\n"
	const group = "append: [{name: Test Group, type: select, proxies: [Fixture]}]\n"
	d := save(get(), "proxies", proxy)
	save(d, "groups", group)
	readPath("rules.yaml", authoredRule)
	readPath("proxies.yaml", proxy)
	readPath("groups.yaml", group)

	// Even a text-only empty recipe kept as a comment can be staged through
	// the form and saved as-is, then explicitly cleared to remove the file.
	current := get()
	current.YAMLKind, current.YAMLText = "rules", "# explanation only\n"
	staged, err := a.PreviewProfileCustomization(t.Context(), current)
	if err != nil || staged.Documents.Rules != current.YAMLText || staged.YAMLKind != "" {
		t.Fatalf("preview did not stage exact comment-only YAML: %v", err)
	}
	if _, err := a.SaveProfileCustomization(t.Context(), staged); err != nil {
		t.Fatal(err)
	}
	readPath("rules.yaml", "# explanation only\n")
	save(get(), "rules", "")
	if _, err := os.Stat(filepath.Join(dir, "rules.yaml")); !os.IsNotExist(err) {
		t.Fatal("cleared rules.yaml still exists")
	}
	readPath("proxies.yaml", proxy)
	readPath("groups.yaml", group)
	readPath("source.yaml", source)
	if strings.Contains(string(read(t, filepath.Join(a.Home, profile.IndexFile))), "# node comment") {
		t.Fatal("another scope's YAML escaped into the metadata index")
	}
}

func TestRawProfileOverrideFormattingPreservesExactTextWithoutControllerReload(t *testing.T) {
	a, svc := installedApp(t)
	source := fixtureFile(t, "source.yaml", []byte("rules: ['MATCH,DIRECT']\n"))
	saved, err := a.SaveProfile(t.Context(), ProfileDraft{Name: "override-fixture", Address: source})
	testutil.NoError(t, err)
	testutil.NoError(t, a.Apply(t.Context(), saved.ID))
	calls := 0
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return proxyTestResponse(r, `{"version":"v1.19.33"}`), nil
	})}
	for _, tc := range []struct{ id, dir string }{{"", "global"}, {saved.ID, saved.ID}} {
		writeOverride := func(raw string) {
			t.Helper()
			doc, err := a.GetProfileDocument(t.Context(), tc.id, ProfileOverrides)
			testutil.NoError(t, err)
			testutil.NoError(t, a.WriteProfileDocument(t.Context(), doc, []byte(raw)))
		}
		svc.active = false
		writeOverride("log-level: warning\n")
		svc.active = true
		before := read(t, filepath.Join(a.Home, "installation", "current", "config.yaml"))
		const formatted = "# formatting only\r\nlog-level: 'warning'\r\n"
		writeOverride(formatted)
		if calls != 0 || !bytes.Equal(before, read(t, filepath.Join(a.Home, "installation", "current", "config.yaml"))) {
			t.Fatalf("a format-only override contacted the controller or changed the deployed content: requests=%d", calls)
		}
		doc, err := a.GetProfileDocument(t.Context(), tc.id, ProfileOverrides)
		recorded := read(t, filepath.Join(a.Home, "profiles", tc.dir, "overrides", "default.yaml"))
		if err != nil || string(doc.Bytes) != formatted || string(recorded) != formatted {
			t.Fatalf("override text changed on disk or reopen: %v", err)
		}
	}
}

func TestProfileEditJournalKeepsNonUTF8UndoBytes(t *testing.T) {
	utf16YAML := []byte{0xff, 0xfe, '#', 0, '\n', 0}
	raw := profileEditJournal{PreviousSource: utf16YAML}
	raw.Previous.Record.Spec.Overrides = string(utf16YAML)
	raw.Previous.Record.Spec.Rules = string(utf16YAML)
	raw.Previous.Global.Overrides = string(utf16YAML)
	encoded, err := json.Marshal(raw)
	testutil.NoError(t, err)
	var recovered profileEditJournal
	testutil.NoError(t, json.Unmarshal(encoded, &recovered))
	if !bytes.Equal(recovered.PreviousSource, utf16YAML) ||
		recovered.Previous.Record.Spec.Overrides != string(utf16YAML) ||
		recovered.Previous.Record.Spec.Rules != string(utf16YAML) ||
		recovered.Previous.Global.Overrides != string(utf16YAML) ||
		recovered.Previous.fingerprint() != raw.Previous.fingerprint() {
		t.Fatal("the rollback receipt lost original document bytes")
	}
}
