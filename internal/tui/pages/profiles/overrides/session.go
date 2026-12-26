package overrides

import (
	"context"
	"crypto/sha256"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/profile"
)

// Store is the subscription editor's backend. Global overrides and
// refreshing the application's snapshot belong to the surrounding workspace.
type Store interface {
	GetProfileCustomization(context.Context, string) (app.ProfileCustomization, error)
	PreviewProfileCustomization(context.Context, app.ProfileCustomization) (app.ProfileCustomization, error)
	SaveProfileCustomization(context.Context, app.ProfileCustomization) (app.ProfileCustomization, error)
}

// Session is a snapshot, not a mutable worker. Each command takes a
// copy and returns the next session. The UI only adopts it if the job is still
// current; a nested editor can restore its parent by keeping the previous value.
type Session struct {
	store     Store
	Draft     app.ProfileCustomization
	Dirty     bool
	Saved     Baseline
	editsHash *[sha256.Size]byte
}

// Baseline tracks both authored YAML (including comments) and the
// meaning of visual edits, which can change without rewriting the documents.
type Baseline struct {
	Documents profile.Customization
	Counts    [3]Count // Rules, nodes, and groups, in workspace order.
	editsHash *[sha256.Size]byte
}

func (s Session) Load(ctx context.Context, id string) (Session, error) {
	return s.persisted(s.store.GetProfileCustomization(ctx, id))
}

func (s Session) Save(ctx context.Context, draft app.ProfileCustomization) (Session, error) {
	return s.persisted(s.store.SaveProfileCustomization(ctx, draft))
}

func (s Session) persisted(draft app.ProfileCustomization, err error) (Session, error) {
	if err != nil {
		return s, err
	}
	s.Draft, s.Dirty = draft, false
	s.editsHash = customizationEditsHash(draft.Edits)
	s.Saved = Baseline{Documents: draft.Documents, Counts: overrideCounts(draft.Documents), editsHash: s.editsHash}
	return s, nil
}

func (s Session) Preview(ctx context.Context, draft app.ProfileCustomization) (Session, error) {
	next, err := s.store.PreviewProfileCustomization(ctx, draft)
	if err != nil {
		return s, err
	}
	s.Draft = next
	s.editsHash = customizationEditsHash(next.Edits)
	// Without a canonical image, never hide a pending edit.
	s.Dirty = s.Saved.Documents != next.Documents || s.Saved.editsHash == nil || s.editsHash == nil || *s.Saved.editsHash != *s.editsHash
	return s, nil
}

func (s *Session) canSave(unstagedYAML bool) bool {
	return s.Draft.Token != "" && (unstagedYAML || s.Dirty && s.Draft.BuildError == nil)
}

func (s *Session) changedSince(start *Session) bool {
	if start == nil {
		return s.Dirty
	}
	if s.Draft.Documents != start.Draft.Documents {
		return true
	}
	if s.editsHash == start.editsHash {
		return false
	}
	return s.editsHash == nil || start.editsHash == nil || *s.editsHash != *start.editsHash
}

func customizationEditsHash(edits mihomo.ConfigEdits) *[sha256.Size]byte {
	h := sha256.New()
	write := func(raw []byte, err error) bool {
		if err != nil {
			return false
		}
		h.Write(raw)
		// Canonical YAML escapes NULs; this delimiter cannot alias content.
		h.Write([]byte{0})
		return true
	}
	if !write(mihomo.EncodeRuleEditorYAML(edits.Rules)) ||
		!write(mihomo.EncodeOutboundEditorYAML(edits.Proxies)) ||
		!write(mihomo.EncodeOutboundEditorYAML(edits.Groups)) {
		return nil
	}
	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	return &sum
}
