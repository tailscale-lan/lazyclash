package tui

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func TestProfileCustomizationAdvancedYAMLFillsTheBodyWithoutACaption(t *testing.T) {
	for _, tc := range []struct {
		page, firstKey string
		width, height  int
	}{
		{"rules", "prepend", 128, 36}, {"rules", "prepend", 80, 24},
		{"proxies", "prepend", 128, 36}, {"groups", "prepend", 128, 36},
	} {
		t.Run(tc.page, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			m.locale = i18n.New(i18n.Chinese)
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			m.loadIncremental(t, backend.snapshot.Applied, tc.page)
			m, _ = click(m, otherIncrementalModeTab(t, m))
			area := findTarget(t, m, overrides.YAMLTextID)
			mode := findTarget(t, m, overrides.YAMLTabID)
			back := findTarget(t, m, overrides.BackID)
			screen := ansi.Strip(m.View().Content)
			line := layout.Slice(strings.Split(screen, "\n")[area.Y], area.X, area.X+area.W)
			if area.Y != mode.Y+mode.H || area.X+area.W != mode.X+mode.W || area.Y+area.H != back.Y ||
				!strings.HasPrefix(strings.TrimSpace(line), "1│ "+tc.firstKey+":") || strings.Contains(screen, "增量配置 / YAML") {
				t.Fatalf("expected full-width numbered YAML starting on the first row with no caption: %q, YAML %+v, mode %+v", line, area, mode)
			}
			if ids := m.incrementalFocusOrder(); !slices.Equal(ids, []string{overrides.FormTabID, overrides.YAMLTabID, overrides.YAMLTextID, yamlToolZoom, yamlToolPaste, yamlToolFormat, overrides.BackID}) ||
				hasAction(m.targets, "customization.editor.import") || hasAction(m.targets, overrides.FilterID) || hasAction(m.targets, overrides.ListID) {
				t.Fatalf("advanced mode left a hidden import button, list or filter in its navigation: %v", ids)
			}
			m, _ = update(m, special(tea.KeyTab), key("/"))
			if got := m.profileDialogs.customization.Page.Focus; got != yamlToolZoom {
				t.Fatalf("Tab should reach the first footer tool; slash must not focus a hidden filter, got %q", got)
			}
			m, _ = update(m, tea.MouseClickMsg{X: area.X + 8, Y: area.Y, Button: tea.MouseLeft})
			m, _ = update(m, tea.MouseReleaseMsg{X: area.X + 8, Y: area.Y, Button: tea.MouseLeft})
			if c := &m.profileDialogs.customization; c.Page.Focus != overrides.YAMLTextID || !c.Editor.YAML.Focused() || c.Editor.YAML.Line() != 0 {
				t.Fatal("clicking the first line should focus its YAML editor and place the caret on that line")
			}
		})
	}
}

