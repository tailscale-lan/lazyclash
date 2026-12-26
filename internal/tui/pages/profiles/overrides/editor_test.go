package overrides

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const editorSource = `proxies:
  - {name: East, type: socks5, server: 192.0.2.1, port: 1080}
proxy-groups:
  - {name: Route, type: select, proxies: [East]}
rules: ['MATCH,DIRECT']
`

func pasteField(t *testing.T, v *View, id, value string) {
	t.Helper()
	v.FocusEditor(id)
	v.Focus = id
	if _, changed, problem := v.EditInput(tea.PasteMsg{Content: value}); !changed || problem != "" {
		t.Fatalf("field %s did not accept input: %q", id, problem)
	}
}

func editorSurface(width, height int) widget.Surface {
	return widget.NewSurface(layout.Region{W: width, H: height}, width, height, theme.ModalBackground, false)
}

func TestEditorPreviewCommitsOnlyTheAcceptedAddition(t *testing.T) {
	for _, tc := range []struct{ page, field, input string }{
		{"rules", RuleContentID, "new.example.invalid"},
		{"proxies", LinksID, "socks5://192.0.2.2:1080#North"},
		{"groups", GroupNameID, "Fallback"},
	} {
		t.Run(tc.page, func(t *testing.T) {
			v := editorView(t, tc.page, editorSource, mihomo.ConfigEdits{})
			if v.AddReady() {
				t.Fatal("empty field enabled Add")
			}
			pasteField(t, &v, tc.field, tc.input)
			if tc.page == "groups" {
				if v.AddReady() || v.MemberAction(MembersID) != memberQueryID {
					t.Fatal("a group needs a member")
				}
				pasteField(t, &v, memberQueryID, "east")
				v.FocusEditor(MemberRowsID)
				v.Focus = v.Page.Focus
				if v.FocusTarget() != MemberPrefix+"East" {
					t.Fatal("filtered member lost its original name")
				}
				picker := v.FormBlock(42, 20, true)
				if _, ok := layout.Find(picker.Targets, MemberPrefix+"East"); !ok {
					t.Fatal("missing filtered member")
				}
				v.MemberAction(MemberPrefix + "East")
				v.MemberAction(MemberDoneID)
			}
			field, value := v.AdditionInput()
			if !v.AddReady() || field != tc.field || value != tc.input {
				t.Fatalf("invalid addition from field %q", field)
			}
			for _, wide := range []bool{false, true} {
				hits := v.PaintEditor(editorSurface(94, 23), 0, 0, 94, 23, wide)
				for _, id := range []string{tc.field, PrependID, AppendID, FilterID} {
					if _, ok := layout.Find(hits, id); !ok || !slices.Contains(v.EditorFocus(hits), id) {
						t.Errorf("wide=%t: missing field or focus %s", wide, id)
					}
				}
			}
			for _, accept := range []bool{false, true} {
				edits, changed, err := v.Add(value, false)
				if err != nil || !changed {
					t.Fatal("no preview submitted", err)
				}
				if !accept {
					v.Editor.RejectPreview()
					if v.AcceptPreview() != "" || !v.AddReady() || v.Page.Selected != 0 || v.RowCount() != 1 {
						t.Fatal("rejected preview changed the selection or input")
					}
					continue
				}
				next := editorView(t, tc.page, editorSource, edits)
				v.Draft = next.Draft
				if id := v.AcceptPreview(); id != ListID || v.Page.Selected != 1 || v.Page.Top != 1 || v.RowCount() != 2 {
					t.Fatalf("failed to select accepted row: %s %+v", id, v.Page)
				}
				if tc.page == "proxies" && v.Editor.Area(LinksID).Value() != "" {
					t.Fatal("accepted links remained pending")
				}
			}
		})
	}
}

