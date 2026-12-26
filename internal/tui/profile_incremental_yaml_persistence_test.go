package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func TestAdvancedYAMLFormatSaveAndReopenUseAuthoredDocument(t *testing.T) {
	const rule = "DOMAIN,retained.example.invalid,DIRECT"
	const rules = "# authored rules\nappend:\n    - " + rule + "\n"
	const proxies = "# authored nodes\nprepend:\n    - name: Fixture Node\n      type: direct\n"
	const groups = "# authored groups\nappend:\n    - name: Fixture Group\n      type: select\n      proxies: [DIRECT]\n"
	for _, tc := range []struct {
		page, original              string
		switchThroughForm, saveForm bool
		crlf                        bool
	}{
		{page: "rules", original: rules},
		{page: "proxies", original: proxies, switchThroughForm: true, saveForm: true},
		{page: "groups", original: groups, switchThroughForm: true, crlf: true},
	} {
		t.Run(tc.page, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			m, _ = update(m, tea.WindowSizeMsg{Width: 132, Height: 38})
			backend.saved.Edits = mihomo.ConfigEdits{
				Rules: mihomo.RuleEdits{Append: []string{rule}},
				Proxies: []mihomo.OutboundEdit{
					{Name: "Fixture Node", Action: mihomo.OutboundAdd, Prepend: true, Fields: map[string]any{"type": "direct"}},
				},
				Groups: []mihomo.OutboundEdit{
					{Name: "Fixture Group", Action: mihomo.OutboundAdd, Fields: map[string]any{"type": "select", "proxies": []any{"DIRECT"}}},
				},
			}
			before := profile.Customization{Rules: rules, Proxies: proxies, Groups: groups}
			if tc.crlf {
				before.Groups = strings.ReplaceAll(before.Groups, "\n", "\r\n")
			}
			backend.saved.Documents = before
			open := func() {
				t.Helper()
				m = openWorkspaceEditorFromCard(t, m, tc.page)
				m, _ = click(m, otherIncrementalModeTab(t, m))
			}
			open()
			c := &m.profileDialogs.customization
			if got := c.Editor.YAML.Value(); got != tc.original || c.CanSave() {
				t.Fatalf("opening did not display only the exact authored category, or marked it dirty: %q", got)
			}

			m, _ = clickTarget(t, m, yamlToolFormat)
			c = &m.profileDialogs.customization
			formatted := c.Editor.YAML.Value()
			if want, key := document.FormatYAML(tc.original); key != "" || want == tc.original || formatted != want || !c.CanSave() {
				t.Fatalf("format was not ready to save: %q (want %q, formatter status %q)", formatted, want, key)
			}
			want := before
			switch tc.page {
			case "rules":
				want.Rules = formatted
			case "proxies":
				want.Proxies = formatted
			case "groups":
				want.Groups = strings.ReplaceAll(formatted, "\n", "\r\n")
			}
			if tc.switchThroughForm {
				var cmd tea.Cmd
				m, cmd = click(m, otherIncrementalModeTab(t, m))
				m.finishCustomization(t, cmd)
				c = &m.profileDialogs.customization
				if c.Editor.Mode != overrides.FormMode || c.Draft.Documents != want || !c.CanSave() || backend.saveCount != 0 {
					t.Fatal("preview did not stage the formatted bytes for exactly one category")
				}
				if !tc.saveForm {
					m, _ = click(m, otherIncrementalModeTab(t, m))
					if got := m.profileDialogs.customization.Editor.YAML.Value(); got != formatted {
						t.Fatalf("Form → YAML regenerated the staged document: %q", got)
					}
				}
			}

			m.clickCustomization(t, overrides.SaveID)
			if backend.saved.Documents != want || backend.saveCount != 1 || m.profileDialogs.customization.PreviewKind() != tc.page {
				t.Fatal("Save did not persist the exact category document and preserve the unrelated file bytes")
			}
			open()
			c = &m.profileDialogs.customization
			if got := c.Editor.YAML.Value(); got != formatted || c.CanSave() {
				t.Fatalf("reopen did not load formatted YAML as the clean baseline: %q", got)
			}
		})
	}
}

func TestAdvancedYAMLCommentOnlyDocumentAndExplicitClear(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	const note = "# authored note with no rules\n"
	const unchanged = "# do not rewrite the unrelated category\nappend: []\n"
	backend.saved.Documents.Proxies = unchanged
	open := func() {
		m.loadIncremental(t, backend.snapshot.Applied, "rules")
		m, _ = click(m, otherIncrementalModeTab(t, m))
	}
	replace := func(value string) {
		m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
		m, _ = update(m, tea.PasteMsg{Content: value})
	}
	save := func() {
		t.Helper()
		m.clickCustomization(t, overrides.SaveID)
	}
	open()
	replace(note)
	save()
	if got := backend.saved.Documents; got.Rules != note || got.Proxies != unchanged || backend.saved.Edits.Rules.Count() != 0 {
		t.Fatal("comment-only YAML was discarded, created a semantic change, or changed another file")
	}

	open()
	if m.profileDialogs.customization.Editor.YAML.Value() != note {
		t.Fatal("opening explicit comment-only YAML replaced it with a template")
	}
	replace("")
	save()
	if got := backend.saved.Documents; got.Rules != "" || got.Proxies != unchanged {
		t.Fatal("empty YAML did not clear just the category document")
	}
	open()
	if got := m.profileDialogs.customization.Editor.YAML.Value(); got != "prepend: []\nappend: []\nremove: []\n" {
		t.Fatalf("expected generated template only after removal: %q", got)
	}
}
