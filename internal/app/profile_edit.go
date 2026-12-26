package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/store"
)

const profileEditJournalName = "profile-edit-pending.json"

// The library index and runtime generation have separate durable pointers.
// A journal keeps the one edited value needed to reconcile them after a crash.
// Scope is empty for the global override and otherwise identifies a recipe.
type profileEditJournal struct {
	Installation, Applied, Scope, OldBuild, NewBuild, NewState string
	Previous                                                   profileEditState
	PreviousSource                                             []byte `json:"previous_source,omitempty"`
	SourceOnly                                                 bool   `json:"source_only,omitempty"`
}

type profileEditState struct {
	Record profile.Record
	Global profile.Override
}

// The pending operation is not the YAML source of truth. Byte fields keep
// rollback exact even for a source encoding that is not UTF-8; JSON strings
// would silently replace invalid bytes in an otherwise accepted document.
type profileEditStateWire struct {
	Record      profile.Record   `json:"record,omitzero"`
	Global      profile.Override `json:"global,omitzero"`
	ProfileYAML []byte           `json:"profile_yaml,omitempty"`
	GlobalYAML  []byte           `json:"global_yaml,omitempty"`
	Rules       []byte           `json:"rules_yaml,omitempty"`
	Proxies     []byte           `json:"proxies_yaml,omitempty"`
	Groups      []byte           `json:"groups_yaml,omitempty"`
}

func (s profileEditState) MarshalJSON() ([]byte, error) {
	wire := profileEditStateWire{Record: s.Record, Global: s.Global,
		ProfileYAML: []byte(s.Record.Spec.Overrides), GlobalYAML: []byte(s.Global.Overrides),
		Rules: []byte(s.Record.Spec.Rules), Proxies: []byte(s.Record.Spec.Proxies), Groups: []byte(s.Record.Spec.Groups)}
	wire.Record.Spec.Rules, wire.Record.Spec.Proxies, wire.Record.Spec.Groups = "", "", ""
	wire.Record.Spec.Overrides, wire.Global.Overrides = "", ""
	return json.Marshal(wire)
}

func (s *profileEditState) UnmarshalJSON(raw []byte) error {
	var wire profileEditStateWire
	if err := json.Unmarshal(raw, &wire); err != nil {
		return err
	}
	s.Record, s.Global = wire.Record, wire.Global
	s.Record.Spec.Rules, s.Record.Spec.Proxies, s.Record.Spec.Groups = string(wire.Rules), string(wire.Proxies), string(wire.Groups)
	s.Record.Spec.Overrides, s.Global.Overrides = string(wire.ProfileYAML), string(wire.GlobalYAML)
	return nil
}

func (a *App) saveProfileEdit(ctx context.Context, lib profile.Library, old []byte, id string, previous profile.Record, source *profileSourceEdit) error {
	m, target, err := a.buildTarget()
	if err != nil {
		return err
	}
	return a.commitCustomization(ctx, lib, old, id, profileEditState{Record: previous}, m, target, source)
}

func (a *App) commitProfileEdit(ctx context.Context, lib profile.Library, old []byte, id string, previous profile.Record, m manifest, target string) error {
	return a.commitCustomization(ctx, lib, old, id, profileEditState{Record: previous}, m, target, nil)
}

func (a *App) commitCustomization(ctx context.Context, lib profile.Library, old []byte, scope string, previous profileEditState, m manifest, target string, source *profileSourceEdit) error {
	return a.commitCustomizationWithReload(ctx, lib, old, scope, previous, m, target, source, controller.Client.Reload)
}

