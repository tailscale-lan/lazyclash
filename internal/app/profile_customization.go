package app

import (
	"context"
	"encoding/json"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/profile"
)

// ProfileCustomization is a private editor snapshot. The three scoped
// documents, drafts and preview bytes may contain credentials.
type ProfileCustomization struct {
	ProfileID              string
	ProfileName            string
	Token                  string                `json:"-"`
	Edits                  mihomo.ConfigEdits    `json:"-"`
	Documents              profile.Customization `json:"-"`
	YAMLKind               string                `json:"-"`
	YAMLText               string                `json:"-"`
	documentEdits          uint8
	localDiffRecipe        *profileLocalDiffRecipe
	View                   mihomo.ConfigEditView `json:"-"`
	Source                 []byte                `json:"-"`
	Effective              []byte                `json:"-"`
	GlobalOverride         []byte                `json:"-"`
	ProfileOverride        []byte                `json:"-"`
	BuildError             error                 `json:"-"`
	GlobalOverrideEnabled  bool
	ProfileOverrideEnabled bool
	HasGlobalOverride      bool
	HasProfileOverride     bool
	Applied                bool
	Pending                bool
	Validated              bool
	Reloaded               bool `json:"-"` // Only set on a Save that commits a confirmed hot reload.
}

// GetProfileCustomization uses the current library snapshot, including edits
// saved for profiles that are inactive. An empty ID selects the active subscription.
func (a *App) GetProfileCustomization(ctx context.Context, id string) (ProfileCustomization, error) {
	var out ProfileCustomization
	err := a.locked(ctx, func() error {
		lib, m, err := a.profileLibrary()
		if err != nil {
			return err
		}
		if id == "" {
			id = m.Applied
		}
		out, err = a.customizationDraft(lib, id, m)
		if err != nil {
			return err
		}
		return ctx.Err()
	})
	return out, err
}

// profileLocalDiffRecipe is captured alongside the final preview, under the
// same lock. A later refresh or settings change cannot mutate this snapshot.
type profileLocalDiffRecipe struct {
	record   buildRecord
	settings manifest
}

// BuildProfileLocalBaseline compiles the captured source, global overrides and
// app settings without the subscription's YAML and incremental edits. It never
// loads a newer source, validates using the live core, or writes a generation.
func (a *App) BuildProfileLocalBaseline(ctx context.Context, draft ProfileCustomization) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if draft.BuildError != nil {
		return nil, draft.BuildError
	}
	input := draft.localDiffRecipe
	if input == nil {
		// Without effective subscription-local layers the two recipes are equal.
		return draft.Effective, nil
	}
	raw, err := a.buildRecipe(input.record, input.settings)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return raw, err
}

// PreviewProfileCustomization builds the edited draft from the same source and
// YAML layers as Save. It leaves the library, generation and core untouched.
func (a *App) PreviewProfileCustomization(ctx context.Context, draft ProfileCustomization) (ProfileCustomization, error) {
	return a.reviewProfileCustomization(ctx, draft, false)
}

func (a *App) SaveProfileCustomization(ctx context.Context, draft ProfileCustomization) (ProfileCustomization, error) {
	return a.reviewProfileCustomization(ctx, draft, true)
}

