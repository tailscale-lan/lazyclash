package overrides

import "testing"

func TestOverrideWorkspaceReplacesPeersAndRestoresLocalFocus(t *testing.T) {
	w := NewWorkspace(nil, "hub", "preview")
	w.Draft.Token = "loaded"
	if !w.selectDetail(1, "profile", "profile-row", "back") || !w.Scope() || w.RailVisible(false) || !w.RailVisible(true) {
		t.Fatal("the profile pane should show its rail only in a wide window")
	}
	w.Page.Top = 8
	if !w.selectDetail(2, "rules", "rules-row", "edit") || w.Depth() != 1 || w.PreviewKind() != "rules" || w.Page.Top != 0 {
		t.Fatal("switching panes stacked siblings or retained unrelated scroll position")
	}
	w.Back()
	if w.Page != (Page{Name: "hub", Selected: 2, Focus: "rules-row"}) || w.Depth() != 0 {
		t.Fatal("Back did not return to the right rail item")
	}
	w.Open("preview", "diff")
	w.Back()
	if w.PreviewFocus != "diff" || !w.AggregatePreview(true) || w.AggregatePreview(false) {
		t.Fatal("the narrow preview lost its last focus or changed the wide layout")
	}
}

func TestOverrideWorkspaceRestoresOrCommitsNestedDraft(t *testing.T) {
	w := NewWorkspace(overrideStoreFixture{}, "hub", "preview")
	w.Draft.Token = "original"
	w.Dirty = true
	w.Draft.Documents.Rules = "# unsaved parent"
	w.selectDetail(2, "groups", "groups-row", "edit")
	w.Page.Top = 15
	parent := w
	w.Open("groups", "list")
	if w.EditorChanged() || w.Direct {
		t.Fatal("the parent draft was counted as a new editor change")
	}
	w.Editor.Mode, w.Editor.yamlDirty = YAMLMode, true
	if !w.EditorChanged() {
		t.Fatal("unstaged YAML must require confirmation")
	}
	w.Editor.Mode, w.Editor.yamlDirty = FormMode, false
	w.Draft.Documents.Groups = "# unsaved groups"
	w.Open("confirm", "cancel")
	if !w.ParentIsEditor() || w.category() != "groups" || !w.EditorChanged() {
		t.Fatal("confirmation lost the active editor or its draft")
	}
	w.Back()
	if !w.FinishEditor(false) || w.Page != parent.Page || w.Draft.Documents != parent.Draft.Documents || !w.Dirty {
		t.Fatal("discard lost the parent's scroll position, focus or pending edits")
	}
	w.Open("groups", "list")
	w.Draft.Token = "saved"
	w.Dirty = false
	if !w.FinishEditor(true) || w.Page != parent.Page || w.Draft.Token != "saved" || w.Dirty {
		t.Fatal("saving restored an obsolete checkpoint")
	}
	if parent.Draft.Token != "original" || parent.Depth() != 1 {
		t.Fatal("a child transition modified the previous workspace")
	}
	direct := NewWorkspace(nil, "rules", "list")
	if !direct.Direct || direct.FinishEditor(false) {
		t.Fatal("a direct editor must not manufacture a parent")
	}
}