func TestProfileCustomizationEditsAndSavesUnderlyingYAML(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	initialProxies := []mihomo.OutboundEdit{{Name: "FlatNode", Action: mihomo.OutboundAdd, Fields: map[string]any{"type": "direct"}}}
	initialGroups := []mihomo.OutboundEdit{{Name: "FlatGroup", Action: mihomo.OutboundAdd, Fields: map[string]any{"type": "select", "proxies": []any{"FlatNode"}}}}
	backend.saved.Edits.Proxies, backend.saved.Edits.Groups = initialProxies, initialGroups
	m = openWorkspaceEditorFromCard(t, m, "rules")
	var cmd tea.Cmd
	openYAML := func() {
		t.Helper()
		m, _ = click(m, otherIncrementalModeTab(t, m))
		findTarget(t, m, overrides.YAMLTextID)
	}
	replaceYAML := func(value string) {
		t.Helper()
		m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
		m, _ = update(m, tea.PasteMsg{Content: value})
		if got := m.profileDialogs.customization.Editor.YAML.Value(); got != value {
			t.Fatalf("YAML textarea did not accept the replacement: %q", got)
		}
	}
	openYAML()
	if got := m.profileDialogs.customization.Editor.YAML.Value(); got != "prepend: []\nappend: []\nremove: []\n" {
		t.Fatalf("empty scoped rule editor should start with the three operations, not other categories: %q", got)
	}
	for _, unsupported := range []string{"rules: {}\n", "changes: []\n", "proxies: []\n", "groups: []\n"} {
		replaceYAML(unsupported)
		m, _ = clickTarget(t, m, overrides.SaveID)
		c := &m.profileDialogs.customization
		if m.busy || backend.saveCount != 0 || m.failure == "" || c.Page.Focus != overrides.YAMLTextID || c.Editor.YAML.Value() != unsupported {
			t.Fatalf("invalid YAML %q was saved, lost, or failed to report an error", unsupported)
		}
	}

	const authored = "prepend: ['DOMAIN,updated.example,FlatGroup']\n"
	replaceYAML(authored)
	m, cmd = click(m, otherIncrementalModeTab(t, m))
	m.finishCustomization(t, cmd)
	c := &m.profileDialogs.customization
	if c.Editor.Mode != overrides.FormMode || c.Rules()[0].Text != "DOMAIN,updated.example,FlatGroup" || backend.saveCount != 0 {
		t.Fatal("switching back did not update the visual draft without saving")
	}
	openYAML()
	if got := m.profileDialogs.customization.Editor.YAML.Value(); got != authored {
		t.Fatalf("reopening the staged draft should show the author's scoped rule YAML: %q", got)
	}
	m.clickCustomization(t, overrides.SaveID)
	saved := backend.saved.Edits
	if backend.saveCount != 1 || !slices.Equal(saved.Rules.Prepend, []string{"DOMAIN,updated.example,FlatGroup"}) ||
		!reflect.DeepEqual(initialProxies, saved.Proxies) || !reflect.DeepEqual(initialGroups, saved.Groups) || m.profileDialogs.customization.Page.Name != "delta-rules" {
		t.Fatalf("Save affected another category or failed to persist the scoped rule YAML: %+v", saved)
	}

	m.loadIncremental(t, backend.snapshot.Applied, "rules")
	openYAML()
	replaceYAML("prepend: []\nappend: []\nremove: []\n")
	m.clickCustomization(t, overrides.SaveID)
	saved = backend.saved.Edits
	if backend.saveCount != 2 || saved.Rules.Count() != 0 || !reflect.DeepEqual(initialProxies, saved.Proxies) || !reflect.DeepEqual(initialGroups, saved.Groups) {
		t.Fatalf("Clearing rules affected another category: %+v", saved)
	}
}

func TestProfileCustomizationYAMLClickAndDrag(t *testing.T) {
	for _, size := range []struct {
		name          string
		width, height int
	}{
		{"wide", 120, 32},
		{"narrow", 80, 24},
	} {
		t.Run(size.name, func(t *testing.T) {
			m, _ := customizationFixtureModel(t)
			m, _ = update(m, tea.WindowSizeMsg{Width: size.width, Height: size.height})
			cmd := m.openProfileCustomizationPage("p-stable-profile-id", "profile-card", "rules")
			m.finishCustomization(t, cmd)
			m, _ = click(m, otherIncrementalModeTab(t, m))

			value := strings.Repeat("# note\n", 100) + "prepend:\n        # wrapped item\n        - DOMAIN," + strings.Repeat("a", 70) + "亚太.example,DIRECT\n"
			m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
			m, _ = update(m, tea.PasteMsg{Content: value})
			locate := func(text string) (int, int) {
				t.Helper()
				area := findTarget(t, m, overrides.YAMLTextID)
				lines := strings.Split(ansi.Strip(m.screen), "\n")
				for y := area.Y; y < area.Y+area.H; y++ {
					line := ansi.Cut(lines[y], area.X, area.X+area.W)
					if before, _, found := strings.Cut(line, text); found {
						return area.X + ansi.StringWidth(before), y
					}
				}
				t.Fatalf("could not find %q in YAML editor:\n%s", text, strings.Join(lines[area.Y:area.Y+area.H], "\n"))
				return 0, 0
			}

			// The complete search toolbar leaves fewer YAML rows visible on a
			// narrow terminal. Scroll to the mapping header before checking its
			// line number, then return to the wrapped rule for the pointer test.
			area := findTarget(t, m, overrides.YAMLTextID)
			wheel := tea.MouseWheelMsg{X: area.X + 4, Y: area.Y, Button: tea.MouseWheelUp}
			if size.width < 100 {
				m, _ = update(m, wheel)
			}
			x, y := locate("101│ prepend:")
			area = findTarget(t, m, overrides.YAMLTextID)
			line := strings.Split(ansi.Strip(m.screen), "\n")[y]
			if prefix := strings.TrimSpace(ansi.Cut(line, area.X, x)); prefix != "" {
				t.Fatalf("unexpected prefix before YAML line number: %q", prefix)
			}
			if size.width < 100 {
				wheel.Button = tea.MouseWheelDown
				m, _ = update(m, wheel)
			}
			locate("103│ ")
			x, y = locate("亚太")
			m, _ = update(m, tea.MouseClickMsg{X: x + 1, Y: y, Button: tea.MouseLeft})
			m, _ = update(m, tea.MouseReleaseMsg{X: x + 1, Y: y, Button: tea.MouseLeft})
			m, _ = update(m, key("X"))
			if got, want := m.profileDialogs.customization.Editor.YAML.Value(), strings.Replace(value, "亚太", "X亚太", 1); got != want {
				t.Fatalf("click in the second cell of a wide character inserted at the wrong position: %q", got)
			}

			x, y = locate("X亚太")
			end := x + ansi.StringWidth("X亚太")
			m, _ = update(m, tea.MouseClickMsg{X: end, Y: y, Button: tea.MouseLeft})
			m, _ = update(m, tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft})
			m, _ = update(m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
			m, _ = update(m, tea.MouseMotionMsg{X: end + 5, Y: y})
			if got := m.profileDialogs.customization.Editor.YAML.SelectedText(); got != "X亚太" {
				t.Fatalf("released drag selected %q, want X亚太", got)
			}
			m, _ = update(m, paste("office"))
			if got, want := m.profileDialogs.customization.Editor.YAML.Value(), strings.Replace(value, "亚太", "office", 1); got != want {
				t.Fatalf("paste did not replace exactly the selected text: %q", got)
			}
		})
	}
}

