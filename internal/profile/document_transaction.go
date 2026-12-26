package profile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/store"
)

// This short-lived transaction owns just one set of undo bytes, never a
// version history. The metadata index is published only after all documents
// are in place. An explicit marker covers document-only saves whose metadata
// bytes do not change.
type documentTransaction struct {
	PreviousIndex string         `json:"previous_index,omitempty"`
	NextIndex     string         `json:"next_index"`
	Documents     []documentStep `json:"documents,omitempty"`
	Added         []string       `json:"added,omitempty"`
	Removed       []string       `json:"removed,omitempty"`
}

type documentStep struct {
	Key      documentKey `json:"key"`
	Previous string      `json:"previous,omitempty"`
	Next     string      `json:"next,omitempty"`
}

const (
	pendingDocuments   = ".pending"
	transactionIndex   = "transaction.json"
	transactionCommit  = "committed"
	transactionReceipt = "committed\n"
)

func (r Repository) pendingPath() string {
	return filepath.Join(r.Root, profilesDirectory, pendingDocuments)
}

func contentsHash(raw []byte) string {
	if raw == nil {
		return ""
	}
	return Hash(raw)
}

func equalRaw(a, b []byte) bool {
	return (a == nil) == (b == nil) && bytes.Equal(a, b)
}

// Save serializes changes under the caller's lock. The index and each changed
// document are guarded independently so a metadata edit cannot erase newer
// YAML or reopen an old catalog snapshot.
func (r Repository) Save(lib Library, expected []byte) error {
	if lib.refreshID == "" && len(lib.ProfileOrder) > 0 {
		lib.ProfileOrder = lib.OrderedProfileIDs()
	}
	if err := lib.validate(); err != nil {
		return err
	}
	if err := r.recoverDocuments(); err != nil {
		return err
	}
	current, err := r.readIndex()
	if err != nil {
		return err
	}
	if !equalRaw(current, expected) {
		return documentConflict()
	}
	prior, err := decodeIndex(current)
	if err != nil {
		return err
	}
	next, err := encodeIndex(lib)
	if err != nil {
		return err
	}
	tx := documentTransaction{PreviousIndex: contentsHash(current), NextIndex: Hash(next)}
	ids, err := r.planProfiles(&tx, lib, prior)
	if err != nil {
		return err
	}
	changes, err := r.documentChanges(lib, prior, ids)
	if err != nil {
		return err
	}
	if err := store.Dir(r.Root); err != nil {
		return err
	}
	index := filepath.Join(r.Root, IndexFile)
	if len(changes) == 0 && len(tx.Removed) == 0 {
		if !equalRaw(current, next) {
			return store.Replace(index, next, current, 0600)
		}
		return nil
	}
	if err := r.prepareTransaction(&tx, changes); err != nil {
		return err
	}
	apply := func() error {
		for _, change := range changes {
			if err := r.replaceDocument(change.key, change.before, change.after); err != nil {
				return err
			}
		}
		if !equalRaw(current, next) {
			return store.Replace(index, next, current, 0600)
		}
		return store.Replace(filepath.Join(r.pendingPath(), transactionCommit), []byte(transactionReceipt), nil, 0600)
	}
	err = apply()
	return errors.Join(err, r.recoverDocuments())
}

// A scoped save must never derive profile additions or deletions from a
// subset of documents. Only the target source and metadata can change.
func (r Repository) planProfiles(tx *documentTransaction, lib, prior Library) ([]string, error) {
	if id := lib.refreshID; id != "" {
		next, exists := lib.Profiles[id]
		old, indexed := prior.Profiles[id]
		if !exists || !indexed || next.Spec.Source == "" || next.Spec.Core != old.Spec.Core ||
			next.Spec.OverridesDisabled != old.Spec.OverridesDisabled || lib.Global.OverridesDisabled != prior.Global.OverridesDisabled ||
			!slices.Equal(lib.ProfileOrder, prior.ProfileOrder) || len(lib.Profiles) != len(prior.Profiles) {
			return nil, documentConflict()
		}
		for other, record := range prior.Profiles {
			if other == id {
				continue
			}
			next := lib.Profiles[other]
			// RFC3339 offsets outside the local zone can decode into distinct
			// location pointers even when the stored timestamps are identical.
			if next.UpdatedAt != record.UpdatedAt && next.UpdatedAt.Format(time.RFC3339Nano) == record.UpdatedAt.Format(time.RFC3339Nano) {
				next.UpdatedAt = record.UpdatedAt
			}
			if next != record {
				return nil, documentConflict()
			}
		}
		return []string{id}, nil
	}
	for _, id := range prior.OrderedProfileIDs() {
		if _, retained := lib.Profiles[id]; !retained {
			if err := r.checkProfileDirectory(id); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
			tx.Removed = append(tx.Removed, id)
		}
	}
	ids := lib.OrderedProfileIDs()
	for _, id := range ids {
		if _, existed := prior.Profiles[id]; !existed {
			tx.Added = append(tx.Added, id)
		}
	}
	return ids, nil
}