func (a *App) commitCustomizationWithReload(ctx context.Context, lib profile.Library, old []byte, scope string, previous profileEditState, m manifest, target string, source *profileSourceEdit, reload controller.ConfigUpdate) error {
	id := scope
	selected := target != "" && (scope == "" || m.Applied == id)
	var built profileBuild
	var err error
	if scope == "" {
		if err := a.checkGlobalOverride(ctx, lib, previous.Global, m); err != nil {
			return err
		}
		if selected {
			if m.Build == nil || m.Build.Profile != m.Applied {
				return missingPinnedRecipe()
			}
			// Pending source changes were never selected. Change the global
			// layer over the pinned recipe that the generation actually uses.
			recipe := *m.Build
			recipe.GlobalOverride = lib.Global.Effective()
			id = recipe.Profile
			built, err = a.buildProfileRecipe(ctx, recipe, m, false)
		}
	} else {
		built, err = a.buildProfile(ctx, lib, id, m, false)
	}
	if err != nil {
		return err
	}
	var candidate *geoCandidate
	if target != "" && (!selected || digest(built.config) != m.SHA) {
		candidate, err = a.prepareProfileCandidate(ctx, id, m, built.config)
		if err != nil {
			return err
		}
		defer candidate.Close()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if profile.ValidID(scope) {
		next := lib.Profiles[scope]
		next.Validated = target != ""
		next.ValidationFailure = profile.ValidationFailure{}
		next.ValidatedGlobal = m.validationStamp(lib.Global)
		next.EditNotices = built.notices
		lib.Profiles[scope] = next
	}
	activeChange := selected && (m.Build == nil || m.Build.fingerprint() != built.recipe.fingerprint())
	if activeChange && m.Build == nil {
		return missingPinnedRecipe()
	}
	var published generationFiles
	commit := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if activeChange {
			update := generationUpdate{apply: reload, published: &published}
			return a.publishProfileEdit(ctx, lib, old, scope, previous, m, target, built, candidate, update)
		}
		return a.library().Save(lib, old)
	}
	if source != nil {
		err = a.commitProfileSourceEdit(source, commit)
	} else {
		err = commit()
	}
	if err == nil && activeChange {
		a.retainGenerations(target, published)
	}
	return err
}

func (a *App) checkGlobalOverride(ctx context.Context, lib profile.Library, previous profile.Override, m manifest) error {
	if lib.Global.Effective() == previous.Effective() {
		return nil
	}
	oldLib := lib
	oldLib.Global = previous
	for _, id := range append([]string{"default"}, lib.OrderedProfileIDs()...) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := a.checkRecipeStructure(lib, id, m); err != nil {
			// A recipe with a pre-existing failure can be repaired separately.
			// The active pinned recipe always has to build and validate below.
			if id == "default" || a.checkRecipeStructure(oldLib, id, m) == nil {
				return diag.New("diagnostic.profile.globalBuild", "global override could not be applied: %w", err)
			}
		}
	}
	return nil
}

func (a *App) checkRecipeStructure(lib profile.Library, id string, m manifest) error {
	recipe, _, err := a.recipeRecord(lib, id)
	if err != nil {
		return err
	}
	_, err = a.buildRecipe(recipe, m)
	return err
}

func missingPinnedRecipe() error {
	return diag.New("diagnostic.profile.pinnedRecipeMissing", "could not identify the applied profile recipe")
}

