package tui

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func TestAdvancedOutboundEditorsPreviewAndSaveOnlyTheirOwnCategory(t *testing.T) {
	for _, tc := range []struct {
		page, old, next, current, unrelated string
		width, height                       int
	}{
		{"proxies", "proxies: []\n", "prepend: [{name: New Node, type: direct}]\n", "New Node", "Retained Group", 80, 24},
		{"groups", "groups: []\n", "append: [{name: New Group, type: select, proxies: [Retained Node]}]\n", "New Group", "Retained Node", 128, 36},
	} {
		t.Run(tc.page, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			original := mihomo.ConfigEdits{
				Rules:   mihomo.RuleEdits{Prepend: []string{"DOMAIN,retained.example.invalid,DIRECT"}},
				Proxies: []mihomo.OutboundEdit{{Name: "Retained Node", Action: mihomo.OutboundAdd, Fields: map[string]any{"type": "direct"}}},
				Groups:  []mihomo.OutboundEdit{{Name: "Retained Group", Action: mihomo.OutboundAdd, Fields: map[string]any{"type": "select", "proxies": []any{"DIRECT"}}}},
			}
			backend.saved.Edits = original
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			m = openWorkspaceEditorFromCard(t, m, tc.page)
			var cmd tea.Cmd
			openYAML := func() {
				m, _ = click(m, otherIncrementalModeTab(t, m))
				findTarget(t, m, overrides.YAMLTextID)
			}
			replaceYAML := func(raw string) {
				m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
				m, _ = update(m, tea.PasteMsg{Content: raw})
				if got := m.profileDialogs.customization.Editor.YAML.Value(); got != raw {
					t.Fatalf("paste differs from raw input: %q", got)
				}
			}
			openYAML()
			c := &m.profileDialogs.customization
			current := c.Editor.YAML.Value()
			if !strings.HasPrefix(current, "prepend: []\nappend:\n") || !strings.HasSuffix(current, "remove: []\n") || strings.Contains(current, tc.unrelated) ||
				strings.Contains(current, "retained.example.invalid") || strings.Contains(current, "action:") {
				t.Fatalf("Advanced did not show only the category's YAML: %s", current)
			}
			for _, unsupported := range []string{tc.old, "changes: []\n"} {
				replaceYAML(unsupported)
				m, _ = update(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
				c = &m.profileDialogs.customization
				if m.busy || m.failure == "" || backend.saveCount != 0 || c.Editor.YAML.Value() != unsupported || c.Page.Focus != overrides.YAMLTextID {
					t.Fatalf("unsupported YAML %q should not be saved, discarded, or lose keyboard focus", unsupported)
				}
			}

			replaceYAML(tc.next)
			m, cmd = click(m, otherIncrementalModeTab(t, m))
			m.finishCustomization(t, cmd)
			c = &m.profileDialogs.customization
			edited := c.Draft.Edits.Proxies
			if tc.page == "groups" {
				edited = c.Draft.Edits.Groups
			}
			if c.Editor.Mode != overrides.FormMode || len(edited) != 1 || edited[0].Name != tc.current || backend.saveCount != 0 || !c.Dirty {
				t.Fatal("Visual did not preview the edit without saving")
			}
			if !reflect.DeepEqual(c.Draft.Edits.Rules, original.Rules) ||
				tc.page == "proxies" && !reflect.DeepEqual(c.Draft.Edits.Groups, original.Groups) ||
				tc.page == "groups" && !reflect.DeepEqual(c.Draft.Edits.Proxies, original.Proxies) {
				t.Fatal("scoped preview changed an unrelated category")
			}

			openYAML()
			replaceYAML("prepend: []\nappend: []\n")
			m, cmd = update(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
			m.finishCustomization(t, cmd)
			want := original
			if tc.page == "groups" {
				want.Groups = nil
			} else {
				want.Proxies = nil
			}
			c = &m.profileDialogs.customization
			if backend.saveCount != 1 || !reflect.DeepEqual(backend.saved.Edits, want) || c.Dirty || c.HasUnstagedYAML() {
				t.Fatalf("editing an empty category did not clear only that category: %+v", backend.saved.Edits)
			}
		})
	}
}

func TestAdvancedOutboundYAMLFormattingStagesTextWithoutChangingSemantics(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	backend.saved.Edits.Proxies = []mihomo.OutboundEdit{
		{Name: "end", Action: mihomo.OutboundAdd, Fields: map[string]any{"type": "direct"}},
		{Name: "front", Action: mihomo.OutboundAdd, Prepend: true, Fields: map[string]any{"type": "direct"}},
		{Name: "second", Action: mihomo.OutboundRemove},
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m = openWorkspaceEditorFromCard(t, m, "proxies")
	var cmd tea.Cmd
	m, _ = click(m, otherIncrementalModeTab(t, m))
	raw := m.profileDialogs.customization.Editor.YAML.Value()
	name, kind := strings.Index(raw, "name: front"), strings.Index(raw, "type: direct")
	if name < 0 || kind < name {
		t.Fatalf("Advanced did not display the node name before its type: %q", raw)
	}
	m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	const authored = "# Same edits in another order\nremove: [second]\nappend: [{type: direct, name: end}]\nprepend: [{type: direct, name: front}]\n"
	m, _ = update(m, tea.PasteMsg{Content: authored})
	m, cmd = click(m, otherIncrementalModeTab(t, m))
	m.finishCustomization(t, cmd)
	c := &m.profileDialogs.customization
	if !c.Dirty || c.Draft.Documents.Proxies != authored || backend.saveCount != 0 || !reflect.DeepEqual(c.Draft.Edits.Proxies, backend.saved.Edits.Proxies) {
		t.Fatal("formatting-only edits did not preserve the raw text without changing the typed recipe")
	}
}

func TestAdvancedGroupAdditionKeepsNativeFieldsMembersAndProviders(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	backend.saved.ProfileOverrideEnabled = true
	backend.saved.ProfileOverride = []byte("proxy-providers: {test-provider: {type: file, path: fixture.yaml}}\n")
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m = openWorkspaceEditorFromCard(t, m, "groups")
	var cmd tea.Cmd
	m, _ = click(m, otherIncrementalModeTab(t, m))
	m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	m, _ = update(m, paste("prepend: [{name: Added group, type: select, hidden: true, proxies: [second], use: [test-provider]}]\n"))
	m, cmd = click(m, otherIncrementalModeTab(t, m))
	m.finishCustomization(t, cmd)
	got := m.profileDialogs.customization.Outbounds()[0]
	if got.Name != "Added group" || got.Fields["hidden"] != true || !reflect.DeepEqual(overrides.OutboundNames(got.Fields["proxies"]), []string{"second"}) ||
		!reflect.DeepEqual(overrides.OutboundNames(got.Fields["use"]), []string{"test-provider"}) || backend.saveCount != 0 {
		t.Fatalf("Advanced did not preview the whole group edit: %+v", got)
	}
	m.clickCustomization(t, overrides.SaveID)
	if m.profileDialogs.customization.Page.Name != "delta-groups" || backend.saveCount != 1 {
		t.Fatal("saving the Advanced edit should persist it and return to the preview")
	}
}
