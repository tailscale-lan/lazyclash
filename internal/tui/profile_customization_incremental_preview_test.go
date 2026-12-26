package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func TestWorkspaceIncrementalPreviewShowsOnlySavedDocument(t *testing.T) {
	for _, width := range []int{132, 80} {
		m, b := customizationFixtureModel(t)
		m.locale = i18n.New(i18n.Chinese)
		b.saved.Documents.Rules = "# rule note\nprepend: ['DOMAIN,sample.invalid,DIRECT']\n"
		b.saved.Documents.Proxies = "# proxy note\nremove: [fixture-proxy]\n"
		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 24})
		m.finishCustomization(t, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
		for i, kind := range []string{"rules", "proxies", "groups"} {
			id := overrides.RowID(i + 2)
			focusCustomizationByTab(t, &m, id)
			m, _ = update(m, special(tea.KeyEnter))
			c := &m.profileDialogs.customization
			want := []string{"# rule note", "# proxy note", "暂无代理组改动"}[i]
			plain := ansi.Strip(m.View().Content)
			if !c.IncrementalPreview() || !strings.Contains(plain, want) || strings.Contains(plain, "proxy-groups:") ||
				hasAction(m.targets, overrides.PreviewPrefix+"source") || hasAction(m.targets, overrides.YAMLTabID) ||
				hasAction(m.targets, overrides.DocumentID) != (i != 2) || !hasAction(m.targets, overrides.IncrementalEditID) {
				t.Fatalf("width %d: %s did not show only its document or empty state:\n%s", width, kind, plain)
			}
			label := []string{"规则", "节点", "代理组"}[i]
			if strings.Contains(plain, label+"增量") {
				t.Fatalf("redundant preview heading returned: %s", label)
			}
			lines := strings.Split(plain, "\n")
			if width >= customizationWideWidth {
				previewTop := findTarget(t, m, overrides.BackID).Y - 1 // Only the rail has a top spacer.
				if i != 2 && (findTarget(t, m, overrides.DocumentID).Y != previewTop || !strings.Contains(lines[previewTop], want)) {
					t.Fatal("wide preview did not reclaim the caption row:", lines[previewTop])
				}
			} else {
				headings := 0
				for _, line := range lines {
					if strings.Trim(line, " │") == label {
						headings++
					}
				}
				if headings != 1 {
					t.Fatalf("narrow preview has %d headings named %q", headings, label)
				}
			}
			if i == 2 && (strings.Contains(plain, "append:") || strings.Contains(plain, "prepend:") || strings.Contains(plain, "remove:")) {
				t.Fatal("empty state presented placeholders as saved YAML")
			}
			m, _ = clickTarget(t, m, overrides.IncrementalEditID)
			if c := m.profileDialogs.customization; c.Page.Name != kind || c.Direct ||
				!strings.Contains(ansi.Strip(m.View().Content), "编辑"+label) || !hasAction(m.targets, overrides.YAMLTabID) {
				t.Fatal("edit did not open the existing editor with its edit title and YAML tab", c.Page.Name)
			}
			m, _ = update(m, special(tea.KeyEscape))
			if c := m.profileDialogs.customization; !c.IncrementalPreview() || c.Page.Focus != overrides.IncrementalEditID || b.saveCount != 0 {
				t.Fatal("cancel did not return to original edit action")
			}
			m, _ = update(m, special(tea.KeyEscape))
			if c := m.profileDialogs.customization; c.Page.Name != "hub" || c.Page.Focus != id {
				t.Fatal("back lost the selected row", c.Page)
			}
		}
	}
}

func TestWorkspaceNarrowKeyboardSelectsButDoesNotOpenUntilEnter(t *testing.T) {
	m, b := customizationFixtureModel(t)
	m, _ = update(m, tea.WindowSizeMsg{Width: 48, Height: 13})
	m.finishCustomization(t, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
	for range 4 {
		m, _ = update(m, special(tea.KeyDown))
	}
	groups := overrides.RowID(4)
	if c := m.profileDialogs.customization; c.Page.Name != "hub" || c.Page.Focus != groups {
		t.Fatal("arrow navigation should select and scroll without opening a detail")
	}
	findTarget(t, m, groups)
	m, _ = update(m, special(tea.KeySpace))
	if m.profileDialogs.customization.Page.Name != "hub" {
		t.Fatal("space opened the compact list selection")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.profileDialogs.customization.Page.Name != "delta-groups" || hasAction(m.targets, groups) {
		t.Fatal("Enter did not open single-pane groups preview")
	}
	m, _ = clickTarget(t, m, overrides.BackID)
	if m.profileDialogs.customization.Page.Focus != groups {
		t.Fatal("back lost focus")
	}
	findTarget(t, m, groups)
}

func TestWorkspaceIncrementalSaveRefreshesRawYAMLAndRetainsScroll(t *testing.T) {
	m, b := customizationFixtureModel(t)
	old := "# saved rule file\n" + strings.Repeat("# retained\n", 60) + "append: []\n"
	b.saved.Documents.Rules = old
	m.finishCustomization(t, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
	m, _ = click(m, findTarget(t, m, overrides.RowID(2)))
	m, _ = clickTarget(t, m, overrides.DocumentID)
	m, _ = update(m, special(tea.KeyPgDown))
	before := m.profileDialogs.customization.Inline.Viewport.YOffset()
	if before <= 0 {
		t.Fatal("fixture has no document scroll")
	}
	m, _ = clickTarget(t, m, overrides.IncrementalEditID)
	m, _ = clickTarget(t, m, overrides.YAMLTabID)
	edited := strings.ReplaceAll(old, "# retained", "# saved updated")
	m.profileDialogs.customization.Editor.YAML.SetValue(edited)
	m.profileDialogs.customization.Editor.YAMLChanged()
	m.layout()
	var cmd tea.Cmd
	m, cmd = update(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	m.finishCustomization(t, cmd)
	c := &m.profileDialogs.customization
	if c.Page.Name != "delta-rules" || c.Page.Focus != overrides.IncrementalEditID || b.saveCount != 1 ||
		c.SavedIncrementalYAML() != edited || c.Inline.Viewport.YOffset() != before ||
		!strings.Contains(ansi.Strip(m.View().Content), "# saved updated") {
		t.Fatalf("saved bytes, returned focus or scroll lost: page=%+v saves=%d scroll=%d want=%d", c.Page, b.saveCount, c.Inline.Viewport.YOffset(), before)
	}
}

func TestWorkspaceNarrowAggregateRetainsTabAndFocus(t *testing.T) {
	m := openWorkspaceFooterFixture(t, i18n.English, 80, 24)
	m.profileDialogs.customization.FullDiff = true
	m, _ = clickTarget(t, m, overrides.PreviewPrefix+"diff")
	m, _ = clickTarget(t, m, overrides.DocumentID)
	m, _ = update(m, special(tea.KeyEscape))
	if c := m.profileDialogs.customization; c.Page.Name != "hub" || c.Page.Focus != overrides.RailPreview {
		t.Fatal("return from config preview lost the configuration row")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if c := m.profileDialogs.customization; c.Page.Name != "preview" || c.Page.Focus != overrides.DocumentID || c.PreviewTab != "diff" {
		t.Fatal("config preview forgot its previously viewed tab and document focus")
	}
}