func TestProfileCustomizationYAMLWheelScrollsWithoutMovingCaretOrSelection(t *testing.T) {
	for _, width := range []int{120, 80} {
		m, _ := customizationFixtureModel(t)
		height := 24
		if width == 120 {
			height = 32
		}
		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: height})
		m.finishCustomization(t, m.openProfileCustomizationPage("p-stable-profile-id", "profile-card", "rules"))
		m, _ = click(m, otherIncrementalModeTab(t, m))
		editor := &m.profileDialogs.customization.Editor.YAML
		source := "prepend:\n    # rule list\n" + strings.Repeat("    - DOMAIN,test.example,DIRECT\n", 64)
		editor.SetValue(source)
		editor.MoveToBegin()
		editor.SelectAll()
		m.layout()
		area := findTarget(t, m, overrides.YAMLTextID)
		wheel := tea.MouseWheelMsg{X: area.X + 4, Y: area.Y, Button: tea.MouseWheelDown}
		m, _ = update(m, wheel)
		editor = &m.profileDialogs.customization.Editor.YAML
		if editor.ScrollYOffset() != 3 || editor.Line() != 0 || editor.Column() != 0 || editor.SelectedText() != source {
			t.Fatalf("%dx%d wheel: scroll=%d, caret=%d:%d, selection=%t", width, height,
				editor.ScrollYOffset(), editor.Line(), editor.Column(), editor.HasSelection())
		}
		first := ansi.Cut(strings.Split(ansi.Strip(m.screen), "\n")[area.Y], area.X, area.X+area.W)
		if !strings.HasPrefix(strings.TrimSpace(first), "4│ ") {
			t.Fatalf("%dx%d first visible line after scroll: %q", width, height, first)
		}
		point := strings.Index(first, "test.example")
		if point == -1 {
			t.Fatalf("%dx%d missing rule on scrolled line: %q", width, height, first)
		}
		m, _ = update(m, tea.MouseClickMsg{X: area.X + ansi.StringWidth(first[:point]), Y: area.Y, Button: tea.MouseLeft})
		m, _ = update(m, tea.MouseReleaseMsg{X: area.X + ansi.StringWidth(first[:point]), Y: area.Y, Button: tea.MouseLeft})
		if m.profileDialogs.customization.Editor.YAML.Line() != 3 {
			t.Fatalf("%dx%d click did not position the caret on the visible line", width, height)
		}
		wheel.Button = tea.MouseWheelUp
		m, _ = update(m, wheel)
		if editor := &m.profileDialogs.customization.Editor.YAML; editor.ScrollYOffset() != 0 || editor.Line() != 3 {
			t.Fatalf("%dx%d scroll up moved caret or did not return to start: row=%d scroll=%d", width, height,
				editor.Line(), editor.ScrollYOffset())
		}
		wheel.Button = tea.MouseWheelDown
		for range 6 {
			m, _ = update(m, wheel)
		}
		rows := m.profileDialogs.customization.Editor.YAML.Height()
		m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
		m, _ = update(m, tea.PasteMsg{Content: strings.Repeat("# draft\n", rows+4)})
		editor = &m.profileDialogs.customization.Editor.YAML
		if want := editor.LineCount() - editor.Height(); editor.ScrollYOffset() != want {
			t.Fatalf("%dx%d shorter draft shows empty rows at the end: scroll=%d want=%d", width, height,
				editor.ScrollYOffset(), want)
		}
	}
}
