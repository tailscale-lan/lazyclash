package tui

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bytes"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo"
)

func TestAdvancedEditorShowsEmptyOperationsInGeneratedTemplate(t *testing.T) {
	const rule = "DOMAIN,fixture.invalid,DIRECT"
	for _, tc := range []struct {
		page, raw, initial string
	}{
		{"rules", "append:\n    - " + rule + "\n", "prepend: []\nappend:\n    - " + rule + "\nremove: []\n"},
		{"proxies", "append: [{name: Test, type: direct}]\n", ""},
		{"groups", "append: [{name: Test, type: select, proxies: [DIRECT]}]\n", ""},
	} {
		t.Run(tc.page, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			switch tc.page {
			case "rules":
				backend.saved.Edits.Rules.Append = []string{rule}
			case "proxies":
				backend.saved.Edits.Proxies = []mihomo.OutboundEdit{{Name: "Test", Action: mihomo.OutboundAdd, Fields: map[string]any{"type": "direct"}}}
			case "groups":
				backend.saved.Edits.Groups = []mihomo.OutboundEdit{{Name: "Test", Action: mihomo.OutboundAdd, Fields: map[string]any{"type": "select", "proxies": []any{"DIRECT"}}}}
			}
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
			m.loadIncremental(t, backend.snapshot.Applied, tc.page)
			before, err := mihomo.EncodeConfigEdits(backend.saved.Edits)
			testutil.NoError(t, err)
			m, _ = click(m, otherIncrementalModeTab(t, m))
			c := &m.profileDialogs.customization
			value := c.Editor.YAML.Value()
			if tc.initial != "" && value != tc.initial {
				t.Fatalf("unexpected rule editor text: %q", value)
			}
			if !strings.HasPrefix(value, "prepend: []\nappend:\n") || !strings.HasSuffix(value, "\nremove: []\n") || c.HasUnstagedYAML() || c.CanSave() {
				t.Fatalf("empty lists were missing or dirtied the draft: %q", value)
			}
			m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
			m, _ = update(m, tea.PasteMsg{Content: tc.raw})
			m, cmd := click(m, otherIncrementalModeTab(t, m))
			m.finishCustomization(t, cmd)
			c = &m.profileDialogs.customization
			after, err := mihomo.EncodeConfigEdits(c.Draft.Edits)
			if err != nil || !bytes.Equal(before, after) || !c.Dirty || backend.saveCount != 0 {
				t.Fatalf("omitting empty lists is an authored text change but not a semantic recipe change: %s %v", after, err)
			}
		})
	}
}
