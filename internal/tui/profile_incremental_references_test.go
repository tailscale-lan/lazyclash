package tui

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestIncrementalOutboundReferenceGuardPreservesDirtyDraftAndSave(t *testing.T) {
	for _, tc := range []struct {
		category, kind string
		keyboard       bool
	}{
		{"proxies", "socks5", false},
		{"groups", "select", true},
	} {
		t.Run(tc.category, func(t *testing.T) {
			const target = "Target added"
			const rule = "DOMAIN,branch.example.invalid," + target
			m, backend := customizationFixtureModel(t)
			m.locale = i18n.New(i18n.Chinese)
			m.noColor, m.colorProfile, m.theme = false, colorprofile.TrueColor, prefs.ThemeDark
			accent, neutral, primary := theme.ModalButtonAccentBackground, theme.ModalButtonSecondaryBackground, theme.PrimaryButtonBackground
			if tc.keyboard {
				m.theme = prefs.ThemeLight
				accent, neutral, primary = "#d6e5f5", "#bac6cf", theme.MistBlue
			}
			fields := map[string]any{"type": tc.kind}
			if tc.category == "proxies" {
				fields["server"], fields["port"], fields["password"] = "192.0.2.1", 1080, "do-not-show"
			} else {
				fields["proxies"] = []any{"DIRECT"}
			}
			added := mihomo.OutboundEdit{Name: target, Action: mihomo.OutboundAdd, Prepend: true, Fields: fields}
			backend.saved.Edits.Rules.Prepend = []string{rule}
			if tc.category == "proxies" {
				backend.saved.Edits.Proxies = []mihomo.OutboundEdit{added}
			} else {
				backend.saved.Edits.Groups = []mihomo.OutboundEdit{added}
			}
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
			m = openWorkspaceEditorFromCard(t, m, tc.category)
			var cmd tea.Cmd
			edited := m.profileDialogs.customization.Draft.Edits
			edited.Rules.Append = []string{"DOMAIN,unsaved.example.invalid,DIRECT"}
			m.finishCustomization(t, m.updateCustomizationEdits(edited))
			c := &m.profileDialogs.customization
			request := m.id
			if !c.Dirty || !c.CanSave() || !hasAction(m.targets, overrides.SaveID) {
				t.Fatal("fixture must begin with a valid unsaved draft")
			}
			if tc.keyboard {
				m, _ = click(m, findTarget(t, m, overrides.RowID(0)))
				m, _ = update(m, special(tea.KeyTab)) // Move to relocate.
				m, _ = update(m, special(tea.KeyTab)) // Move to delete.
				m, cmd = update(m, special(tea.KeyEnter))
			} else {
				m, cmd = clickTarget(t, m, overrides.OutboundActions.ID("remove", 0))
			}
			c = &m.profileDialogs.customization
			if cmd != nil || m.busy || m.id != request || !reflect.DeepEqual(c.Draft.Edits, edited) ||
				!c.Dirty || !c.CanSave() || !hasAction(m.targets, overrides.SaveID) || c.Page.Focus != overrides.ReferencesID || c.Draft.BuildError != nil {
				t.Fatal("the blocked deletion changed or revalidated a saveable draft")
			}
			if c.Outbounds()[0].Name != target || c.Outbounds()[0].Removed ||
				!strings.Contains(ansi.Strip(m.View().Content), "仍有 1 处引用") {
				t.Fatal("the target must stay present and the reference count must be visible")
			}
			expectActionFill(t, m, overrides.ReferencesID, m.incrementalLabel("view_references"), accent)
			expectActionFill(t, m, overrides.BackID, m.tr("customization.cancel"), neutral)
			expectActionFill(t, m, overrides.SaveID, m.tr("customization.save"), primary)
			if tc.keyboard {
				m, _ = update(m, special(tea.KeyEnter))
			} else {
				m, _ = clickTarget(t, m, overrides.ReferencesID)
			}
			if m.form != "runtime-config" || !strings.Contains(ansi.Strip(m.View().Content), "引用："+target) ||
				!slices.Equal(m.profileDialogs.runtimeConfig.Lines, []string{"第 1 条规则：" + rule}) ||
				strings.Contains(m.View().Content, "do-not-show") {
				t.Fatal("reference details did not show exactly the rule without node details")
			}
			m, _ = update(m, special(tea.KeyEscape))
			c = &m.profileDialogs.customization
			if m.form != customizationForm || c.Page.Name != tc.category || c.Page.Selected != 0 || c.Page.Focus != overrides.ReferencesID || !c.CanSave() || backend.saveCount != 0 {
				t.Fatal("the reference viewer did not return to the same saveable draft and focus")
			}

			// Simulate the next validated draft after removing the referencing
			// rule. The guard must not retain a remembered block.
			edited.Rules.Prepend = nil
			m.finishCustomization(t, m.updateCustomizationEdits(edited))
			if hasAction(m.targets, overrides.ReferencesID) {
				t.Fatal("the previous draft's reference warning survived a new preview")
			}
			m.clickCustomization(t, overrides.OutboundActions.ID("remove", 0))
			if slices.ContainsFunc(m.profileDialogs.customization.Outbounds(), func(row mihomo.OutboundRow) bool { return row.Name == target }) {
				t.Fatal("after reference removal a custom outbound should be deletable")
			}
		})
	}
}
