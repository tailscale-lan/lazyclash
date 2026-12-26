package overrides

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"errors"
	"testing"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/profile"
)

// Deliberately implements only the three operations consumed by the session.
type overrideStoreFixture struct{}

func (overrideStoreFixture) GetProfileCustomization(ctx context.Context, id string) (app.ProfileCustomization, error) {
	return app.ProfileCustomization{ProfileID: id, Token: "loaded"}, ctx.Err()
}

func (overrideStoreFixture) PreviewProfileCustomization(ctx context.Context, draft app.ProfileCustomization) (app.ProfileCustomization, error) {
	draft.Documents.Rules = draft.YAMLText
	return draft, ctx.Err()
}

func (overrideStoreFixture) SaveProfileCustomization(ctx context.Context, draft app.ProfileCustomization) (app.ProfileCustomization, error) {
	draft.Token = "saved"
	return draft, ctx.Err()
}

func TestOverrideSessionAdoptsOnlySuccessfulResults(t *testing.T) {
	ctx := t.Context()
	initial, err := Session{store: overrideStoreFixture{}}.Load(ctx, "office")
	if err != nil || initial.Draft.ProfileID != "office" || initial.canSave(false) {
		t.Fatalf("opening a clean subscription: %v", err)
	}
	const authored = "# note\nprepend: ['DOMAIN,example.invalid,DIRECT']\n"
	candidate, err := initial.yamlSubmission("rules", authored, false)
	testutil.NoError(t, err)
	preview, err := initial.Preview(ctx, candidate)
	if err != nil || !preview.canSave(false) || !preview.changedSince(&initial) || preview.Saved != initial.Saved {
		t.Fatalf("preview must change the draft only: %v", err)
	}
	if initial.Dirty || len(initial.Draft.Edits.Rules.Prepend) != 0 || initial.Draft.Documents.Rules != "" {
		t.Fatal("preparing a result mutated the previous session")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	failed, err := preview.Save(cancelled, preview.Draft)
	if !errors.Is(err, context.Canceled) || !failed.Dirty || failed.changedSince(&preview) || failed.Draft.Token != "loaded" || failed.Saved != initial.Saved {
		t.Fatal("cancelled save modified the pending draft or saved baseline")
	}
	saved, err := preview.Save(ctx, preview.Draft)
	if err != nil || saved.Dirty || saved.Draft.Token != "saved" || saved.Saved.yaml("rules") != authored || saved.Saved.Counts[0].Added != 1 {
		t.Fatalf("save did not adopt the new token, YAML and counts together: %v", err)
	}
	if !preview.Dirty || preview.Saved.yaml("rules") != "" {
		t.Fatal("save changed the in-flight preview")
	}
}

func TestWorkspaceCountsAuthoredOperationsBeforeMatching(t *testing.T) {
	const base = "rules: ['DOMAIN,repeated.invalid,DIRECT', 'DOMAIN,repeated.invalid,DIRECT', 'DOMAIN,repeated.invalid,DIRECT', 'MATCH,DIRECT']\n"
	docs := profile.Customization{
		Rules:   "# note\nappend: ['DOMAIN,append.invalid,DIRECT']\nprepend: ['DOMAIN,prepend.invalid,DIRECT']\nremove: ['DOMAIN,repeated.invalid,DIRECT','DOMAIN,missing.invalid,DIRECT']\n",
		Proxies: "prepend: [{name: A, type: direct}]\nremove: [absent]\n",
		Groups:  "append: [{name: G, type: select, proxies: [A, DIRECT]}]\n",
	}
	want := [3]Count{{Added: 2, Removed: 2}, {Added: 1, Removed: 1}, {Added: 1}}
	if got := overrideCounts(docs); got != want {
		t.Fatalf("counts = %+v, want %+v", got, want)
	}
	// The authored removed count is still two, independent of three matches
	// in the source and the unmatched removal of missing.invalid.
	rules, err := mihomo.DecodeRuleEditorYAML([]byte(docs.Rules))
	testutil.NoError(t, err)
	_, view, err := mihomo.BuildWithReport(mihomo.BuildOptions{Base: []byte(base), Edits: mihomo.ConfigEdits{Rules: rules}, Secret: "fixture"})
	testutil.NoError(t, err)
	matches := 0
	for _, row := range view.RuleEditorRows {
		if row.Removed {
			matches++
		}
	}
	if matches != 3 || want[0].Removed == matches {
		t.Fatalf("fixture must separate saved declarations from matched removals, got %d matches", matches)
	}

	unreadable := overrideCounts(profile.Customization{
		Rules: "remove: [unterminated", Proxies: "# comment only\n", Groups: "remove: [12]\n",
	})
	if !unreadable[0].Unavailable || unreadable[1] != (Count{}) || !unreadable[2].Unavailable {
		t.Fatalf("malformed files and genuine zero counts were confused: %+v", unreadable)
	}
}
