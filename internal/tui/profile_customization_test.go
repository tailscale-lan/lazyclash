package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestProfileCustomizationBlocksReferencedSourceNodeAndShowsTheGroup(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	m = openWorkspaceEditorFromCard(t, m, "proxies")
	m, cmd := click(m, findTarget(t, m, overrides.OutboundActions.ID("remove", 0)))
	c := &m.profileDialogs.customization
	if cmd != nil || m.busy || c.Draft.BuildError != nil || c.Dirty || c.CanSave() || len(c.Draft.View.Proxies) != 2 {
		t.Fatal("blocked deletion must not start preview, change a clean draft, or alter Save")
	}
	if warning := m.overrideView().DeleteWarning(); warning != "Cannot delete: 1 references to node first" {
		t.Fatalf("missing reference count: %q", warning)
	}
	m, _ = clickTarget(t, m, overrides.ReferencesID)
	if m.form != "runtime-config" || !slices.Equal(m.profileDialogs.runtimeConfig.Lines, []string{"Proxy group choice · member 1"}) {
		t.Fatal("the read-only view did not show the referencing group and member")
	}
	m, _ = clickTarget(t, m, document.CloseID)
	if c = &m.profileDialogs.customization; m.form != customizationForm || c.Page.Name != "proxies" ||
		c.Page.Focus != overrides.ReferencesID || c.Dirty || backend.saveCount != 0 {
		t.Fatal("closing references did not return to the unmodified editor")
	}
}

func TestProfileCustomizationVisualEditorsHaveNoHistoryControl(t *testing.T) {
	for _, page := range []string{"rules", "proxies", "groups"} {
		t.Run(page, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			backend.saved.Edits.Rules.Remove = []string{"MATCH,DIRECT"}
			backend.saved.Edits.Proxies = []mihomo.OutboundEdit{{
				Name: "added-node", Action: mihomo.OutboundAdd, Fields: map[string]any{"type": "direct"},
			}}
			backend.saved.Edits.Groups = []mihomo.OutboundEdit{{
				Name: "added-group", Action: mihomo.OutboundAdd, Fields: map[string]any{"type": "select", "proxies": []any{"DIRECT"}},
			}}
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
			m.loadIncremental(t, backend.snapshot.Applied, page)
			findTarget(t, m, overrides.YAMLTabID)
			if strings.Contains(ansi.Strip(m.View().Content), "Review and restore changes") {
				t.Fatal("saved edits must not add a history button")
			}
		})
	}
}

func TestProfileCustomizationWorkspaceCancelRetainsParentDraft(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	m.openCustomizationMenu(t)
	parent := m.profileDialogs.customization.Draft.Edits
	const retained = "DOMAIN,retained.example,DIRECT"
	parent.Rules.Prepend = []string{retained}
	m.finishCustomization(t, m.updateCustomizationEdits(parent))
	m, _ = chooseWorkspaceEditor(t, m, "proxies")
	m, _ = clickTarget(t, m, overrides.BackID)
	if c := m.profileDialogs.customization; c.Page.Name != "delta-proxies" || !c.Dirty {
		t.Fatal("closing an untouched editor should keep the earlier workspace draft without a prompt")
	}
	m, _ = chooseWorkspaceEditor(t, m, "proxies")
	m.profileDialogs.customization.Editor.Area(overrides.LinksID).SetValue("socks5://127.0.0.1:1082#discard")
	m.layout()
	m.clickCustomization(t, overrides.PrependID)
	m, _ = clickTarget(t, m, overrides.BackID)
	if m.profileDialogs.customization.Page.Name != "confirm" {
		t.Fatal("modified workspace editor should ask before discarding")
	}
	m, _ = clickTarget(t, m, overrides.SaveID)
	if c := m.profileDialogs.customization; c.Page.Name != "delta-proxies" || !c.Dirty || !slices.Equal(c.Draft.Edits.Rules.Prepend, []string{retained}) || len(c.Draft.Edits.Proxies) != 0 {
		t.Fatal("discard should restore the earlier workspace draft only")
	}
	m, _ = chooseWorkspaceEditor(t, m, "groups")
	m.profileDialogs.customization.Editor.Input(overrides.GroupNameID).SetValue("new group")
	m.profileDialogs.customization.Editor.Members = []string{"first"}
	m.layout()
	m.clickCustomization(t, overrides.AppendID)
	m.clickCustomization(t, overrides.SaveID)
	got := backend.saved.Edits
	if backend.saveCount != 1 || m.form != customizationForm || m.profileDialogs.customization.Page.Name != "delta-groups" || !slices.Equal(got.Rules.Prepend, []string{retained}) || len(got.Groups) != 1 {
		t.Fatalf("editor Save should commit the full workspace draft and return to preview: %+v", got)
	}
}

