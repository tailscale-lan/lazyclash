package app

import (
	"context"
	"encoding/json"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/profile"
)

// buildRecord pins a profile's content and overrides for one generation.
// Later downloads, renames and address edits cannot change its restart inputs.
type buildRecord struct {
	Profile        string               `json:"profile"`
	Recipe         *pinnedProfileRecipe `json:"recipe,omitempty"`
	GlobalOverride string               `json:"global_override,omitempty"`
}

// The runtime pins a validated recipe independently of the mutable profile
// directory. Source is stored beside the generated configuration, not in the
// manifest. Edits is a private, canonical encoding of the compiled patch.
type pinnedProfileRecipe struct {
	Core      string `json:"core"`
	Revision  string `json:"revision"`
	Overrides string `json:"overrides,omitempty"`
	Edits     string `json:"edits,omitempty"`
	Source    string `json:"-"`
}

func (r buildRecord) fingerprint() string { raw, _ := json.Marshal(r); return digest(raw) }

func (a *App) library() profile.Repository { return profile.Repository{Root: a.Home} }

// Read the library with the instance policy used to build these entries.
// An uninstalled instance has no applied profile.
func (a *App) profileLibrary() (profile.Library, manifest, error) {
	lib, _, err := a.library().Load()
	if err != nil {
		return lib, manifest{}, err
	}
	m, _, err := a.buildTarget()
	return lib, m, err
}

func (a *App) buildTarget() (manifest, string, error) {
	m, target, err := a.load()
	if a.installationAbsent(err) {
		return manifest{Secret: "structure-validation-only", Port: 7897, accessRules: mihomo.AccessRules{LANAllowedIPs: mihomo.DefaultLANAllowedIPs}}, "", nil
	}
	return m, target, err
}

func (a *App) recipeRecord(lib profile.Library, name string) (buildRecord, mihomo.ConfigEdits, error) {
	var edits mihomo.ConfigEdits
	record := buildRecord{Profile: name, GlobalOverride: lib.Global.Effective()}
	if err := lib.DocumentError(""); err != nil {
		return record, edits, err
	}
	if name == "default" {
		return record, edits, nil
	}
	entry, ok := lib.Profiles[name]
	if !ok {
		return record, edits, diag.New("diagnostic.profile.missing", "profile does not exist")
	}
	if err := lib.DocumentError(name); err != nil {
		return record, edits, err
	}
	p := entry.Spec
	if p.Core != "mihomo" {
		return record, edits, diag.New("diagnostic.profile.unsupportedCore", "this profile requires an unsupported core")
	}
	source := p.Source
	if source == "" {
		raw, err := a.library().ReadSource(name, p.Revision)
		if err != nil {
			return record, edits, err
		}
		source = string(raw)
	}
	edits, err := decodeProfileEdits(p.Customization)
	if err != nil {
		return record, edits, err
	}
	canonical, err := mihomo.EncodeConfigEdits(edits)
	if err != nil {
		return record, edits, err
	}
	record.Recipe = &pinnedProfileRecipe{Core: p.Core, Revision: p.Revision, Source: source, Overrides: p.Effective(), Edits: string(canonical)}
	return record, edits, nil
}

func decodeProfileEdits(c profile.Customization) (mihomo.ConfigEdits, error) {
	var out mihomo.ConfigEdits
	var err error
	if out.Rules, err = mihomo.DecodeRuleEditorYAML([]byte(c.Rules)); err != nil {
		return mihomo.ConfigEdits{}, err
	}
	if out.Proxies, err = mihomo.DecodeOutboundEditorYAML([]byte(c.Proxies)); err != nil {
		return mihomo.ConfigEdits{}, err
	}
	if out.Groups, err = mihomo.DecodeOutboundEditorYAML([]byte(c.Groups)); err != nil {
		return mihomo.ConfigEdits{}, err
	}
	return out, nil
}

type profileBuild struct {
	config  []byte
	recipe  buildRecord
	notices int
}

func (a *App) buildProfile(ctx context.Context, lib profile.Library, name string, m manifest, engine bool) (profileBuild, error) {
	record, _, err := a.recipeRecord(lib, name)
	if err != nil {
		return profileBuild{}, err
	}
	return a.buildProfileRecipe(ctx, record, m, engine)
}

func (a *App) buildProfileRecipe(ctx context.Context, record buildRecord, m manifest, engine bool) (profileBuild, error) {
	cfg, _, view, err := a.buildRecipeView(record, m, true)
	if err == nil && engine {
		var candidate *geoCandidate
		candidate, err = a.prepareProfileCandidate(ctx, record.Profile, m, cfg)
		candidate.Close()
	}
	return profileBuild{config: cfg, recipe: record, notices: len(view.Notices) + len(view.Managed)}, err
}

// Use the generation's immutable inputs. Library edits and downloads may be
// newer than the profile that the user actually applied.
func (a *App) buildAppliedRecipe(ctx context.Context, m manifest) (profileBuild, error) {
	if m.Build == nil || m.Build.Profile != m.Applied ||
		(m.Applied != "default" && (m.Build.Recipe == nil || m.Build.Recipe.Core != "mihomo")) {
		return profileBuild{}, missingPinnedRecipe()
	}
	return a.buildProfileRecipe(ctx, *m.Build, m, false)
}

func (a *App) buildRecipe(record buildRecord, m manifest) ([]byte, error) {
	cfg, _, _, err := a.buildRecipeView(record, m, false)
	return cfg, err
}

func (a *App) buildRecipeView(record buildRecord, m manifest, preview bool) ([]byte, []byte, mihomo.ConfigEditView, error) {
	var view mihomo.ConfigEditView
	opts := mihomo.BuildOptions{
		Controller: m.Controller, Secret: m.Secret, MixedPort: m.Port, Listeners: m.Listeners,
		ProxyUsers: m.proxyUsers, AccessRules: &m.accessRules, General: m.CoreSettings, DNSOverride: m.DNSOverride, Bypass: m.Bypass,
		Mode: m.Mode, TUN: m.TUN, ServiceName: a.Name, GlobalOverride: []byte(record.GlobalOverride),
	}
	if record.Profile == "default" {
		opts.Base = []byte(mihomo.DefaultProfile)
	} else {
		if record.Recipe == nil || !record.Recipe.validSource() {
			return nil, nil, view, missingPinnedRecipe()
		}
		opts.Base = []byte(record.Recipe.Source)
		opts.Overrides = []byte(record.Recipe.Overrides)
		var err error
		opts.Edits, err = mihomo.DecodeConfigEdits([]byte(record.Recipe.Edits))
		if err != nil {
			return nil, opts.Base, view, diag.New("diagnostic.profile.build", "profile %s could not be built: %w", record.Profile, err)
		}
	}
	var err error
	var cfg []byte
	if preview {
		cfg, view, err = mihomo.BuildWithReport(opts)
	} else {
		cfg, err = mihomo.Build(opts)
	}
	if err != nil {
		err = diag.New("diagnostic.profile.build", "profile %s could not be built: %w", record.Profile, err)
	}
	return cfg, opts.Base, view, err
}
