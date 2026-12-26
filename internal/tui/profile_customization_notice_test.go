package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

// scopedNotice returns the notification owned by the active dialog.
func scopedNotice(m Model) *notice.Item {
	for i, item := range m.notification.Items {
		if item.Scope != "" && item.Scope == m.notificationScope() {
			return &m.notification.Items[i]
		}
	}
	return nil
}

func noticeTarget(t *testing.T, m Model, id string) layout.Region {
	t.Helper()
	for _, target := range m.notification.Targets() {
		if target.ID == id {
			return target
		}
	}
	t.Fatalf("missing notification control %q", id)
	return layout.Region{}
}

func noticeCloseID(id uint64) string { return fmt.Sprintf("notification.close.%d", id) }

func workspaceSavingFixture(t *testing.T, category string, width int, reloaded, pending bool) (Model, layout.Region, tea.Cmd) {
	t.Helper()
	m, b := customizationFixtureModel(t)
	m.locale = i18n.New(i18n.Chinese)
	b.saveReloaded, b.saved.Pending = reloaded, pending
	const old = "# reviewed document\n"
	b.saved.Documents.Rules, b.saved.Documents.Proxies, b.saved.Documents.Groups = old, old, old
	m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 26})
	m.finishCustomization(t, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
	index, raw := 2, "prepend: ['DOMAIN,saved.invalid,DIRECT']\n"
	switch category {
	case "proxies":
		index, raw = 3, "prepend: [{name: Fixture node, type: direct}]\n"
	case "groups":
		index, raw = 4, "prepend: [{name: Fixture group, type: select, proxies: [DIRECT]}]\n"
	}
	m, _ = click(m, findTarget(t, m, overrides.RowID(index)))
	before := findTarget(t, m, overrides.DocumentID)
	m, _ = clickTarget(t, m, overrides.IncrementalEditID)
	m, _ = clickTarget(t, m, overrides.YAMLTabID)
	m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	m, _ = update(m, tea.PasteMsg{Content: raw})
	m, cmd := clickTarget(t, m, overrides.SaveID)
	if !m.busy || scopedNotice(m) != nil {
		t.Fatal("the editor should not show a toast while saving")
	}
	return m, before, cmd
}

func TestWorkspaceSaveNoticeUsesOnlyConfirmedResultAboveSamePreview(t *testing.T) {
	for _, tc := range []struct {
		category, message string
		width             int
		reloaded, pending bool
	}{
		{"rules", "已保存并生效", 132, true, false},
		{"proxies", "已保存", 80, false, false},
		{"groups", "已保存", 80, true, true},
	} {
		t.Run(tc.category, func(t *testing.T) {
			m, before, cmd := workspaceSavingFixture(t, tc.category, tc.width, tc.reloaded, tc.pending)
			m.finishCustomization(t, cmd)
			item := scopedNotice(m)
			c := &m.profileDialogs.customization
			if item == nil || item.Message != tc.message || item.Kind != "done" || item.Remaining != notice.SuccessDuration ||
				item.Started.IsZero() || m.message != "" || len(m.notification.Overlays) != 1 || len(m.notification.Items) != 1 ||
				c.Page.Focus != overrides.IncrementalEditID || c.Page.Name != "delta-"+tc.category {
				t.Fatalf("expected only one timed success above the original preview: item=%+v editor=%+v", item, c.Page)
			}
			after := findTarget(t, m, overrides.DocumentID)
			card := m.notification.Overlays[0].Bounds
			screen := ansi.Strip(m.View().Content)
			if after != before || layout.Overlap(after, card) || card.X <= m.width/2 || strings.Count(screen, tc.message) != 1 {
				t.Fatal("notification shifted the document, covered YAML, or echoed success inline")
			}
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 34})
			item = scopedNotice(m)
			if item == nil || item.Started.IsZero() || !hasAction(m.notification.Targets(), noticeCloseID(item.ID)) ||
				layout.Overlap(findTarget(t, m, overrides.DocumentID), m.notification.Overlays[0].Bounds) {
				t.Fatal("resizing a visible preview lost or duplicated its toast")
			}
			m, _ = update(m, notice.Expired{ID: item.ID, Generation: item.Generation})
			if len(m.notification.Items) != 0 || scopedNotice(m) != nil || m.profileDialogs.customization.Page.Focus != overrides.IncrementalEditID {
				t.Fatal("the normal expiry event did not quietly clear the toast")
			}
		})
	}
}