func TestProfileCustomizationDirectSaveReportsWhenChangesApply(t *testing.T) {
	for _, tc := range []struct {
		name, state, message      string
		applied, active, reloaded bool
	}{
		{"confirmed reload", "active", "Saved and applied", true, true, true},
		{"running unchanged", "active", "Saved", true, true, false},
		{"stopped", "inactive", "Saved", true, false, false},
		{"unused", "active", "Saved", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			if !tc.applied {
				backend.snapshot.Applied = "default"
			}
			backend.snapshot.Service.Active, backend.snapshot.Service.State = tc.active, tc.state
			backend.saveReloaded = tc.reloaded
			m.adoptSnapshot(backend.snapshot)
			cmd := m.openProfileCustomizationPage("p-stable-profile-id", "profile-card", "rules")
			m.finishCustomization(t, cmd)
			if hasAction(m.targets, overrides.SaveID) {
				t.Fatal("fresh editor has an actionable Save button")
			}

			m.profileDialogs.customization.Editor.Input(overrides.RuleContentID).SetValue("save.example")
			m.layout()
			m.clickCustomization(t, overrides.PrependID)
			if backend.saveCount != 0 {
				t.Fatal("adding a rule persisted the draft")
			}

			for _, size := range []tea.WindowSizeMsg{{Width: 120, Height: 32}, {Width: 80, Height: 24}} {
				m, _ = update(m, size)
				back, save := findTarget(t, m, overrides.BackID), findTarget(t, m, overrides.SaveID)
				buttons := m.overrideView().Buttons()
				if len(buttons) != 2 || buttons[0].Label != "Cancel" || buttons[1].Label != "Save" || back.Y != save.Y || back.X >= save.X {
					t.Fatalf("width %d: unexpected action order: %v, %v", size.Width, back, save)
				}
				m.focusIncremental(overrides.BackID)
				m, _ = update(m, special(tea.KeyTab))
				if focus := m.profileDialogs.customization.Page.Focus; focus != overrides.SaveID {
					t.Fatalf("width %d: Tab focused %q, want Save", size.Width, focus)
				}
			}
			m, cmd = update(m, special(tea.KeyEnter))
			m, _ = update(m, special(tea.KeyEscape))
			if !m.busy || m.opCtx.Err() != nil || m.form != customizationForm || backend.saveCount != 0 ||
				len(m.notification.Items) != 0 || slices.ContainsFunc(m.overrideView().Buttons(), func(b widget.ButtonSpec) bool { return !b.Options.Disabled }) {
				t.Fatal("editor allowed input, dismissal or a notice before save acknowledgment")
			}
			m.finishCustomization(t, cmd)
			if m.form != "" || m.message != tc.message || len(m.notification.Items) != 1 {
				t.Fatalf("save did not close with one notice: form=%q message=%q notices=%+v", m.form, m.message, m.notification.Items)
			}
			notice := m.notification.Items[0]
			if notice.Silent || notice.Page != "profiles" || notice.Context != "" || notice.Message != tc.message {
				t.Fatalf("unexpected subscription notice: %+v", notice)
			}
			rules := backend.saved.Edits.Rules.Prepend
			if backend.saveCount != 1 || len(rules) != 1 || rules[0] != "DOMAIN,save.example,DIRECT" {
				t.Fatalf("save did not persist the staged rule exactly once: %v", rules)
			}
		})
	}
}

