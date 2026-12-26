package tui

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

type overrideEditFixtureBackend struct {
	*customizationFixtureBackend
	source  string
	writes  int
	docID   string
	written []byte
	err     error
}

func (b *overrideEditFixtureBackend) GetProfileDocument(ctx context.Context, id string, kind app.ProfileDocumentKind) (app.ProfileDocument, error) {
	if kind != app.ProfileOverrides {
		return b.customizationFixtureBackend.GetProfileDocument(ctx, id, kind)
	}
	raw, enabled := b.saved.ProfileOverride, b.saved.ProfileOverrideEnabled
	if id == "" {
		raw, enabled = b.saved.GlobalOverride, b.saved.GlobalOverrideEnabled
	}
	// Even if a backend passes a local path, an override's external handoff
	// must never open that file. Test against an independent sentinel.
	return app.ProfileDocument{ID: id, Kind: kind, LocalPath: b.source, Bytes: raw, OverrideEnabled: enabled}, ctx.Err()
}

func (b *overrideEditFixtureBackend) WriteProfileDocument(_ context.Context, doc app.ProfileDocument, raw []byte) error {
	b.writes++
	b.docID, b.written = doc.ID, bytes.Clone(raw)
	if b.err != nil {
		return b.err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = nil
	}
	present := len(raw) != 0
	if doc.ID == "" {
		b.saved.GlobalOverrideEnabled = present && (!b.saved.HasGlobalOverride || b.saved.GlobalOverrideEnabled)
		b.saved.GlobalOverride, b.saved.HasGlobalOverride = raw, present
	} else {
		b.saved.ProfileOverrideEnabled = present && (!b.saved.HasProfileOverride || b.saved.ProfileOverrideEnabled)
		b.saved.ProfileOverride, b.saved.HasProfileOverride = raw, present
	}
	return nil
}

func openOverrideEditFixture(t *testing.T, global bool, raw string) (Model, *overrideEditFixtureBackend) {
	t.Helper()
	m, base := customizationFixtureModel(t)
	b := &overrideEditFixtureBackend{customizationFixtureBackend: base, source: filepath.Join(t.TempDir(), "never-edit.yaml")}
	testutil.NoError(t, os.WriteFile(b.source, []byte("sentinel\n"), 0600))
	m.backend, m.editorPreference = b, "true"
	m.locale = i18n.New(i18n.Chinese)
	m, _ = update(m, tea.WindowSizeMsg{Width: 118, Height: 32})
	if global {
		b.saved.GlobalOverride, b.saved.HasGlobalOverride = []byte(raw), raw != ""
		m.finishCustomization(t, m.openGlobalOverride())
	} else {
		b.saved.ProfileOverride, b.saved.HasProfileOverride = []byte(raw), raw != ""
		m.finishCustomization(t, m.openProfileCustomization(base.snapshot.Applied, "profile.0"))
		m, _ = click(m, findTarget(t, m, overrides.RowID(overrides.ProfileItem)))
	}
	m, cmd := clickTarget(t, m, overrides.EditID)
	opened, ok := profileJobMessage(t, cmd).(profileEditorOpenedMsg)
	if !ok || opened.err != nil || opened.state.inline == nil || opened.state.tempDir != "" {
		t.Fatalf("opening the override should load inline without preparing an external file: %+v", opened)
	}
	m, _ = update(m, opened)
	return m, b
}