func (r Repository) prepareTransaction(tx *documentTransaction, changes []documentChange) error {
	profiles := filepath.Join(r.Root, profilesDirectory)
	if err := store.Dir(profiles); err != nil {
		return err
	}
	if err := store.SyncDir(r.Root); err != nil {
		return err
	}
	dir := r.pendingPath()
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	if err := store.SyncDir(profiles); err != nil {
		return err
	}
	for i, change := range changes {
		tx.Documents = append(tx.Documents, documentStep{change.key, contentsHash(change.before), contentsHash(change.after)})
		if change.before != nil {
			if err := store.Replace(transactionUndo(dir, i), change.before, nil, 0600); err != nil {
				return err
			}
		}
	}
	raw, err := json.Marshal(tx)
	if err != nil {
		return err
	}
	if len(raw) > 16<<20 {
		return diag.New("diagnostic.store.fileSize", "managed file exceeds size limit")
	}
	return store.Replace(filepath.Join(dir, transactionIndex), raw, nil, 0600)
}

func transactionUndo(dir string, i int) string {
	return filepath.Join(dir, fmt.Sprintf("undo-%d.yaml", i))
}

func (r Repository) recoverDocuments() error {
	profiles := filepath.Join(r.Root, profilesDirectory)
	dir := r.pendingPath()
	if err := checkManagedDir(r.Root, profiles, dir); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	plan, err := readOptional(filepath.Join(dir, transactionIndex))
	if err != nil {
		return err
	}
	if plan == nil {
		// No documents were modified before the plan was durably published.
		return r.cleanTransaction()
	}
	var tx documentTransaction
	if err := json.Unmarshal(plan, &tx); err != nil || !tx.valid() {
		return documentConflict()
	}
	index, err := r.readIndex()
	if err != nil {
		return err
	}
	receipt, err := readOptional(filepath.Join(dir, transactionCommit))
	if err != nil {
		return err
	}
	if receipt != nil && string(receipt) != transactionReceipt {
		return documentConflict()
	}
	indexHash := contentsHash(index)
	commit := indexHash == tx.NextIndex && (tx.NextIndex != tx.PreviousIndex || receipt != nil)
	if !commit && indexHash != tx.PreviousIndex {
		return documentConflict()
	}
	// Recover only paths in the approved document layout. Keep unexpected
	// contents and the undo record for diagnosis rather than overwriting them.
	for i, step := range tx.Documents {
		raw, err := r.readDocument(step.Key)
		if err != nil {
			return err
		}
		actual := contentsHash(raw)
		if commit {
			if actual != step.Next {
				return documentConflict()
			}
			continue
		}
		if actual == step.Previous {
			continue
		}
		if actual != step.Next {
			return documentConflict()
		}
		var previous []byte
		if step.Previous != "" {
			previous, err = store.Read(transactionUndo(dir, i))
			if err != nil || Hash(previous) != step.Previous {
				return documentConflict()
			}
		}
		if err := r.replaceDocument(step.Key, raw, previous); err != nil {
			return err
		}
	}
	lib, err := decodeIndex(index)
	if err != nil {
		return err
	}
	if commit {
		for _, id := range tx.Removed {
			if _, exists := lib.Profiles[id]; exists {
				return documentConflict()
			}
			if err := r.removeProfileDirectory(id); err != nil {
				return err
			}
		}
	} else {
		for _, id := range tx.Added {
			if _, exists := lib.Profiles[id]; exists {
				return documentConflict()
			}
			r.removeEmptyProfileDirectory(id)
		}
	}
	return r.cleanTransaction()
}

func (tx documentTransaction) valid() bool {
	validHash := func(value string) bool { return value == "" || revisionPattern.MatchString(value) }
	if !revisionPattern.MatchString(tx.NextIndex) || !validHash(tx.PreviousIndex) {
		return false
	}
	seen := make(map[documentKey]bool, len(tx.Documents))
	for _, d := range tx.Documents {
		if !d.Key.valid() || !validHash(d.Previous) || !validHash(d.Next) || d.Previous == d.Next || seen[d.Key] {
			return false
		}
		seen[d.Key] = true
	}
	ids := make(map[string]bool)
	for _, group := range [][]string{tx.Added, tx.Removed} {
		for _, id := range group {
			if !ValidID(id) || ids[id] {
				return false
			}
			ids[id] = true
		}
	}
	return true
}

func (r Repository) cleanTransaction() error {
	dir := r.pendingPath()
	if err := checkManagedDir(r.Root, filepath.Dir(dir), dir); err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return store.SyncDir(filepath.Dir(dir))
}

func (r Repository) checkProfileDirectory(id string) error {
	if !ValidID(id) {
		return documentConflict()
	}
	profiles := filepath.Join(r.Root, profilesDirectory)
	return checkManagedDir(r.Root, profiles, filepath.Join(profiles, id))
}

func (r Repository) removeProfileDirectory(id string) error {
	if err := r.checkProfileDirectory(id); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	profiles := filepath.Join(r.Root, profilesDirectory)
	if err := os.RemoveAll(filepath.Join(profiles, id)); err != nil {
		return err
	}
	return store.SyncDir(profiles)
}

func (r Repository) removeEmptyProfileDirectory(id string) {
	if r.checkProfileDirectory(id) != nil {
		return
	}
	profiles := filepath.Join(r.Root, profilesDirectory)
	scope := filepath.Join(profiles, id)
	overrides := filepath.Join(scope, "overrides")
	if checkManagedDir(overrides) == nil {
		_ = os.Remove(overrides)
	}
	if os.Remove(scope) == nil {
		_ = store.SyncDir(profiles)
	}
}