func TestProfileCustomizationVisualPreviewShowsMostRecentRuleAfterAdvanced(t *testing.T) {
	for _, tc := range []struct {
		name, placement string
		width, height   int
	}{
		{"wide prepend", overrides.PrependID, 120, 32},
		{"narrow append", overrides.AppendID, 80, 24},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			cmd := m.openProfileCustomizationPage("p-stable-profile-id", "profile-card", "rules")
			m.finishCustomization(t, cmd)
			m.profileDialogs.customization.Editor.Input(overrides.RuleContentID).SetValue("preview-new.example")
			m.layout()
			m.clickCustomization(t, tc.placement)
			m, _ = click(m, otherIncrementalModeTab(t, m))
			findTarget(t, m, overrides.YAMLTextID)
			c := &m.profileDialogs.customization
			if !strings.Contains(c.Editor.YAML.Value(), "DOMAIN,preview-new.example,DIRECT") {
				t.Fatal("switching to Advanced omitted the new rule from the editable YAML")
			}
			if hasAction(m.targets, overrides.RowID(c.Page.Selected)) || hasAction(m.targets, overrides.FilterID) {
				t.Fatal("the advanced editor should not contain a second list or filter")
			}
			m, _ = click(m, otherIncrementalModeTab(t, m))
			selected := m.profileDialogs.customization.Page.Selected
			findTarget(t, m, overrides.RowID(selected))
			if got := m.profileDialogs.customization.Rules()[selected].Text; got != "DOMAIN,preview-new.example,DIRECT" {
				t.Fatalf("returning to Visual should reveal the most recent edit, got %q", got)
			}
			m, _ = click(m, otherIncrementalModeTab(t, m))
			m, _ = clickTarget(t, m, overrides.BackID)
			if m.profileDialogs.customization.Page.Name != "confirm" {
				t.Fatal("Cancel in dirty Advanced should ask before discarding")
			}
			m, _ = clickTarget(t, m, overrides.SaveID)
			if backend.saveCount != 0 || m.form != "" {
				t.Fatal("canceling from Advanced did not discard changes and close the editor")
			}
		})
	}
}

func TestProfileCustomizationIncrementalDialogCentersOnResize(t *testing.T) {
	m, _ := customizationFixtureModel(t)
	m, _ = update(m, tea.ColorProfileMsg{Profile: colorprofile.ASCII})
	cmd := m.openProfileCustomizationPage("p-stable-profile-id", "profile-card", "rules")
	m.finishCustomization(t, cmd)

	for _, width := range []int{120, 210, 211} {
		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 46})
		found := false
		for _, row := range strings.Split(ansi.Strip(m.View().Content), "\n") {
			left, border, ok := strings.Cut(row, "┌")
			if !ok {
				continue
			}
			_, right, ok := strings.Cut(border, "┐")
			if !ok {
				continue
			}
			found = true
			l, r := ansi.StringWidth(left), ansi.StringWidth(right)
			if l == 0 || r < l || r-l > 1 {
				t.Fatalf("%d columns: dialog margins %d and %d are not centered", width, l, r)
			}
			break
		}
		if !found {
			t.Fatalf("%d columns: missing floating dialog border", width)
		}
	}
}