func TestWorkspaceSaveNoticeDismissalAndNavigationCannotReplay(t *testing.T) {
	for _, via := range []string{"mouse", "leave preview", "open editor", "unpainted resize"} {
		t.Run(via, func(t *testing.T) {
			m, _, cmd := workspaceSavingFixture(t, "rules", 132, false, false)
			m.finishCustomization(t, cmd)
			item := scopedNotice(m)
			if item == nil {
				t.Fatal("fixture did not publish toast")
			}
			id := noticeCloseID(item.ID)
			switch via {
			case "mouse":
				m, _ = click(m, noticeTarget(t, m, id))
			case "leave preview":
				m, _ = update(m, special(tea.KeyEscape))
				m, _ = click(m, findTarget(t, m, overrides.RowID(2)))
			case "open editor":
				m, _ = clickTarget(t, m, overrides.IncrementalEditID)
				if !m.profileDialogs.customization.IncrementalPage() || hasAction(m.notification.Targets(), id) {
					t.Fatal("toast carried over into the editable surface")
				}
				m, _ = update(m, special(tea.KeyEscape))
			case "unpainted resize":
				m, _ = update(m, tea.WindowSizeMsg{Width: 20, Height: 7})
				m, _ = update(m, tea.WindowSizeMsg{Width: 132, Height: 38})
			}
			if m.profileDialogs.customization.Page.Name != "delta-rules" || scopedNotice(m) != nil ||
				len(m.notification.Items) != 0 || hasAction(m.notification.Targets(), id) {
				t.Fatal("cleared preview toast survived, replayed, or dismissed the wrong modal")
			}
			if via == "mouse" {
				if focus := m.profileDialogs.customization.Page.Focus; focus != overrides.IncrementalEditID {
					t.Fatal("closing the scoped notice stole edit-action focus")
				}
			}
			m, _ = update(m, special(tea.KeyEscape), special(tea.KeyEscape))
			if m.form != "" || len(m.notification.Items) != 0 || strings.Contains(ansi.Strip(m.View().Content), "已保存") {
				t.Fatal("success replayed on the profile cards after exit")
			}
		})
	}
}

func TestWorkspaceSaveFailureAndUnsavedStateStayBelowYAML(t *testing.T) {
	m, _, _ := workspaceSavingFixture(t, "rules", 80, false, false)
	msg := "Fixture save validation failed"
	m, _ = update(m, customizationResult{id: m.id, operation: "save", err: errors.New(msg)})
	assertBelow := func(m Model, status string) {
		t.Helper()
		tab := findTarget(t, m, overrides.YAMLTabID)
		doc := findTarget(t, m, overrides.YAMLTextID)
		back := findTarget(t, m, overrides.BackID)
		lines := strings.Split(ansi.Strip(m.View().Content), "\n")
		if doc.Y != tab.Y+tab.H || !strings.Contains(lines[back.Y-1], status) || doc.Y+doc.H != back.Y-1 ||
			!m.profileDialogs.customization.HasUnstagedYAML() || scopedNotice(m) != nil ||
			len(m.notification.Items) != 0 {
			t.Fatalf("editable feedback must stay below the YAML without adding a header or a toast:\n%s", m.View().Content)
		}
	}
	assertBelow(m, msg)
	m, _ = clickTarget(t, m, overrides.YAMLTextID)
	m, _ = update(m, tea.KeyPressMsg{Code: 'x', Text: "x"})
	assertBelow(m, m.tr("customization.dirty"))
}

func TestWorkspaceAggregateStatusDoesNotMovePreviewTabs(t *testing.T) {
	for _, width := range []int{132, 80} {
		m := openWorkspaceFooterFixture(t, i18n.English, width, 26)
		tab := findTarget(t, m, overrides.PreviewPrefix+"effective")
		doc := findTarget(t, m, overrides.DocumentID)
		m.failure = "Fixture preview diagnostic"
		m.layout()
		lines := strings.Split(ansi.Strip(m.View().Content), "\n")
		bottom := findTarget(t, m, overrides.CloseID).Y - 1
		if findTarget(t, m, overrides.PreviewPrefix+"effective").Y != tab.Y ||
			findTarget(t, m, overrides.DocumentID).Y != doc.Y || !strings.Contains(lines[bottom], m.failure) {
			t.Fatal("the aggregate diagnostic appeared above the preview or shifted the tabs")
		}
	}
}

func TestWorkspaceSaveNoticeSharesTheLayerWithGlobalNotifications(t *testing.T) {
	m, _, cmd := workspaceSavingFixture(t, "rules", 132, false, false)
	m.notification.Publish(notice.Item{Key: "profile.refresh", Page: "profiles", Kind: "error", Message: "unrelated dashboard error"}, -1)
	ordinary := m.notification.NextID
	m.finishCustomization(t, cmd)
	item := scopedNotice(m)
	if item == nil || len(m.notification.Items) != 2 || len(m.notification.Overlays) == 0 ||
		!strings.Contains(ansi.Strip(m.View().Content), "unrelated dashboard error") {
		t.Fatal("a global error was hidden behind the customization dialog")
	}
	m, _ = update(m, special(tea.KeyEscape), special(tea.KeyEscape))
	if len(m.notification.Items) != 1 || m.notification.Items[0].ID != ordinary ||
		!strings.Contains(ansi.Strip(m.View().Content), "unrelated dashboard error") {
		t.Fatal("leaving the workspace dropped or replaced the unrelated dashboard feedback")
	}
}

func TestWorkspaceFooterCloseDiscardsScopedNotice(t *testing.T) {
	m, _, cmd := workspaceSavingFixture(t, "rules", 132, false, false)
	m.finishCustomization(t, cmd)
	if scopedNotice(m) == nil {
		t.Fatal("fixture did not show success on the preview")
	}
	profileID := m.profileDialogs.customization.id
	m, _ = clickTarget(t, m, overrides.CloseID)
	if m.form != "" || scopedNotice(m) != nil || len(m.notification.Items) != 0 {
		t.Fatal("workspace Close failed to remove the one-time save notification")
	}
	m.finishCustomization(t, m.openProfileCustomization(profileID, "profile.0"))
	m, _ = click(m, findTarget(t, m, overrides.RowID(2)))
	if len(m.notification.Items) != 0 || scopedNotice(m) != nil {
		t.Fatal("saved notification replayed on a reopened preview")
	}
}