func (a *App) publishProfileEdit(ctx context.Context, lib profile.Library, old []byte, scope string, previous profileEditState, m manifest, target string, built profileBuild, candidate *geoCandidate, update generationUpdate) error {
	journal := profileEditJournal{
		Installation: m.ID, Applied: m.Applied, Scope: scope,
		// An incoming source can also change only metadata. In either case
		// rollback must not rewrite any customization documents.
		SourceOnly: scope != "" && lib.Profiles[scope].Spec.Source != "",
		OldBuild:   m.Build.fingerprint(), NewBuild: built.recipe.fingerprint(), Previous: previous, NewState: editState(lib, scope).fingerprint(),
	}
	if scope != "" && previous.Record.Spec.Revision != lib.Profiles[scope].Spec.Revision {
		source, err := a.library().ReadSource(scope, previous.Record.Spec.Revision)
		if err != nil {
			return err
		}
		journal.PreviousSource = source
	}
	raw, err := json.Marshal(journal)
	if err != nil {
		return err
	}
	// store.Read must be able to read the whole undo record after a crash.
	if len(raw) > 16<<20 {
		return diag.New("diagnostic.store.fileSize", "managed file exceeds size limit")
	}
	file := filepath.Join(a.Home, profileEditJournalName)
	if err = store.Replace(file, raw, nil, 0600); err != nil {
		return err
	}
	if err = a.library().Save(lib, old); err != nil {
		return errors.Join(err, a.recoverProfileEdit())
	}
	m.Build, m.EditNotices = &built.recipe, built.notices
	if err = a.publishProfileRefreshUpdate(ctx, target, m, built.config, candidate, update); err != nil {
		// Generation recovery must finish first while its journal exists.
		if _, journalErr := os.Lstat(filepath.Join(a.Home, "apply-pending.json")); !errors.Is(journalErr, os.ErrNotExist) {
			return err
		}
		return errors.Join(err, a.recoverProfileEdit())
	}
	return store.Remove(file, raw)
}

func editState(lib profile.Library, scope string) profileEditState {
	if scope == "" {
		return profileEditState{Global: lib.Global}
	}
	return profileEditState{Record: lib.Profiles[scope]}
}

func (s profileEditState) fingerprint() string {
	raw, _ := json.Marshal(s)
	return digest(raw)
}

func (s profileEditState) restore(lib *profile.Library, scope string) {
	if scope == "" {
		lib.Global = s.Global
	} else {
		lib.Profiles[scope] = s.Record
	}
}

// Run after generation recovery so the live pointer identifies which edit
// committed. Refuse to replace unexpected data in the edited library value.
func (a *App) recoverProfileEdit() error {
	file := filepath.Join(a.Home, profileEditJournalName)
	raw, err := store.Read(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var p profileEditJournal
	conflict := diag.New("diagnostic.profile.editRecovery", "profile edit recovery found unexpected data; preserving the saved files")
	if json.Unmarshal(raw, &p) != nil || (p.Applied != "default" && !profile.ValidID(p.Applied)) ||
		(p.Scope != "" && (!profile.ValidID(p.Scope) || p.Scope != p.Applied)) ||
		(p.SourceOnly && p.Scope == "") || p.OldBuild == p.NewBuild {
		return conflict
	}
	m, _, err := a.load()
	if err != nil {
		return err
	}
	if m.ID != p.Installation || m.Applied != p.Applied || m.Build == nil {
		return conflict
	}
	var lib profile.Library
	var old []byte
	if p.SourceOnly {
		lib, old, err = a.library().LoadForRefresh(p.Scope)
	} else {
		lib, old, err = a.library().Load()
	}
	if err != nil {
		return err
	}
	current := editState(lib, p.Scope)
	// The same RFC3339 offset may decode to different time.Location pointers.
	state := current.fingerprint()
	switch m.Build.fingerprint() {
	case p.NewBuild:
		if state != p.NewState {
			return conflict
		}
	case p.OldBuild:
		if state != p.Previous.fingerprint() {
			if state != p.NewState {
				return conflict
			}
			if p.Scope != "" && p.Previous.Record.Spec.Revision != current.Record.Spec.Revision {
				if len(p.PreviousSource) == 0 || profile.Hash(p.PreviousSource) != p.Previous.Record.Spec.Revision {
					return conflict
				}
				p.Previous.Record.Spec.Source = string(p.PreviousSource)
			} else if p.SourceOnly {
				source, err := a.library().ReadSource(p.Scope, current.Record.Spec.Revision)
				if err != nil {
					return err
				}
				p.Previous.Record.Spec.Source = string(source)
			}
			p.Previous.restore(&lib, p.Scope)
			if err := a.library().Save(lib, old); err != nil {
				return err
			}
		}
	default:
		return conflict
	}
	return store.Remove(file, raw)
}