func TestProfileCustomizationSelectCommitsOnlyOnSelection(t *testing.T) {
	for _, tc := range []struct {
		page, field, initial, next string
		tabs                       int
	}{
		{"rules", overrides.RuleTypeID, "DOMAIN", "DOMAIN-SUFFIX", 0},
		{"rules", overrides.PolicyID, "DIRECT", "PASS", 2},
		{"groups", overrides.GroupTypeID, "select", "url-test", 0},
	} {
		t.Run(tc.field, func(t *testing.T) {
			m, _ := customizationFixtureModel(t)
			m, _ = update(m, tea.WindowSizeMsg{Width: 210, Height: 46})
			m = openWorkspaceEditorFromCard(t, m, tc.page)
			for range tc.tabs {
				m, _ = update(m, special(tea.KeyTab))
			}
			check := func(value string, open bool) {
				t.Helper()
				c := &m.profileDialogs.customization
				actual, ok := c.Selector(tc.field)
				if !ok || actual.Value != value || c.Page.Focus != tc.field || m.menu.IsOpen() != open {
					t.Fatalf("want %s focused with value %q and open=%v; got %q, %+v", tc.field, value, open, c.Page.Focus, m.menu.Items())
				}
				if open {
					anchor := findTarget(t, m, tc.field)
					trigger := ansi.Strip(strings.Split(m.screen, "\n")[anchor.Y])
					if strings.Contains(ansi.Cut(trigger, max(0, anchor.X-16), anchor.X+anchor.W), "›") {
						t.Fatalf("expanded selector still has a second focus marker: %q", trigger)
					}
					popup, footer := m.menu.Bounds(), findTarget(t, m, overrides.BackID)
					if m.menu.Anchor() != anchor || popup.X != anchor.X || popup.W != anchor.W || popup.Y+popup.H > footer.Y {
						t.Fatalf("popup %+v should align with %+v above footer %+v", popup, anchor, footer)
					}
				}
			}

			m, _ = update(m, special(tea.KeyEnter))
			check(tc.initial, true)
			if got := m.menu.SelectedItem().ID; got != tc.initial {
				t.Fatalf("opened on %q, want %q", got, tc.initial)
			}
			m, _ = update(m, special(tea.KeyDown))
			check(tc.initial, true)
			m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
			check(tc.initial, true)
			if got := m.menu.SelectedItem().ID; got != tc.next {
				t.Fatalf("resize lost pending choice %q, got %q", tc.next, got)
			}
			m, _ = update(m, special(tea.KeyEscape))
			check(tc.initial, false)

			m, _ = clickTarget(t, m, tc.field)
			check(tc.initial, true)
			m, _ = update(m, special(tea.KeyDown))
			opt := m.menu.OptionRegion(m.menu.SelectedIndex())
			if opt.H == 0 {
				t.Fatalf("pending option %q is outside the popup", tc.next)
			}
			m, _ = click(m, opt)
			check(tc.next, false)

			m, _ = update(m, special(tea.KeyEnter), special(tea.KeyUp), special(tea.KeyEnter))
			check(tc.initial, false)
		})
	}
}

