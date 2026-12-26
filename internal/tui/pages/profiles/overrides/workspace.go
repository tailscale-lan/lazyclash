// Package overrides manages subscription configuration drafts and nested editors.
package overrides

import (
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

const GlobalPage = "global-manager"

// Page keeps selection, scroll position and focus together when a
// nested editor, confirmation or preview temporarily covers the current page.
type Page struct {
	Name          string
	Selected, Top int
	Focus         string
}

// Workspace owns local navigation and the draft accepted by the UI.
// Workers only receive a Session snapshot, never the navigation stack.
type Workspace struct {
	Session
	*Widgets
	Global                   *app.ProfileDocument
	railTop                  int
	Page                     Page
	history                  []Page
	checkpoint               *Session
	Direct, FullDiff         bool
	PreviewTab, PreviewFocus string
	Operation, Confirmation  string
}

func NewWorkspace(store Store, page, focus string) Workspace {
	return Workspace{
		Session:    Session{store: store},
		Widgets:    &Widgets{},
		Page:       Page{Name: page, Focus: focus},
		Direct:     isIncrementalPage(page),
		PreviewTab: "effective",
	}
}

func isIncrementalPage(name string) bool {
	switch name {
	case "rules", "proxies", "groups":
		return true
	}
	return false
}

func (w *Workspace) IncrementalPage() bool { return isIncrementalPage(w.Page.Name) }

func (w *Workspace) PreviewKind() string {
	if kind, ok := strings.CutPrefix(w.Page.Name, "delta-"); ok && isIncrementalPage(kind) {
		return kind
	}
	return ""
}

func (w *Workspace) IncrementalPreview() bool { return w.PreviewKind() != "" }

func (w *Workspace) SavedIncrementalYAML() string { return w.Saved.yaml(w.PreviewKind()) }

func (w *Workspace) AggregatePreview(wide bool) bool {
	return w.Page.Name == "preview" || wide && w.Page.Name == "hub"
}

func (w *Workspace) WorkspacePage() bool {
	switch w.Page.Name {
	case "hub", "preview", "profile":
		return true
	default:
		return w.IncrementalPreview()
	}
}

func (w *Workspace) Scope() bool {
	return w.Page.Name == "profile" || w.Page.Name == GlobalPage
}

func (w *Workspace) RailVisible(wide bool) bool {
	return w.Draft.Token != "" && (w.Page.Name == "hub" || wide && w.WorkspacePage())
}

func (w *Workspace) Depth() int { return len(w.history) }

func (w *Workspace) ParentIsEditor() bool {
	return len(w.history) > 0 && isIncrementalPage(w.history[len(w.history)-1].Name)
}

func (w *Workspace) Open(name, focus string) {
	if name == GlobalPage {
		current := w.Inline
		w.parent = &current
	}
	if isIncrementalPage(name) && w.PreviewKind() == name {
		start := w.Session
		w.checkpoint = &start
	}
	w.history = append(slices.Clone(w.history), w.Page)
	w.Page = Page{Name: name, Focus: focus}
}

func (w *Workspace) Back() {
	if len(w.history) == 0 {
		return
	}
	if w.Page.Name == GlobalPage && w.parent != nil {
		// The local diff may have completed while its parent was hidden.
		w.Inline, w.parent = *w.parent, nil
		w.Inline.Stale = true
	}
	if w.Page.Name == "preview" {
		w.PreviewFocus = w.Page.Focus
	}
	if w.Page.Name == "input" {
		w.Operation = ""
	}
	w.Page = w.history[len(w.history)-1]
	w.history = w.history[:len(w.history)-1]
}

// selectDetail replaces a sibling pane, leaving a single hub entry behind.
func (w *Workspace) selectDetail(index int, name, parentFocus, detailFocus string) bool {
	if index < 0 || w.Page.Name != "hub" && (len(w.history) != 1 || w.history[0].Name != "hub") {
		return false
	}
	if isIncrementalPage(name) {
		name = "delta-" + name
	}
	if w.Page.Name == name {
		return false
	}
	if w.Page.Name != "hub" {
		w.Back()
	}
	w.Page.Selected, w.Page.Focus = index, parentFocus
	w.Open(name, detailFocus)
	return true
}

func (w *Workspace) BackToList() {
	for len(w.history) > 0 && (w.Page.Name == "input" || w.Page.Name == "rule-placement") {
		w.Back()
	}
}

func (w *Workspace) category() string {
	for i := len(w.history) - 1; i >= 0; i-- {
		if name := w.history[i].Name; isIncrementalPage(name) {
			return name
		}
	}
	return w.Page.Name
}

func (w *Workspace) Rules() []mihomo.RuleRow { return w.Draft.View.RuleEditorRows }

func (w *Workspace) Outbounds() []mihomo.OutboundRow { return w.outboundRows(w.category()) }

func (w *Workspace) EditorChanged() bool {
	return w.HasUnstagedYAML() || w.changedSince(w.checkpoint) || w.Widgets != nil && w.Editor.HasUnaddedInput()
}

func (w *Workspace) CanSave() bool {
	return w.Session.canSave(w.HasUnstagedYAML())
}

// FinishEditor returns to the captured preview, retaining the committed
// session on save or restoring its parent on discard. A direct editor has no
// parent to resume, so its caller should close the dialog instead.
func (w *Workspace) FinishEditor(saved bool) bool {
	if w.checkpoint == nil || !w.IncrementalPage() {
		return false
	}
	if !saved {
		w.Session = *w.checkpoint
	}
	w.checkpoint = nil
	w.Editor = Editor{}
	w.Back()
	return true
}

func (c *Workspace) Override(global bool) (raw []byte, present, enabled bool) {
	if global {
		if c.Page.Name == GlobalPage {
			if c.Global == nil {
				return nil, false, false
			}
			return c.Global.Bytes, len(c.Global.Bytes) != 0, c.Global.OverrideEnabled
		}
		return c.Draft.GlobalOverride, c.Draft.HasGlobalOverride, c.Draft.GlobalOverrideEnabled
	}
	return c.Draft.ProfileOverride, c.Draft.HasProfileOverride, c.Draft.ProfileOverrideEnabled
}

func (c *Workspace) diagnosticCount() int {
	count := len(c.Draft.View.Notices) + len(c.Draft.View.Managed)
	if c.Draft.BuildError != nil {
		count++
	}
	return count
}