func TestEditorRejectsStaleTargetsAndUnavailableChoices(t *testing.T) {
	v := ruleView(t, 8)
	pasteField(t, &v, FilterID, "rule-08")
	if v.Page.Selected != 7 {
		t.Fatal("filter selected the wrong source row")
	}
	for _, idx := range []int{-1, 0, 10} {
		if _, _, changed := v.ApplyRow("remove", idx); changed {
			t.Fatalf("removed invisible row %d", idx)
		}
	}
	if _, focus, changed := v.ApplyRow("relocate", 7); !changed || focus != ListID {
		t.Fatal("visible, movable rule was rejected")
	}
	v.Editor.RejectPreview()
	v.FilterAction(FilterClearID)
	v.MoveSelection("pgdown", 1)
	if v.Page.Selected != 5 {
		t.Fatal("clearing filter did not reset navigation")
	}
	v.ApplyChoice(PolicyID, "now missing")
	if v.Editor.Target != "DIRECT" {
		t.Fatal("accepted selection from a stale menu")
	}
	v.ApplyChoice(RuleTypeID, "GEOIP")
	if choice, ok := v.Selector(RuleTypeID); !ok || choice.Value != "GEOIP" || len(choice.Items) == 0 {
		t.Fatal("missing active selector")
	}
	v.FilterAction(FilterRegexID)
	pasteField(t, &v, FilterID, "[")
	if rows := v.matches(); rows.err == nil || rows.count != 0 || len(listRows(v.List(48, 16, true))) != 0 {
		t.Fatal("invalid regex exposed old rows")
	}
	if _, changed, problem := v.EditInput(tea.PasteMsg{Content: strings.Repeat("x", pasteLimit+1)}); changed || problem == "" || v.Editor.filter.Value() != "[" {
		t.Fatal("oversize paste partially applied")
	}
}

func TestReferencedOutboundIsReadOnlyDuringDeletion(t *testing.T) {
	v := editorView(t, "proxies", editorSource, mihomo.ConfigEdits{})
	if _, id, changed := v.ApplyRow("remove", 0); id != ReferencesID || changed || v.Dirty {
		t.Fatalf("reference did not block removal: %q", id)
	}
	title, body := v.References()
	if !strings.Contains(title, "East") || !strings.Contains(body, "Route") || !strings.Contains(v.DeleteWarning(), "1") {
		t.Fatalf("missing reference: %q %q", title, body)
	}
	if buttons := v.Buttons(); len(buttons) != 3 || buttons[0].ID != ReferencesID || buttons[1].ID != BackID || !buttons[2].Options.Disabled {
		t.Fatalf("wrong footer: %+v", buttons)
	}
	v.Saving = true
	if buttons := v.Buttons(); len(buttons) != 2 || !buttons[0].Options.Disabled || !buttons[1].Options.Disabled {
		t.Fatal("submitted editor offered another action")
	}
}

func TestEditorYAMLRetainsLineEndingsAndPendingMode(t *testing.T) {
	v := editorView(t, "rules", editorSource, mihomo.ConfigEdits{})
	v.Draft.Documents.Rules = "# mine\r\nprepend: []\r\n"
	id, err := v.SwitchMode(YAMLMode)
	if err != nil || id != YAMLTextID || strings.Contains(v.Editor.YAML.Value(), "\r") || v.HasUnstagedYAML() {
		t.Fatal("invalid loaded YAML mode", err)
	}
	pasteField(t, &v, id, "# another\n")
	if !v.HasUnstagedYAML() || v.HasChoice(RuleTypeID) || v.AddReady() {
		t.Fatal("YAML edit left the visual form actionable")
	}
	hits := v.PaintEditor(editorSurface(60, 12), 0, 0, 60, 12, true)
	if _, ok := layout.Find(hits, YAMLTextID); !ok {
		t.Fatal("YAML editor lost its text target")
	}
	for _, accepted := range []bool{false, true} {
		draft, err := v.SubmitYAML(true)
		if err != nil || !strings.Contains(draft.YAMLText, "# another\r\n# mine\r\n") {
			t.Fatalf("lost authored lines: %q %v", draft.YAMLText, err)
		}
		if !accepted {
			v.Editor.RejectPreview()
			if v.AcceptPreview() != "" || v.Editor.Mode != YAMLMode || !v.HasUnstagedYAML() {
				t.Fatal("failed preview accepted the mode switch")
			}
		} else if v.AcceptPreview() != RuleTypeID || v.Editor.Mode != FormMode || v.HasUnstagedYAML() {
			t.Fatal("accepted preview left the input pending")
		}
	}
}

