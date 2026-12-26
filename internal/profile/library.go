// Package profile stores profile metadata and source documents independently of the
// core. Callers serialize mutations with the application lock.
package profile

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
)

const MaxDocumentSize = 8 << 20
const LibraryVersion = 6
const IndexFile = "profiles.json"

var idPattern = regexp.MustCompile(`^[a-f0-9]{16}$`)
var revisionPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func ValidID(id string) bool { return idPattern.MatchString(id) }

// Override stores one user-authored Mihomo YAML document and its switch.
type Override struct {
	Overrides         string `json:"overrides,omitempty"`
	OverridesDisabled bool   `json:"overrides_disabled,omitempty"`
}

func (o Override) Effective() string {
	if o.OverridesDisabled {
		return ""
	}
	return o.Overrides
}

func (o Override) ValidationStamp() string {
	if raw := o.Effective(); raw != "" {
		return Hash([]byte(raw))
	}
	return ""
}

// Customization holds the original text of the four separate YAML documents.
type Customization struct {
	Override
	Rules   string `json:"rules,omitempty"`
	Proxies string `json:"proxies,omitempty"`
	Groups  string `json:"groups,omitempty"`
}

// Spec identifies an accepted source revision and the profile customization.
// Source contains pending or pinned bytes when building a candidate. A normal
// catalog load leaves it empty; the current document is read on demand.
type Spec struct {
	Core     string `json:"core"`
	Revision string `json:"revision"`
	Source   string `json:"-"`
	Customization
}

// ValidationFailure stores a catalog reason and its optional field and entry
// number. The library never needs a copy of the engine's diagnostic output.
type ValidationFailure struct {
	Code  string `json:"code"`
	Field string `json:"field,omitempty"`
	Entry int    `json:"entry,omitempty"`
}

type Record struct {
	Spec         Spec      `json:"spec"`
	Validated    bool      `json:"validated"` // engine validation, not network readiness
	Name         string    `json:"name"`
	NameSource   string    `json:"name_source"`
	NameBase     string    `json:"name_base"`
	Description  string    `json:"description,omitempty"`
	Address      string    `json:"address"`
	UserAgent    string    `json:"user_agent,omitempty"`
	ProxyUpdates bool      `json:"proxy_updates,omitempty"`
	UpdatedAt    time.Time `json:"updated_at"`

	ValidationFailure ValidationFailure `json:"validation_failure,omitzero"`
	ValidatedGlobal   string            `json:"validated_global,omitempty"`
	EditNotices       int               `json:"edit_notices,omitempty"`
	Quota             Quota             `json:"quota,omitzero"`
}

// Library holds index metadata and independently loaded optional documents.
// Source bytes are intentionally not loaded for every index read.
type Library struct {
	Version      int               `json:"version"`
	Profiles     map[string]Record `json:"profiles"`
	ProfileOrder []string          `json:"profile_order,omitempty"`
	Global       Override          `json:"global,omitzero"`
	observed     map[documentKey]documentObservation
	refreshID    string // restrict Save to this existing source and its metadata
}

type Repository struct{ Root string }

func Hash(raw []byte) string {
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}