func TestProfileCustomizationPreviewAndNarrowDiscard(t *testing.T) {
	m, b := customizationFixtureModel(t)
	m.openCustomizationMenu(t)
	if b.lastReadID != "p-stable-profile-id" {
		t.Fatalf("subscription editor loaded %q", b.lastReadID)
	}
	c := &m.profileDialogs.customization
	c.Draft.Source = append(append([]byte(nil), c.Draft.Source...), []byte(strings.Repeat("# retained config\n", 7_000))...)
	m, _ = clickTarget(t, m, overrides.PreviewPrefix+"source")
	if m.form != customizationForm || !strings.Contains(ansi.Strip(m.View().Content), "proxy-groups:") {
		t.Fatal("selecting the original YAML should update the inline preview")
	}
	m, cmd := clickTarget(t, m, overrides.OpenDocumentID)
	m, _ = update(m, profileJobMessage(t, cmd))
	if m.form != "runtime-config" || !strings.Contains(ansi.Strip(m.View().Content), "Original configuration") {
		t.Fatal("selected source preview did not use the shared viewer")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.form != customizationForm || m.profileDialogs.customization.Page.Name != "hub" ||
		m.profileDialogs.customization.Page.Focus != overrides.OpenDocumentID {
		t.Fatal("closing the full viewer should return focus to its workspace button")
	}

	m.width, m.height = 24, 12
	m.profileDialogs.customization.Dirty = true
	m.layout()
	m, _ = update(m, special(tea.KeyEscape))
	cancel, discard := findTarget(t, m, overrides.BackID), findTarget(t, m, overrides.SaveID)
	if discard.Y <= cancel.Y || m.profileDialogs.customization.Page.Focus != overrides.BackID {
		t.Fatalf("narrow discard confirmation should stack in reading order with Cancel focused: cancel=%+v discard=%+v", cancel, discard)
	}
	assertCanvas(t, m.View().Content, 24, 12)
	m, _ = update(m, special(tea.KeyEnter))
	if !m.profileDialogs.customization.Dirty || m.profileDialogs.customization.Page.Name != "hub" {
		t.Fatal("default confirmation discarded an unsaved draft")
	}
	m, _ = update(m, special(tea.KeyEscape), special(tea.KeyTab))
	if m.profileDialogs.customization.Page.Focus != overrides.SaveID {
		t.Fatal("Tab did not advance from Cancel to Discard")
	}
	m, _ = update(m, shiftTab())
	if m.profileDialogs.customization.Page.Focus != overrides.BackID {
		t.Fatal("Shift+Tab did not restore focus to Cancel")
	}
	m, _ = clickTarget(t, m, overrides.SaveID)
	if m.form != "" || m.focus != "profile.0" || b.saveCount != 0 {
		t.Fatal("confirmed discard did not restore focus to its entry")
	}
}

func TestGlobalOverrideEntryWorksWithoutProfiles(t *testing.T) {
	m, original := profileClickModel(t, false, false, true, false)
	b := &customizationFixtureBackend{fakeBackend: original.fakeBackend, failProfileRead: true}
	b.snapshot.Applied, b.snapshot.Profiles, b.snapshot.ProfileDetails = "", nil, nil
	m.adoptSnapshot(b.snapshot)
	m.backend = b
	for _, size := range [][2]int{{120, 32}, {40, 16}, {24, 16}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		findTarget(t, m, profileGlobalOverrideAction)
		if !m.pageHeader().enabled(profileGlobalOverrideAction) || hasAction(m.contentTargets(), profileGlobalOverrideAction) {
			t.Fatal("an empty library must offer Global override only in the shared toolbar")
		}
		m.focus = profileGlobalOverrideAction
		m, _ = update(m, special(tea.KeyTab))
		if m.focus == profileGlobalOverrideAction {
			t.Fatal("Tab should move past global override without focusing another configuration entry")
		}
		m, _ = update(m, shiftTab())
		if m.focus != profileGlobalOverrideAction {
			t.Fatal("Shift+Tab did not return to global override")
		}
	}
	m.focus = profileGlobalOverrideAction
	m, cmd := update(m, special(tea.KeyEnter))
	m.finishCustomization(t, cmd)
	if b.lastReadID != "" || !hasAction(m.targets, overrides.EditID) || hasAction(m.targets, overrides.ToggleID) {
		t.Fatal("empty global scope requires a profile or exposes an enable action")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.form != "" || m.focus != profileGlobalOverrideAction {
		t.Fatal("closing global management did not return focus to the text entry")
	}
}

func TestGlobalOverrideManagerDeletesTheDisplayedDocument(t *testing.T) {
	m, b := customizationFixtureModel(t)
	b.saved = app.ProfileCustomization{
		GlobalOverride:        []byte("dns: {enable: false}\n"),
		GlobalOverrideEnabled: true,
		HasGlobalOverride:     true,
	}
	m = openGlobalOverrideThroughProfileForTest(t, m)
	m, _ = clickTarget(t, m, overrides.DeleteID)
	if !strings.Contains(ansi.Strip(m.View().Content), "both with and without a selected subscription") {
		t.Fatal("delete confirmation did not identify the instance-wide effect")
	}
	m.clickCustomization(t, overrides.SaveID)
	if b.overrideWrites != 1 || b.saved.HasGlobalOverride || hasAction(m.targets, overrides.DeleteID) ||
		m.profileDialogs.customization.Page.Focus != overrides.EditID {
		t.Fatal("confirmed global deletion did not update the manager")
	}
}

func TestCustomizationPreviewDiff(t *testing.T) {
	diff := document.Compare([]byte("rules: [A, B, C]\nmode: rule\n"), []byte("rules: [A, D, C]\nmode: rule\n")).Raw("unchanged", "rule diff limit")
	if diff != "@@ rules @@\n-   - B\n+   - D\n" {
		t.Fatalf("diff did not isolate the changed rule: %q", diff)
	}
}
