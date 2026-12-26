package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/store"
)

const profileSourceEditJournalName = "profile-source-edit-pending.json"

type profileSourceEdit struct {
	ID, Path, PreviousRevision, Revision string
	Original                             []byte
	Mode                                 os.FileMode
	edited                               []byte
}

// Keep the source's original bytes until the library and any live generation
// agree on the saved revision. The edited bytes already live in the library.
func (a *App) commitProfileSourceEdit(edit *profileSourceEdit, commit func() error) error {
	if err := a.editableOriginal(edit.Path); err != nil {
		return err
	}
	info, err := os.Lstat(edit.Path)
	if err != nil {
		return err
	}
	edit.Mode = info.Mode().Perm()
	raw, err := json.Marshal(edit)
	if err != nil {
		return err
	}
	journal := filepath.Join(a.Home, profileSourceEditJournalName)
	if err = store.Replace(journal, raw, nil, 0600); err != nil {
		return err
	}
	err = store.Replace(edit.Path, edit.edited, edit.Original, edit.Mode)
	if err == nil {
		err = commit()
	}
	if _, pending := os.Lstat(filepath.Join(a.Home, profileEditJournalName)); !errors.Is(pending, os.ErrNotExist) {
		// A managing process settles a pending generation and library edit first.
		return err
	}
	return errors.Join(err, a.recoverProfileSourceEdit())
}

func (a *App) recoverProfileSourceEdit() error {
	journal := filepath.Join(a.Home, profileSourceEditJournalName)
	raw, err := store.Read(journal)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var edit profileSourceEdit
	conflict := diag.New("diagnostic.profile.editRecovery", "profile edit recovery found unexpected data; preserving the saved files")
	if json.Unmarshal(raw, &edit) != nil || !profile.ValidID(edit.ID) || !filepath.IsAbs(edit.Path) ||
		len(edit.Revision) != 64 || edit.Original == nil || len(edit.Original) > profile.MaxDocumentSize || edit.Mode != edit.Mode.Perm() {
		return conflict
	}
	lib, _, err := a.library().Load()
	if err != nil {
		return err
	}
	entry, ok := lib.Profiles[edit.ID]
	if !ok || entry.Address != edit.Path || (entry.Spec.Revision != edit.Revision && entry.Spec.Revision != edit.PreviousRevision) {
		return conflict
	}
	if entry.Spec.Revision != edit.Revision {
		info, err := os.Lstat(edit.Path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		// A subsequent change by another editor belongs to the user.
		if err == nil && info.Mode().IsRegular() && info.Size() <= profile.MaxDocumentSize {
			current, err := store.Read(edit.Path)
			if err != nil {
				return err
			}
			if digest(current) == edit.Revision {
				if err := a.editableOriginal(edit.Path); err != nil {
					return err
				}
				if err := store.Replace(edit.Path, edit.Original, current, edit.Mode); err != nil {
					return err
				}
			}
		}
	}
	return store.Remove(journal, raw)
}