func (a *App) reviewProfileCustomization(ctx context.Context, draft ProfileCustomization, save bool) (ProfileCustomization, error) {
	var out ProfileCustomization
	err := a.locked(ctx, func() error {
		lib, old, err := a.library().Load()
		if err != nil {
			return err
		}
		id := draft.ProfileID
		entry, ok := lib.Profiles[id]
		if !ok {
			return diag.New("diagnostic.profile.missing", "profile does not exist")
		}
		record, _, err := a.recipeRecord(lib, id)
		if err != nil {
			return err
		}
		m, target, err := a.buildTarget()
		if err != nil {
			return err
		}
		if draft.Token == "" || draft.Token != customizationToken(record, m, entry.Spec.Customization) {
			return diag.New("diagnostic.profile.customizationConflict", "profile configuration changed while editing. Reopen customization to review its latest content")
		}
		docs, touched, err := mergeCustomizationDocuments(entry.Spec.Customization, draft)
		if err != nil {
			return err
		}
		previous := editState(lib, id)
		entry.Spec.Customization = docs
		lib.Profiles[id] = entry
		if save && editState(lib, id) != previous {
			reloaded := false
			reload := func(client controller.Client, ctx context.Context) (bool, error) {
				replied, err := client.Reload(ctx)
				reloaded = replied && err == nil
				return replied, err
			}
			if err := a.commitCustomizationWithReload(ctx, lib, old, id, previous, m, target, nil, reload); err != nil {
				return err
			}
			if err := a.readSavedCustomization(&out, id); err != nil {
				return err
			}
			out.Reloaded = reloaded
			return nil
		}
		// The token check already loaded and verified this source. Only
		// the edit documents changed. Never put the source into a save.
		if record.Recipe != nil {
			entry.Spec.Source = record.Recipe.Source
			lib.Profiles[id] = entry
		}
		out, err = a.customizationDraft(lib, id, m)
		if err == nil && !save {
			// Each keystroke still reviews the same saved snapshot.
			out.Token, out.documentEdits = draft.Token, touched
		}
		if err == nil && save {
			err = out.BuildError
		}
		if err != nil {
			return err
		}
		return ctx.Err()
	})
	return out, err
}

// Read within the Save lock so the refreshed draft reports committed metadata.
func (a *App) readSavedCustomization(out *ProfileCustomization, id string) error {
	lib, m, err := a.profileLibrary()
	if err != nil {
		return err
	}
	*out, err = a.customizationDraft(lib, id, m)
	return err
}

func customizationToken(record buildRecord, m manifest, docs profile.Customization) string {
	// Exact recipe bytes participate in optimistic editor concurrency even
	// when the applied recipe fingerprint ignores comments and formatting.
	raw, _ := json.Marshal([]any{m.ID, m.Applied, record.fingerprint(),
		digest([]byte(docs.Rules)), digest([]byte(docs.Proxies)), digest([]byte(docs.Groups)),
		digest([]byte(docs.Overrides)), docs.OverridesDisabled})
	return digest(raw)
}

func (a *App) customizationDraft(lib profile.Library, id string, m manifest) (ProfileCustomization, error) {
	entry, ok := lib.Profiles[id]
	if !ok {
		return ProfileCustomization{}, diag.New("diagnostic.profile.missing", "profile does not exist")
	}
	record, edits, err := a.recipeRecord(lib, id)
	if err != nil {
		return ProfileCustomization{}, err
	}
	applied := m.Applied == id
	pending := applied && (m.Build == nil || m.Build.fingerprint() != record.fingerprint())
	global, local := lib.Global, profileOverride(lib, id)
	out := ProfileCustomization{
		ProfileID: id, ProfileName: entry.Name, Edits: edits, Token: customizationToken(record, m, entry.Spec.Customization),
		GlobalOverride: []byte(global.Overrides), ProfileOverride: []byte(local.Overrides),
		Documents:             entry.Spec.Customization,
		GlobalOverrideEnabled: global.Effective() != "", ProfileOverrideEnabled: local.Effective() != "",
		HasGlobalOverride: global.Overrides != "", HasProfileOverride: local.Overrides != "",
		Applied: applied, Pending: pending, Validated: applied && !pending || entry.Validated && entry.ValidatedGlobal == m.validationStamp(global),
	}
	out.Effective, out.Source, out.View, out.BuildError = a.buildRecipeView(record, m, true)
	if out.BuildError == nil && record.Recipe != nil && (record.Recipe.Overrides != "" || record.Recipe.Edits != "") {
		baseline := *record.Recipe
		baseline.Overrides, baseline.Edits = "", ""
		record.Recipe = &baseline
		out.localDiffRecipe = &profileLocalDiffRecipe{record: record, settings: m}
	}
	if out.Source == nil && out.BuildError != nil {
		return out, out.BuildError
	}
	return out, nil
}
