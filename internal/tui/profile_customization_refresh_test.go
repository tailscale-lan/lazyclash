package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func TestCustomizationSaveSurvivesSnapshotFailure(t *testing.T) {
	for _, page := range []string{"rules", "workspace", "hub", "global"} {
		t.Run(page, func(t *testing.T) {
			m, b := customizationFixtureModel(t)
			b.saveReloaded = true
			b.snapshot.Generation = "before"
			b.snapshot.Service.State = "active"
			b.snapshot.Groups = []controller.Group{{Name: "previous"}}
			m.adoptSnapshot(b.snapshot)
			var cmd tea.Cmd
			receipt := m.tr("customization.saved")
			switch page {
			case "rules", "workspace":
				if page == "rules" {
					m.finishCustomization(t, m.openProfileCustomizationPage(b.snapshot.Applied, "profile-card", "rules"))
				} else {
					m = openWorkspaceEditorFromCard(t, m, "rules")
				}
				m.profileDialogs.customization.Editor.Input(overrides.RuleContentID).SetValue("save.example")
				m.layout()
				m.clickCustomization(t, overrides.PrependID)
				m, cmd = clickTarget(t, m, overrides.SaveID)
				receipt = m.tr("customization.editor.saved_applied")
			case "hub":
				m.finishCustomization(t, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
				edits := m.profileDialogs.customization.Draft.Edits
				edits.Rules.Prepend = []string{"DOMAIN,save.example,DIRECT"}
				m.finishCustomization(t, m.updateCustomizationEdits(edits))
				m, cmd = clickTarget(t, m, overrides.SaveID)
			case "global":
				b.saved.GlobalOverride = []byte("ipv6: true")
				m.finishCustomization(t, m.openGlobalOverride())
				m, cmd = clickTarget(t, m, overrides.ToggleID)
			}
			b.snapshot.Generation = "after"
			b.snapshotErr = errors.New("simulated refresh failure")
			m.finishCustomization(t, cmd)
			if !m.snapshotStale || len(m.snapshot.Groups) != 0 || m.snapshot.Generation != "before" {
				t.Fatalf("failed refresh left previous runtime usable: stale=%t generation=%q groups=%d", m.snapshotStale, m.snapshot.Generation, len(m.snapshot.Groups))
			}
			want := m.tr("feedback.refresh_failed", receipt)
			if b.saveCount+b.overrideWrites != 1 || m.busy || m.profileDialogs.customization.CanSave() || m.failure != want {
				t.Fatalf("committed edit not reflected: saves=%d overrides=%d failure=%q", b.saveCount, b.overrideWrites, m.failure)
			}
			switch page {
			case "rules":
				if m.form != "" || len(m.notification.Items) != 1 || m.notification.Items[0].Message != want || !strings.Contains(m.notification.Items[0].Details, b.snapshotErr.Error()) {
					t.Fatalf("expected one refresh error with save receipt and details: %+v", m.notification.Items)
				}
			default:
				if !strings.Contains(ansi.Strip(m.View().Content), want) || scopedNotice(m) != nil {
					t.Fatalf("missing inline refresh diagnostic or duplicated successful save: %q", m.failure)
				}
				c := &m.profileDialogs.customization
				if page == "global" {
					if c.Global == nil || !c.Global.OverrideEnabled || c.Page.Focus == overrides.ToggleID {
						t.Fatal("toggle left a stale or replayable global override")
					}
					m, _ = clickTarget(t, m, overrides.BackID)
				} else {
					if c.Dirty || len(c.Draft.Edits.Rules.Prepend) != 1 {
						t.Fatal("new draft baseline was not accepted")
					}
					m, _ = clickTarget(t, m, overrides.CloseID)
				}
			}
			b.snapshotErr = nil
			m, cmd = update(m, tea.KeyPressMsg{Mod: tea.ModCtrl, Code: 'r'})
			m, _ = update(m, profileJobMessage(t, cmd))
			if m.snapshotStale || m.snapshot.Generation != "after" || b.saveCount+b.overrideWrites != 1 || m.notification.Index(0, savedProfileObservationKey) >= 0 {
				t.Fatalf("retry did not recover with a read only: stale=%t generation=%q writes=%d", m.snapshotStale, m.snapshot.Generation, b.saveCount+b.overrideWrites)
			}
		})
	}
}

type unreadableGlobalOverride struct{ *customizationFixtureBackend }

func (b *unreadableGlobalOverride) GetProfileDocument(ctx context.Context, id string, kind app.ProfileDocumentKind) (app.ProfileDocument, error) {
	if b.overrideWrites > 0 {
		return app.ProfileDocument{}, errors.New("failed to read updated override")
	}
	return b.customizationFixtureBackend.GetProfileDocument(ctx, id, kind)
}

func TestGlobalOverrideCommittedBeforeDocumentReadFailure(t *testing.T) {
	m, b := customizationFixtureModel(t)
	m.backend = &unreadableGlobalOverride{b}
	b.saved.GlobalOverride = []byte("ipv6: true")
	m.finishCustomization(t, m.openGlobalOverride())
	m, cmd := clickTarget(t, m, overrides.ToggleID)
	b.snapshot.Generation = "after"
	m, _ = update(m, profileJobMessage(t, cmd))
	if b.overrideWrites != 1 || !b.saved.GlobalOverrideEnabled || m.snapshot.Generation != "after" || m.snapshotStale {
		t.Fatalf("committed override not reconciled: writes=%d generation=%q stale=%t", b.overrideWrites, m.snapshot.Generation, m.snapshotStale)
	}
	if m.profileDialogs.customization.Global != nil || hasAction(m.targets, overrides.ToggleID) || m.failure != m.tr("feedback.refresh_failed", m.tr("customization.saved")) {
		t.Fatalf("expected saved receipt without stale override actions: %q", m.failure)
	}
}

func TestCustomizationInlineOverrideReloadPreservesSnapshotFailure(t *testing.T) {
	for _, global := range []bool{false, true} {
		m, b := openOverrideEditFixture(t, global, "")
		m = replaceInlineProfileText(m, "log-level: info\n")
		b.snapshotErr = errors.New("simulated inline read failure")
		m, cmd := clickTarget(t, m, profileEditorSave)
		m, cmd = update(m, profileJobResult(t, cmd))
		m.finishCustomization(t, cmd)
		want := m.tr("feedback.refresh_failed", m.tr("profile_editor.saved"))
		if !m.snapshotStale || b.writes != 1 || m.failure != want || !strings.Contains(ansi.Strip(m.View().Content), "log-level: info") {
			t.Fatalf("global=%t: nested editor lost receipt or saved YAML, stale=%t writes=%d failure=%q", global, m.snapshotStale, b.writes, m.failure)
		}
	}
}

func TestCustomizationReloadFailureDiscardsSupersededDraft(t *testing.T) {
	const old = "log-level: warning"
	m, b := openOverrideEditFixture(t, false, old)
	m = replaceInlineProfileText(m, "log-level: info\n")
	b.failProfileRead = true
	m, cmd := clickTarget(t, m, profileEditorSave)
	m, cmd = update(m, profileJobResult(t, cmd))
	m, _ = update(m, profileJobMessage(t, cmd))
	if b.writes != 1 || m.snapshotStale || m.failure != m.tr("feedback.refresh_failed", m.tr("profile_editor.saved")) {
		t.Fatalf("failed to distinguish a committed write and current snapshot from a failed preview read: writes=%d stale=%t failure=%q", b.writes, m.snapshotStale, m.failure)
	}
	if c := m.profileDialogs.customization; c.Draft.Token != "" || hasAction(m.targets, overrides.EditID) || strings.Contains(ansi.Strip(m.View().Content), old) {
		t.Fatalf("previous preview still actionable: token=%t edit=%t old visible=%t", c.Draft.Token != "", hasAction(m.targets, overrides.EditID), strings.Contains(ansi.Strip(m.View().Content), old))
	}
	m, _ = clickTarget(t, m, overrides.CloseID)
	b.failProfileRead = false
	m.finishCustomization(t, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
	if b.writes != 1 || string(m.profileDialogs.customization.Draft.ProfileOverride) != "log-level: info\n" {
		t.Fatal("reopening the preview must read the committed YAML without resubmitting it")
	}
}

func TestGlobalOverrideReturnDropsStaleParentAfterReadFailure(t *testing.T) {
	m, b := customizationFixtureModel(t)
	b.saved.GlobalOverride = []byte("ipv6: true")
	b.saved.HasGlobalOverride = true
	m = openGlobalOverrideThroughProfileForTest(t, m)
	m.clickCustomization(t, overrides.ToggleID)
	b.failProfileRead = true
	m, cmd := clickTarget(t, m, overrides.BackID)
	m, _ = update(m, profileJobMessage(t, cmd))
	if b.overrideWrites != 1 || m.failure == "" || m.profileDialogs.customization.Draft.Token != "" || hasAction(m.targets, overrides.DocumentID) || hasAction(m.targets, overrides.RowID(overrides.RulesItem)) {
		t.Fatalf("unreadable parent still exposed superseded preview, writes=%d failure=%q", b.overrideWrites, m.failure)
	}
}
