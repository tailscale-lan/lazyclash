package profile

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/store"
)

const profilesDirectory = "profiles"

type documentKind string

const (
	sourceDocument   documentKind = "source"
	rulesDocument    documentKind = "rules"
	proxiesDocument  documentKind = "proxies"
	groupsDocument   documentKind = "groups"
	overrideDocument documentKind = "override"
)

type documentKey struct {
	ID   string       `json:"id,omitempty"`
	Kind documentKind `json:"kind"`
}

type documentObservation struct {
	text   string
	exists bool
	err    error
}

func (k documentKey) valid() bool {
	if k.ID == "" {
		return k.Kind == overrideDocument
	}
	if !ValidID(k.ID) {
		return false
	}
	switch k.Kind {
	case sourceDocument, rulesDocument, proxiesDocument, groupsDocument, overrideDocument:
		return true
	}
	return false
}

func (r Repository) documentPaths(k documentKey) (dirs []string, file string) {
	id := k.ID
	if id == "" {
		id = "global"
	}
	profiles := filepath.Join(r.Root, profilesDirectory)
	scope := filepath.Join(profiles, id)
	dirs = []string{r.Root, profiles, scope}
	if k.Kind == overrideDocument {
		dir := filepath.Join(scope, "overrides")
		return append(dirs, dir), filepath.Join(dir, "default.yaml")
	}
	return dirs, filepath.Join(scope, string(k.Kind)+".yaml")
}

func checkManagedDir(paths ...string) error {
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return diag.New("diagnostic.library.directory", "configuration library is not a real directory")
		}
	}
	return nil
}

func readOptional(path string) ([]byte, error) {
	raw, err := store.Read(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return raw, err
}

func (r Repository) readDocument(k documentKey) ([]byte, error) {
	if !k.valid() {
		return nil, documentConflict()
	}
	dirs, path := r.documentPaths(k)
	if err := checkManagedDir(dirs...); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	raw, err := readOptional(path)
	if err == nil && len(raw) > MaxDocumentSize {
		return nil, documentTooLarge()
	}
	return raw, err
}

func (r Repository) ReadSource(id, revision string) ([]byte, error) {
	if !revisionPattern.MatchString(revision) {
		return nil, diag.New("diagnostic.library.revision", "invalid configuration revision")
	}
	raw, err := r.readDocument(documentKey{id, sourceDocument})
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || Hash(raw) != revision {
		return nil, diag.New("diagnostic.library.sourceChanged", "configuration source is missing or was modified; preserving it")
	}
	return raw, nil
}

func (r Repository) replaceDocument(k documentKey, before, after []byte) error {
	dirs, path := r.documentPaths(k)
	if after == nil {
		if err := checkManagedDir(dirs...); err != nil {
			return err
		}
		return store.Remove(path, before)
	}
	for i, dir := range dirs {
		_, statErr := os.Lstat(dir)
		if err := store.Dir(dir); err != nil {
			return err
		}
		if i > 0 && errors.Is(statErr, os.ErrNotExist) {
			// A synced file does not make its newly created containing
			// directory durable in the parent.
			if err := store.SyncDir(dirs[i-1]); err != nil {
				return err
			}
		}
	}
	return store.Replace(path, after, before, 0600)
}

func documentConflict() error {
	return diag.New("diagnostic.profile.editRecovery", "profile edit recovery found unexpected data; preserving the saved files")
}

func documentTooLarge() error {
	return diag.New("diagnostic.library.documentSize", "configuration must be nonempty and at most 8 MiB")
}

type documentChange struct {
	key           documentKey
	before, after []byte
}

func (r Repository) documentChanges(lib, prior Library, ids []string) ([]documentChange, error) {
	var changes []documentChange
	customization := func(key documentKey, value string) error {
		observed, ok := lib.observed[key]
		if lib.refreshID != "" {
			// Refresh uses the latest edits for validation only. In particular
			// it must not clean up an existing empty optional document.
			if !ok || observed.text != value {
				return documentConflict()
			}
			return observed.err
		}
		if observed.text == value && (value != "" || !observed.exists) {
			return nil
		}
		if observed.err != nil {
			return observed.err
		}
		before, err := r.readDocument(key)
		if err != nil {
			return err
		}
		if (before != nil) != observed.exists || string(before) != observed.text {
			return documentConflict()
		}
		var after []byte
		if value != "" {
			after = []byte(value)
		}
		changes = append(changes, documentChange{key, before, after})
		return nil
	}
	if err := customization(documentKey{Kind: overrideDocument}, lib.Global.Overrides); err != nil {
		return nil, err
	}
	for _, id := range ids {
		record := lib.Profiles[id]
		previous, indexed := prior.Profiles[id]
		if !indexed {
			_, err := os.Lstat(filepath.Join(r.Root, profilesDirectory, id))
			if !errors.Is(err, os.ErrNotExist) {
				if err != nil {
					return nil, err
				}
				return nil, documentConflict()
			}
		}
		if record.Spec.Source != "" {
			after := []byte(record.Spec.Source)
			if len(after) > MaxDocumentSize || Hash(after) != record.Spec.Revision {
				return nil, documentConflict()
			}
			var before []byte
			if indexed {
				var err error
				before, err = r.ReadSource(id, previous.Spec.Revision)
				if err != nil {
					return nil, err
				}
			}
			if !bytes.Equal(before, after) {
				changes = append(changes, documentChange{documentKey{id, sourceDocument}, before, after})
			}
		} else if !indexed || previous.Spec.Revision != record.Spec.Revision {
			return nil, documentConflict()
		}
		for _, d := range [...]struct {
			kind  documentKind
			value string
		}{
			{overrideDocument, record.Spec.Overrides}, {rulesDocument, record.Spec.Rules},
			{proxiesDocument, record.Spec.Proxies}, {groupsDocument, record.Spec.Groups},
		} {
			if err := customization(documentKey{id, d.kind}, d.value); err != nil {
				return nil, err
			}
		}
	}
	return changes, nil
}