func editOverrideExternallyForTest(t *testing.T, m Model, draft, external string, failed bool) Model {
	t.Helper()
	m, cmd := clickTarget(t, m, profileEditorExternal)
	prepared, ok := profileJobMessage(t, cmd).(overrideEditorPreparedMsg)
	if !ok || prepared.err != nil || prepared.temp.tempDir == "" {
		t.Fatalf("expected the explicit external handoff to prepare a private draft: %+v", prepared)
	}
	got, err := os.ReadFile(prepared.temp.path)
	if err != nil || string(got) != draft || prepared.temp.path == m.profileDialogs.editor.document.LocalPath {
		t.Fatal("external editor did not receive a copy of the current draft", err)
	}
	mode, err := os.Stat(prepared.temp.path)
	if err != nil || mode.Mode().Perm() != 0600 {
		t.Fatal("external draft is not private")
	}
	m, cmd = update(m, prepared)
	if cmd == nil || !m.busy || m.job != "profile.document.edit" {
		t.Fatal("explicit external action didn't invoke the editor")
	}
	// Exercise the real result and cleanup code without starting an editor
	// in a unit test. The terminal fixture covers tea.ExecProcess itself.
	testutil.NoError(t, os.WriteFile(prepared.temp.path, []byte(external), 0600))
	exited := readEditorOutput(m.id, prepared.temp.path)
	if failed {
		exited.err = errors.New("fixture editor failed")
	}
	m, _ = update(m, exited)
	if _, err := os.Lstat(prepared.temp.tempDir); !os.IsNotExist(err) {
		t.Fatal("returned external working copy was not removed:", err)
	}
	if m.form != "profile-document" || m.busy || m.profileDialogs.editor.inline == nil {
		t.Fatal("external editor did not return to the same unsaved inline editor")
	}
	return m
}