// OrderedProfileIDs returns the saved order, followed by newly added IDs in
// ascending order. With no saved order the IDs are all in ascending order.
func (l Library) OrderedProfileIDs() []string {
	ids := make([]string, 0, len(l.Profiles))
	listed := make(map[string]bool, len(l.ProfileOrder))
	for _, id := range l.ProfileOrder {
		if _, exists := l.Profiles[id]; exists && !listed[id] {
			ids = append(ids, id)
			listed[id] = true
		}
	}
	sortedFrom := len(ids)
	for id := range l.Profiles {
		if !listed[id] {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids[sortedFrom:])
	return ids
}

// NewID allocates an opaque id, reserving neither a path nor an index entry.
// The application lock spans allocation and the subsequent Save.
func (r Repository) NewID(l Library) (string, error) {
	return r.newID(l, rand.Reader)
}

func (r Repository) newID(l Library, random io.Reader) (string, error) {
	if err := checkManagedDir(r.Root, filepath.Join(r.Root, profilesDirectory)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	for {
		var value [8]byte
		if _, err := io.ReadFull(random, value[:]); err != nil {
			return "", err
		}
		id := hex.EncodeToString(value[:])
		if _, exists := l.Profiles[id]; exists {
			continue
		}
		_, err := os.Lstat(filepath.Join(r.Root, profilesDirectory, id))
		if errors.Is(err, os.ErrNotExist) {
			return id, nil
		}
		if err != nil {
			return "", err
		}
	}
}

// ResolveID looks up an exact ID before matching a normalized display name.
func (l Library) ResolveID(reference string) (string, error) {
	if _, ok := l.Profiles[reference]; ok {
		return reference, nil
	}
	key := nameKey(reference)
	for id, entry := range l.Profiles {
		if nameKey(entry.Name) == key {
			return id, nil
		}
	}
	return "", diag.New("diagnostic.profile.missing", "profile does not exist")
}

// SetName updates an existing record's label and provenance under its stable ID.
func (l *Library) SetName(id string, candidate NameCandidate) {
	entry := l.Profiles[id]
	entry.Name = uniqueName(candidate.Name, l.Profiles, id)
	entry.NameBase, entry.NameSource = candidate.Name, candidate.Source
	l.Profiles[id] = entry
}

// The wire catalog intentionally cannot decode or encode YAML payloads.
type indexSpec struct {
	Core              string `json:"core"`
	Revision          string `json:"revision"`
	OverridesDisabled bool   `json:"overrides_disabled,omitempty"`
}

type indexRecord struct {
	Record
	Spec indexSpec `json:"spec"`
}

type indexGlobal struct {
	OverridesDisabled bool `json:"overrides_disabled,omitempty"`
}

type profileIndex struct {
	Version      int                    `json:"version"`
	Profiles     map[string]indexRecord `json:"profiles"`
	ProfileOrder []string               `json:"profile_order,omitempty"`
	Global       indexGlobal            `json:"global,omitzero"`
}

func encodeIndex(lib Library) ([]byte, error) {
	wire := profileIndex{
		Version: lib.Version, ProfileOrder: lib.ProfileOrder,
		Profiles: make(map[string]indexRecord, len(lib.Profiles)),
		Global:   indexGlobal{lib.Global.OverridesDisabled},
	}
	for id, record := range lib.Profiles {
		wire.Profiles[id] = indexRecord{Record: record, Spec: indexSpec{
			Core: record.Spec.Core, Revision: record.Spec.Revision, OverridesDisabled: record.Spec.OverridesDisabled,
		}}
	}
	raw, err := json.MarshalIndent(wire, "", "  ")
	if len(raw) > 16<<20 {
		return nil, diag.New("diagnostic.library.size", "configuration library exceeds 16 MiB")
	}
	return raw, err
}

func decodeIndex(raw []byte) (Library, error) {
	lib := Library{Version: LibraryVersion, Profiles: map[string]Record{}}
	if raw == nil {
		return lib, nil
	}
	var wire profileIndex
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	fail := diag.New("diagnostic.library.invalidPreserved", "invalid configuration library; preserving it for inspection")
	if err := decoder.Decode(&wire); err != nil || wire.Profiles == nil || decoder.Decode(new(any)) != io.EOF {
		return Library{}, fail
	}
	lib.Version, lib.ProfileOrder = wire.Version, wire.ProfileOrder
	lib.Global.OverridesDisabled = wire.Global.OverridesDisabled
	for id, entry := range wire.Profiles {
		record := entry.Record
		record.Spec = Spec{Core: entry.Spec.Core, Revision: entry.Spec.Revision, Customization: Customization{
			Override: Override{OverridesDisabled: entry.Spec.OverridesDisabled},
		}}
		lib.Profiles[id] = record
	}
	if err := lib.validate(); err != nil {
		return Library{}, fail
	}
	return lib, nil
}

func (r Repository) readIndex() ([]byte, error) {
	if err := checkManagedDir(r.Root); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return readOptional(filepath.Join(r.Root, IndexFile))
}

// LocalSourcePaths returns the files a future refresh could read. Retiring a
// generation must not recover a pending library write or a source candidate.
func (r Repository) LocalSourcePaths() ([]string, error) {
	if err := checkManagedDir(r.Root, filepath.Join(r.Root, profilesDirectory), r.pendingPath()); !errors.Is(err, os.ErrNotExist) {
		return nil, documentConflict()
	}
	lib, _, err := r.readLibraryIndex()
	if err != nil {
		return nil, err
	}
	var sources []string
	for _, record := range lib.Profiles {
		if !IsRemoteSource(record.Address) {
			sources = append(sources, record.Address)
		}
	}
	return sources, nil
}

func (r Repository) loadIndex() (Library, []byte, error) {
	if err := r.recoverDocuments(); err != nil {
		return Library{}, nil, err
	}
	return r.readLibraryIndex()
}

func (r Repository) readLibraryIndex() (Library, []byte, error) {
	raw, err := r.readIndex()
	if err != nil {
		return Library{}, nil, err
	}
	lib, err := decodeIndex(raw)
	if err != nil {
		return Library{}, nil, err
	}
	return lib, raw, nil
}

// Index exposes metadata by value. Without the optional documents it cannot
// be used for building a recipe or passed to Save.
type Index struct {
	repo Repository
	lib  Library
}

func (r Repository) LoadIndex() (Index, error) {
	lib, _, err := r.loadIndex()
	return Index{repo: r, lib: lib}, err
}

func (i Index) OrderedProfileIDs() []string { return i.lib.OrderedProfileIDs() }

func (i Index) ResolveID(reference string) (string, error) { return i.lib.ResolveID(reference) }

// PrepareDownload is called under the application lock, including when
// capturing an entire batch. Only reconcile candidates for requested IDs.
func (i Index) PrepareDownload(id string) (Record, bool) {
	record, ok := i.lib.Profiles[id]
	if ok {
		_ = i.repo.recoverSourceCandidate(id)
	}
	return record, ok
}

func (r Repository) Load() (Library, []byte, error) {
	return r.loadLibrary("")
}

// LoadForRefresh keeps the complete index for name uniqueness and ordering,
// but only reads the documents needed to validate this source. A concurrently
// removed ID is absent from Profiles, just as in Load.
func (r Repository) LoadForRefresh(id string) (Library, []byte, error) {
	if !ValidID(id) {
		return Library{}, nil, documentConflict()
	}
	return r.loadLibrary(id)
}

func (r Repository) loadLibrary(refreshID string) (Library, []byte, error) {
	lib, raw, err := r.loadIndex()
	if err != nil {
		return Library{}, nil, err
	}
	lib.refreshID = refreshID
	lib.observed = make(map[documentKey]documentObservation)
	read := func(key documentKey) string {
		raw, err := r.readDocument(key)
		lib.observed[key] = documentObservation{text: string(raw), exists: raw != nil, err: err}
		return string(raw)
	}
	lib.Global.Overrides = read(documentKey{Kind: overrideDocument})
	load := func(id string) {
		record := lib.Profiles[id]
		// Residue is not the accepted source. Keep unrecognized content for
		// inspection rather than making it block the catalog or other IDs.
		_ = r.recoverSourceCandidate(id)
		record.Spec.Overrides = read(documentKey{id, overrideDocument})
		record.Spec.Rules = read(documentKey{id, rulesDocument})
		record.Spec.Proxies = read(documentKey{id, proxiesDocument})
		record.Spec.Groups = read(documentKey{id, groupsDocument})
		lib.Profiles[id] = record
	}
	if refreshID == "" {
		for id := range lib.Profiles {
			load(id)
		}
	} else if _, ok := lib.Profiles[refreshID]; ok {
		load(refreshID)
	}
	return lib, raw, nil
}

// DocumentError returns a filesystem problem for optional documents in this
// scope, without making an unrelated damaged profile prevent a catalog read.
func (l Library) DocumentError(id string) error {
	if l.refreshID != "" && id != "" && id != l.refreshID {
		return documentConflict()
	}
	for _, kind := range []documentKind{overrideDocument, rulesDocument, proxiesDocument, groupsDocument} {
		if err := l.observed[documentKey{id, kind}].err; err != nil {
			return err
		}
	}
	return nil
}

func (l Library) validate() error {
	invalid := diag.New("diagnostic.library.invalid", "invalid configuration library")
	if l.Version != LibraryVersion || l.Profiles == nil {
		return invalid
	}
	if len(l.Global.Overrides) > MaxDocumentSize {
		return invalid
	}
	if len(l.ProfileOrder) > 0 && !slices.Equal(l.ProfileOrder, l.OrderedProfileIDs()) {
		return invalid
	}
	used := make(map[string]bool)
	for name, record := range l.Profiles {
		p := record.Spec
		if !ValidID(name) || p.Core == "" || !revisionPattern.MatchString(p.Revision) || !validCustomization(p.Customization) {
			return invalid
		}
		if record.EditNotices < 0 || (record.ValidatedGlobal != "" && !revisionPattern.MatchString(record.ValidatedGlobal)) {
			return invalid
		}
		if record.Name == "" || record.NameBase == "" || record.Name != CleanName(record.Name) || record.NameBase != CleanName(record.NameBase) || record.Description != CleanDescription(record.Description) || used[nameKey(record.Name)] {
			return invalid
		}
		if !IsRemoteSource(record.Address) && !filepath.IsAbs(record.Address) {
			return invalid
		}
		if ua, err := SourceUserAgent(record.Address, record.UserAgent); err != nil || ua != record.UserAgent {
			return invalid
		}
		if record.ProxyUpdates && !IsRemoteSource(record.Address) {
			return invalid
		}
		switch record.NameSource {
		case NameCustom, NameProvider, NameURL, NameFallback:
		default:
			return invalid
		}
		used[nameKey(record.Name)] = true
	}
	return nil
}

func validCustomization(c Customization) bool {
	return len(c.Overrides) <= MaxDocumentSize && len(c.Rules) <= MaxDocumentSize &&
		len(c.Proxies) <= MaxDocumentSize && len(c.Groups) <= MaxDocumentSize
}