func savedWorkspace() View {
	w := NewWorkspace(nil, "hub", RailPreview)
	w.Draft = app.ProfileCustomization{Token: "loaded", Source: []byte("mode: rule\n"), Effective: []byte("mode: direct\n"), HasProfileOverride: true, ProfileOverride: []byte("dns: {}\n")}
	w.Saved.Documents.Rules = "# saved\n"
	w.Draft.Documents.Rules = "# unsaved\n"
	return View{Workspace: &w, Locale: i18n.New(i18n.English), Wide: true}
}
func TestWorkspaceRailShowsSavedContentInEachScope(t *testing.T) {
	v := savedWorkspace()
	w := v.Workspace
	for _, step := range []struct{ key, page string }{{"down", "profile"}, {"down", "delta-rules"}, {"right", "delta-proxies"}, {"j", "delta-groups"}, {"end", "delta-groups"}, {"home", "hub"}} {
		if !v.MoveRail(step.key, true) || v.Page.Name != step.page || v.Depth() > 1 {
			t.Fatalf("%s stacked or activated another scope: %+v", step.key, v.Page)
		}
		v.Focus = v.Page.Focus
		block := v.Rail(32, 16)
		if _, ok := layout.Find(block.Targets, v.Focus); !ok {
			t.Fatalf("focus %q absent from rail", v.Focus)
		}
		if step.page == "hub" {
			continue
		}
		hits := v.PaintPreview(editorSurface(54, 14), 0, 0, 54, 14)
		_, raw, ok := v.Document()
		_, painted := layout.Find(hits, DocumentID)
		if painted != ok || step.page == "profile" && !bytes.Equal(raw, w.Draft.ProfileOverride) || step.page == "delta-rules" && string(raw) != "# saved\n" {
			t.Fatalf("%s displayed the wrong saved content", step.page)
		}
	}
}
func TestWorkspacePreviewKeepsOriginalAndEffectiveDocumentsSeparate(t *testing.T) {
	v := savedWorkspace()
	w := v.Workspace
	w.Page.Focus = PreviewPrefix + "source"
	if !w.MoveRail("end", true) || w.Page.Focus != PreviewPrefix+PreviewTabs[len(PreviewTabs)-1] {
		t.Fatal("preview tabs lost their endpoint")
	}
	for _, tab := range PreviewTabs {
		w.PreviewTab = tab
		w.Inline.Stale = true
		if tab == "diagnostics" {
			w.Draft.View.Notices = []mihomo.EditNotice{{Path: "rules", Code: "diagnostic.edits.afterMatch"}}
			if !strings.Contains(v.Diagnostics(), "rules") {
				t.Fatal("diagnostics omitted notice path")
			}
		}
		if tab == "diff" {
			if _, _, _, available := v.DiffInputs(); available {
				t.Fatal("pending baseline appeared ready")
			}
			v.LocalDiff = LocalDiff{Ready: true, Err: errors.New("read failed")}
			if _, _, err, available := v.DiffInputs(); err == nil || available {
				t.Fatal("failed baseline appeared ready")
			}
			v.LocalDiff = LocalDiff{Ready: true, Before: []byte("mode: global\n")}
			for _, full := range []bool{false, true} {
				w.FullDiff = full
				before, after, err, available := v.DiffInputs()
				if !available || err != nil || bytes.Equal(before, w.Draft.Source) != full || !bytes.Equal(after, w.Draft.Effective) || v.ExpandLabel() == "" {
					t.Fatalf("wrong diff scope: full=%t", full)
				}
			}
		}
		hits := v.PaintPreview(editorSurface(62, 14), 0, 0, 62, 14)
		for _, id := range []string{PreviewPrefix + tab, DocumentID} {
			if _, ok := layout.Find(hits, id); !ok {
				t.Fatalf("missing %s on tab %s", id, tab)
			}
		}
	}
	w.PreviewTab = "source"
	w.Draft.Source = bytes.Repeat([]byte("x"), document.PreviewLimit+1)
	if v.ExpandLabel() == "" {
		t.Fatal("oversized source lost its full-document action")
	}
}
func TestWorkspaceGlobalDeleteDefaultsToBackAndInvalidatesParent(t *testing.T) {
	v := savedWorkspace()
	w := v.Workspace
	w.Open(GlobalPage, BackID)
	if len(v.Buttons()) != 1 {
		t.Fatal("loading global scope allowed writes")
	}
	w.Global = &app.ProfileDocument{Bytes: []byte("dns: {}\n"), OverrideEnabled: true}
	if buttons := v.Buttons(); len(buttons) != 4 || buttons[1].ID != ToggleID || buttons[2].ID != DeleteID || buttons[3].ID != EditID {
		t.Fatal("global override actions out of order")
	}
	w.Confirmation = "delete"
	w.Open("confirm", BackID)
	if buttons := v.Buttons(); buttons[0].ID != BackID || buttons[1].Options.Kind != widget.ButtonDangerConfirm {
		t.Fatal("delete confirmation lost its safe first action")
	}
	w.Back()
	w.Back()
	if w.Page.Name != "hub" || !w.Inline.Stale {
		t.Fatal("parent preview was not invalidated after global edit")
	}

}