func TestInlineYAMLOverrideExternalDraftAndValidatedSave(t *testing.T) {
	for _, global := range []bool{false, true} {
		name, id := "subscription", "p-stable-profile-id"
		title := "订阅 YAML 覆写"
		if global {
			name, id, title = "global", "", "全局 YAML 覆写"
		}
		t.Run(name, func(t *testing.T) {
			m, b := openOverrideEditFixture(t, global, "")
			if !strings.Contains(ansi.Strip(m.View().Content), title) {
				t.Fatal("editor title did not identify the scope")
			}
			if hasAction(m.targets, profileEditorSave) || b.writes != 0 {
				t.Fatal("opening an empty document unexpectedly created it")
			}
			const draft = "log-level: debug\n"
			const external = "log-level: info\r\n"
			m = replaceInlineProfileText(m, draft)
			m = editOverrideExternallyForTest(t, m, draft, draft, false)
			m = editOverrideExternallyForTest(t, m, draft, "unsafe failed draft", true)
			if m.failure == "" || !m.profileDialogs.editor.inline.dirty || b.writes != 0 {
				t.Fatal("external failure discarded the dirty draft or attempted a save")
			}
			m = editOverrideExternallyForTest(t, m, draft, external, false)
			if string(m.profileDialogs.editor.inline.draftBytes()) != external || b.writes != 0 {
				t.Fatal("external output was auto-saved or changed line endings")
			}
			m, _ = update(m, tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
			if string(m.profileDialogs.editor.inline.draftBytes()) != draft {
				t.Fatal("undo didn't restore the previous draft")
			}
			m = editOverrideExternallyForTest(t, m, draft, external, false)
			b.err = errors.New("fixture YAML validation failure")
			m, cmd := update(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
			m, _ = update(m, profileJobResult(t, cmd))
			if m.failure == "" || !m.profileDialogs.editor.inline.dirty || b.writes != 1 {
				t.Fatal("failed save didn't leave the same draft ready to retry")
			}
			b.err = nil
			m, cmd = clickTarget(t, m, profileEditorSave)
			m, reload := update(m, profileJobResult(t, cmd))
			if m.form != customizationForm || m.profileDialogs.customization.Page.Focus != overrides.EditID ||
				b.writes != 2 || b.docID != id || string(b.written) != external {
				t.Fatal("explicit Save didn't submit the complete draft to the right scope")
			}
			m.finishCustomization(t, reload)
			if hasAction(m.targets, profileEditorExternal) {
				t.Fatal("a saved override preview exposed the draft's edit tool")
			}
			if !strings.Contains(ansi.Strip(m.View().Content), "log-level: info") {
				t.Fatal("return pane was not refreshed from saved YAML")
			}
			if bytes, err := os.ReadFile(b.source); err != nil || string(bytes) != "sentinel\n" {
				t.Fatal("override editing modified the subscribed source")
			}
		})
	}
}

func TestLongOverrideUsesManualExternalPreviewAndExplicitSave(t *testing.T) {
	long := "log-level: info\n" + strings.Repeat("# long fixture line\n", document.MaxLines)
	m, b := openOverrideEditFixture(t, false, long)
	e := m.profileDialogs.editor.inline
	if e.area != nil || e.preview == nil || m.busy || e.dirty || b.writes != 0 ||
		hasAction(m.targets, profileEditorSave) || !hasAction(m.targets, profileEditorExternal) || !hasAction(m.targets, profileEditorPreview) {
		t.Fatal("long YAML didn't open a read-only preview with a manual external edit")
	}
	external := findTarget(t, m, profileEditorExternal)
	if external.X >= findTarget(t, m, profileEditorCancel).X ||
		external.Tooltip.MessageKey != "profile_menu.edit_config_external" ||
		hasAction(m.targets, yamlToolZoom) || hasAction(m.targets, yamlToolPaste) || hasAction(m.targets, yamlToolFormat) {
		t.Fatal("the long editable draft should offer only one left-side tool: external edit")
	}
	m, _ = update(m, special(tea.KeyTab))
	if m.profileDialogs.editor.inline.focus != profileEditorExternal {
		t.Fatal("Tab from the long draft preview did not reach external edit first")
	}
	edited := strings.Replace(long, "log-level: info", "log-level: debug", 1)
	m = editOverrideExternallyForTest(t, m, long, edited, false)
	if e = m.profileDialogs.editor.inline; e.area != nil || e.preview == nil || !e.dirty || b.writes != 0 {
		t.Fatal("return should preview the edited long draft without saving")
	}
	m, cmd := clickTarget(t, m, profileEditorSave)
	m, reload := update(m, profileJobResult(t, cmd))
	if b.writes != 1 || string(b.written) != edited {
		t.Fatal("Save read from the preview rather than the full draft")
	}
	m.finishCustomization(t, reload)
	if m.form != customizationForm {
		t.Fatal("long draft did not return to the current scope")
	}
}

func TestCancelOverrideAfterExternalImportNeverWrites(t *testing.T) {
	m, b := openOverrideEditFixture(t, false, "log-level: info\n")
	m = editOverrideExternallyForTest(t, m, "log-level: info\n", "log-level: debug\n", false)
	m, _ = clickTarget(t, m, profileEditorCancel)
	m, _ = clickTarget(t, m, profileEditorDiscard)
	if m.form != customizationForm || m.profileDialogs.customization.Page.Focus != overrides.EditID ||
		b.writes != 0 || string(b.saved.ProfileOverride) != "log-level: info\n" {
		t.Fatal("discard did not return without persisting the imported draft")
	}
}

func TestOverrideExternalGlyphFollowsSharedYAMLTools(t *testing.T) {
	for _, tc := range []struct {
		name          string
		global        bool
		width, height int
	}{
		{"wide subscription", false, 118, 32},
		{"wide global", true, 118, 32},
		{"narrow subscription", false, 24, 9},
		{"narrow global", true, 24, 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, backend := openOverrideEditFixture(t, tc.global, "mode: rule\n")
			m = replaceInlineProfileText(m, "mode: global\n")
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			ids := []string{yamlToolPaste, yamlToolFormat, profileEditorExternal}
			if tc.width > 24 {
				ids = append([]string{yamlToolZoom}, ids...)
			}
			ext := findTarget(t, m, profileEditorExternal)
			cancel, save := findTarget(t, m, profileEditorCancel), findTarget(t, m, profileEditorSave)
			if ext.Y > cancel.Y || ext.Y == cancel.Y && ext.X+ext.W > cancel.X || cancel.Y > save.Y ||
				cancel.Y == save.Y && cancel.X >= save.X {
				t.Fatalf("external tool or right-side actions are out of order: %+v %+v %+v", ext, cancel, save)
			}
			if ext.Tooltip.MessageKey != "profile_menu.edit_config_external" || !ext.Tooltip.OnFocus ||
				!strings.Contains(ansi.Strip(layout.Slice(strings.Split(m.screen, "\n")[ext.Y], ext.X, ext.X+ext.W)), "⍈") {
				t.Fatal("external edit needs one glyph inside the shared tooltip hitbox")
			}
			lastX := -1
			for _, id := range ids {
				hit := findTarget(t, m, id)
				if hit.X <= lastX || hit.Y != ext.Y || hit.H != 1 || hit.W != ext.W {
					t.Fatalf("tool %s no longer shares the same compact row: %+v", id, hit)
				}
				lastX = hit.X
				m, _ = update(m, special(tea.KeyTab))
				if got := m.profileDialogs.editor.inline.focus; got != id {
					t.Fatalf("Tab skipped %s and focused %s", id, got)
				}
			}
			m = finishFocusTooltip(t, m)
			if m.tooltip.open != profileEditorExternal || m.tooltipFocus() != profileEditorExternal ||
				!strings.Contains(ansi.Strip(m.screen), "外部编辑") || m.tooltip.bounds.Y+m.tooltip.bounds.H != ext.Y {
				t.Fatal("keyboard focus did not open the localized tooltip immediately above the tool")
			}
			m, _ = update(m, special(tea.KeyTab))
			if m.profileDialogs.editor.inline.focus != profileEditorCancel || m.tooltip.open != "" ||
				!strings.Contains(ansi.Strip(m.screen), m.tr("customization.dirty")) {
				t.Fatal("Tab did not close the hint, restore the unsaved text and continue to the right-side actions")
			}
			m, _ = update(m, tea.MouseMotionMsg{X: ext.X + 1, Y: ext.Y})
			m, _ = update(m, m.tooltip.generation)
			if m.tooltip.open != profileEditorExternal || !strings.Contains(ansi.Strip(m.screen), "外部编辑") ||
				m.tooltip.bounds.Y+m.tooltip.bounds.H != ext.Y {
				t.Fatal("hover did not activate the external edit tooltip immediately above the tool")
			}
			body := findTarget(t, m, profileEditorText)
			m, _ = update(m, tea.MouseMotionMsg{X: body.X, Y: body.Y})
			if m.tooltip.open != "" || !strings.Contains(ansi.Strip(m.screen), m.tr("customization.dirty")) ||
				!m.profileDialogs.editor.inline.dirty {
				t.Fatal("leaving the tooltip did not restore the unsaved status and draft")
			}
			m, cmd := click(m, ext)
			if cmd == nil || m.job != "profile.document.override-external" || backend.writes != 0 {
				t.Fatal("the glyph click should prepare only a temporary draft")
			}
			m.cancel()
		})
	}
}

func TestOverrideExternalTooltipDoesNotCoverValidationFailure(t *testing.T) {
	m, _ := openOverrideEditFixture(t, false, "mode: rule\n")
	m = replaceInlineProfileText(m, "mode: global\n")
	const failure = "Validation failed: fixture current draft was not applied"
	m.failure = failure
	m.layout()
	ext := findTarget(t, m, profileEditorExternal)
	m, _ = update(m, tea.MouseMotionMsg{X: ext.X + 1, Y: ext.Y})
	m, _ = update(m, m.tooltip.generation)
	if m.tooltip.open != profileEditorExternal || m.tooltip.bounds.Y+m.tooltip.bounds.H >= ext.Y ||
		!strings.Contains(ansi.Strip(m.screen), failure) {
		t.Fatal("validation failure should remain visible while the tooltip is open")
	}
}

func TestClearingLocalOverrideOnlyRemovesItOnExplicitSave(t *testing.T) {
	const original = "log-level: info\n"
	const removeHint = "保存后将移除此覆写"
	m, b := openOverrideEditFixture(t, false, original)
	b.saved.GlobalOverride, b.saved.HasGlobalOverride = []byte("ipv6: false\n"), true
	removeDraft := func(m Model) Model {
		m = replaceInlineProfileText(m, " \n  ")
		if e := m.profileDialogs.editor.inline; !e.dirty || !e.clearsOverride ||
			!strings.Contains(ansi.Strip(m.View().Content), removeHint) {
			t.Fatal("clearing a saved local override did not explain what Save will do")
		}
		if b.writes != 0 || string(b.saved.ProfileOverride) != original {
			t.Fatal("clearing text removed the saved override without Save")
		}
		return m
	}
	m = removeDraft(m)
	m.failure = "fixture validation failure"
	m.layout()
	if plain := ansi.Strip(m.View().Content); strings.Contains(plain, removeHint) || !strings.Contains(plain, m.failure) {
		t.Fatal("the removal hint should never replace an actionable error")
	}
	m, _ = clickTarget(t, m, profileEditorCancel)
	m, _ = clickTarget(t, m, profileEditorDiscard)
	if b.writes != 0 || string(b.saved.ProfileOverride) != original ||
		hasAction(m.targets, overrides.DeleteID) || hasAction(m.targets, overrides.ToggleID) {
		t.Fatal("Cancel did not preserve the configured override and simple preview")
	}

	m, cmd := clickTarget(t, m, overrides.EditID)
	m, _ = update(m, profileJobMessage(t, cmd))
	m = removeDraft(m)
	m, cmd = clickTarget(t, m, profileEditorSave)
	m, cmd = update(m, profileJobResult(t, cmd))
	m.finishCustomization(t, cmd)
	if b.writes != 1 || b.saved.HasProfileOverride || len(b.saved.ProfileOverride) != 0 ||
		string(b.saved.GlobalOverride) != "ipv6: false\n" ||
		!strings.Contains(ansi.Strip(m.View().Content), "未配置") || !hasAction(m.targets, overrides.EditID) {
		t.Fatal("saving the empty draft did not remove only the subscription YAML")
	}
	if source, err := os.ReadFile(b.source); err != nil || string(source) != "sentinel\n" {
		t.Fatal("saving empty override changed the original source", err)
	}
}

func TestLocalOverrideStatusKeepsDisabledDistinctFromConfigured(t *testing.T) {
	for _, width := range []int{118, 80} {
		for _, enabled := range []bool{true, false} {
			m, b := openPopulatedOverrideScopeFixture(t, i18n.Chinese, width, 24)
			c := &m.profileDialogs.customization
			c.Draft.ProfileOverrideEnabled = enabled
			m.layout()
			m, _ = click(m, findTarget(t, m, overrides.RowID(overrides.ProfileItem)))
			want := "已配置"
			if !enabled {
				want = "已停用"
			}
			lines := strings.Split(ansi.Strip(m.View().Content), "\n")
			if width >= customizationWideWidth {
				row := findTarget(t, m, overrides.RailID(false, overrides.ProfileItem))
				lines = lines[row.Y : row.Y+1]
			} else {
				doc := findTarget(t, m, overrides.DocumentID)
				lines = lines[doc.Y-1 : doc.Y]
			}
			if !strings.Contains(lines[0], want) || strings.Contains(lines[0], "⋯") || b.overrideWrites != 0 {
				t.Fatalf("width %d: truthful read-only status missing: %q", width, lines[0])
			}
			buttons := m.overrideView().Buttons()
			if got := buttons[len(buttons)-2:]; got[0].ID != overrides.CloseID || got[1].ID != overrides.EditID ||
				got[1].Label != m.tr("customization.workspace.edit_local") {
				t.Fatal("the local scope preview should only offer Close and Edit after any Back control")
			}
		}
	}
}
