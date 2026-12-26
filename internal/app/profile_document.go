package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/store"
)

type ProfileDocumentKind string

const (
	ProfileConfiguration ProfileDocumentKind = "configuration"
	ProfileOverrides     ProfileDocumentKind = "overrides"
)

// ProfileDocument holds one reviewed editor session. Callers keep the original
// bytes and submit the editor's output separately, including after a failed save.
type ProfileDocument struct {
	ID        string
	Kind      ProfileDocumentKind
	LocalPath string `json:"-"`
	Remote    bool
	Bytes     []byte `json:"-"`
	// OverrideEnabled is set for a saved YAML override that participates in builds.
	OverrideEnabled bool
	reviewed        string
}

func documentToken(lib profile.Library, id string, kind ProfileDocumentKind) string {
	entry := lib.Profiles[id]
	docs := entry.Spec.Customization
	raw, _ := json.Marshal([]any{id, kind, entry.Spec.Revision, entry.Address,
		digest([]byte(docs.Overrides)), docs.OverridesDisabled,
		digest([]byte(docs.Rules)), digest([]byte(docs.Proxies)), digest([]byte(docs.Groups)),
		digest([]byte(lib.Global.Overrides)), lib.Global.OverridesDisabled})
	return digest(raw)
}

func (a *App) editableOriginal(path string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return diag.New("diagnostic.source.readFile", "cannot read subscription file")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	real, err := filepath.EvalSymlinks(path)
	if err != nil || !ok || stat.Nlink != 1 {
		return diag.New("diagnostic.profile.unsafeEditPath", "choose an independent source file outside managed application files")
	}
	// Compare filesystem identity rather than a text prefix: the source may
	// use a symlinked ancestor or different casing on a case-insensitive disk.
	// User directories such as Home/subscriptions remain editable.
	for item := real; item != filepath.Dir(item); item = filepath.Dir(item) {
		name := strings.ToLower(filepath.Base(item))
		dir := a.Home
		switch name {
		case prefs.Filename, prefs.LockFilename:
			dir = a.SettingsDir
		case "profiles", "profiles.json", "installation", "builtin-service", ".lock", "runtime-state.json", "stop-intent.json",
			"apply-pending.json", "core-pending.json", "install-pending.json", profileEditJournalName, profileSourceEditJournalName:
		default:
			continue
		}
		managed, err := os.Stat(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		actual, statErr := os.Stat(item)
		if err != nil || statErr != nil || os.SameFile(managed, actual) {
			return diag.New("diagnostic.profile.unsafeEditPath", "choose an independent source file outside managed application files")
		}
	}
	return nil
}

func (a *App) GetProfileDocument(ctx context.Context, id string, kind ProfileDocumentKind) (ProfileDocument, error) {
	var doc ProfileDocument
	err := a.locked(ctx, func() error {
		lib, _, err := a.library().Load()
		if err != nil {
			return err
		}
		entry, ok := lib.Profiles[id]
		if !ok && (kind != ProfileOverrides || id != "") {
			return diag.New("diagnostic.profile.missing", "profile does not exist")
		}
		doc = ProfileDocument{ID: id, Kind: kind, reviewed: documentToken(lib, id, kind)}
		switch kind {
		case ProfileConfiguration:
			doc.Remote = profile.IsRemoteSource(entry.Address)
			if !doc.Remote {
				if err := a.editableOriginal(entry.Address); err != nil {
					return err
				}
				doc.LocalPath = entry.Address
				doc.Bytes, err = store.Read(doc.LocalPath)
			} else {
				doc.Bytes, err = a.library().ReadSource(id, entry.Spec.Revision)
			}
		case ProfileOverrides:
			if err := lib.DocumentError(id); err != nil {
				return err
			}
			override := profileOverride(lib, id)
			doc.Bytes = []byte(override.Overrides)
			doc.OverrideEnabled = override.Effective() != ""
		default:
			return invalidDocumentKind()
		}
		if err == nil && len(doc.Bytes) > profile.MaxDocumentSize {
			return diag.New("diagnostic.library.documentSize", "configuration must be nonempty and at most 8 MiB")
		}
		return err
	})
	if err != nil {
		return ProfileDocument{}, err
	}
	return doc, nil
}

func invalidDocumentKind() error {
	return diag.New("diagnostic.profile.documentKind", "unknown editable profile document")
}
func documentConflict() error {
	return diag.New("diagnostic.profile.documentConflict", "profile or source changed while editing; reopen the document to review its latest content")
}

func (a *App) SaveProfileDocument(ctx context.Context, doc ProfileDocument, edited []byte) error {
	return a.saveProfileDocument(ctx, doc, edited, false)
}

// WriteProfileDocument saves a draft held in memory. For a local subscription,
// the source still contains the bytes that were read when the editor opened.
func (a *App) WriteProfileDocument(ctx context.Context, doc ProfileDocument, edited []byte) error {
	return a.saveProfileDocument(ctx, doc, edited, true)
}

func (a *App) saveProfileDocument(ctx context.Context, doc ProfileDocument, edited []byte, writeSource bool) error {
	return a.locked(ctx, func() error {
		lib, old, err := a.library().Load()
		if err != nil {
			return err
		}
		entry, ok := lib.Profiles[doc.ID]
		if !ok && (doc.Kind != ProfileOverrides || doc.ID != "") {
			return diag.New("diagnostic.profile.missing", "profile does not exist")
		}
		if doc.reviewed == "" || doc.reviewed != documentToken(lib, doc.ID, doc.Kind) {
			return documentConflict()
		}
		previous := entry
		if bytes.Equal(edited, doc.Bytes) {
			return nil
		}
		var source *profileSourceEdit
		switch doc.Kind {
		case ProfileConfiguration:
			if len(edited) > profile.MaxDocumentSize {
				return diag.New("diagnostic.library.documentSize", "configuration must be nonempty and at most 8 MiB")
			}
			if filepath.IsAbs(entry.Address) {
				if err := a.editableOriginal(entry.Address); err != nil {
					return err
				}
				disk, err := store.Read(entry.Address)
				if err != nil {
					return err
				}
				expected := edited
				if writeSource {
					expected = doc.Bytes
				}
				if !bytes.Equal(disk, expected) {
					return documentConflict()
				}
				if writeSource {
					source = &profileSourceEdit{
						ID: doc.ID, Path: entry.Address, PreviousRevision: entry.Spec.Revision,
						Original: disk, edited: edited,
					}
				}
			}
			if err := mihomo.ValidateSource(edited); err != nil {
				return err
			}
			revision := profile.Hash(edited)
			entry.Spec.Revision, entry.Spec.Source = revision, string(edited)
			if source != nil {
				source.Revision = revision
			}
		case ProfileOverrides:
			if len(edited) > profile.MaxDocumentSize {
				return diag.New("diagnostic.profile.overridesSize", "overrides exceed 8 MiB")
			}
			if len(bytes.TrimSpace(edited)) == 0 {
				edited = nil
			}
			if err := checkOverrideDocument(doc.ID, edited); err != nil {
				return err
			}
			override := profileOverride(lib, doc.ID)
			override.Overrides = string(edited)
			if len(edited) == 0 {
				override.OverridesDisabled = false
			}
			return a.saveOverride(ctx, lib, old, doc.ID, override)
		default:
			return invalidDocumentKind()
		}
		lib.Profiles[doc.ID] = entry
		return a.saveProfileEdit(ctx, lib, old, doc.ID, previous, source)
	})
}

func checkOverrideDocument(id string, raw []byte) error {
	if err := mihomo.CheckOverride(raw); err != nil {
		if id == "" {
			return diag.New("diagnostic.config.globalOverrideLayer", "global YAML override: %w", err)
		}
		return diag.New("diagnostic.config.profileOverrideLayer", "profile YAML override: %w", err)
	}
	return nil
}

func profileOverride(lib profile.Library, id string) profile.Override {
	if id == "" {
		return lib.Global
	}
	return lib.Profiles[id].Spec.Override
}

func (a *App) SetProfileOverrideEnabled(ctx context.Context, id string, enabled bool) error {
	return a.locked(ctx, func() error {
		lib, old, err := a.library().Load()
		if err != nil {
			return err
		}
		if _, ok := lib.Profiles[id]; !ok && id != "" {
			return diag.New("diagnostic.profile.missing", "profile does not exist")
		}
		if err := lib.DocumentError(id); err != nil {
			return err
		}
		override := profileOverride(lib, id)
		if override.Overrides == "" || enabled == !override.OverridesDisabled {
			return nil
		}
		if enabled {
			if err := checkOverrideDocument(id, []byte(override.Overrides)); err != nil {
				return err
			}
		}
		override.OverridesDisabled = !enabled
		return a.saveOverride(ctx, lib, old, id, override)
	})
}

func (a *App) saveOverride(ctx context.Context, lib profile.Library, old []byte, id string, override profile.Override) error {
	if profileOverride(lib, id) == override {
		return nil
	}
	previous := editState(lib, id)
	if id == "" {
		lib.Global = override
	} else {
		entry := lib.Profiles[id]
		entry.Spec.Override = override
		lib.Profiles[id] = entry
	}
	m, target, err := a.buildTarget()
	if err != nil {
		return err
	}
	return a.commitCustomization(ctx, lib, old, id, previous, m, target, nil)
}
