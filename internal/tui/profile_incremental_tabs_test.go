package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func otherIncrementalModeTab(t *testing.T, m Model) layout.Region {
	t.Helper()
	if m.profileDialogs.customization.Editor.Mode == overrides.YAMLMode {
		return findTarget(t, m, overrides.FormTabID)
	}
	return findTarget(t, m, overrides.YAMLTabID)
}

func TestIncrementalTabsKeepSelectionAndFocusSeparate(t *testing.T) {
	for _, tc := range []struct {
		lang, page, form, preference, selected string
		width, height                          int
	}{
		{i18n.Chinese, "rules", "表单", prefs.ThemeDark, theme.ButtonSelectedBackground, 128, 36},
		{i18n.English, "groups", "Form", prefs.ThemeLight, theme.MistSelection, 80, 24},
		{i18n.Chinese, "proxies", "表单", prefs.ThemeDark, theme.ButtonSelectedBackground, 28, 20},
	} {
		t.Run(tc.page, func(t *testing.T) {
			m, b := customizationFixtureModel(t)
			m.locale = i18n.New(tc.lang)
			m.theme, m.colorProfile, m.noColor = tc.preference, colorprofile.TrueColor, false
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			m.loadIncremental(t, b.snapshot.Applied, tc.page)
			form, yaml := findTarget(t, m, overrides.FormTabID), findTarget(t, m, overrides.YAMLTabID)
			if form.Y != yaml.Y || form.X+form.W != yaml.X || form.W != yaml.W {
				t.Fatalf("mode tabs should be side by side and equally wide: %+v %+v", form, yaml)
			}
			label := func(hit layout.Region) string {
				row := strings.Split(m.View().Content, "\n")[hit.Y]
				return ansi.Strip(ansi.Cut(row, hit.X, hit.X+hit.W))
			}
			if !strings.Contains(label(form), tc.form) || !strings.Contains(label(yaml), "YAML") {
				t.Fatal("both tab labels should be visible")
			}
			selected := func(hit layout.Region) {
				t.Helper()
				expectThemeColor(t, "selected tab", themeViewCells(m).CellAt(hit.X+hit.W/2, hit.Y).Style.Bg, tc.selected)
			}
			selected(form)
			m.focusIncremental(overrides.FormTabID)
			m, _ = update(m, special(tea.KeyRight))
			if c := m.profileDialogs.customization; c.Page.Focus != overrides.YAMLTabID || c.Editor.Mode != overrides.FormMode {
				t.Fatal("arrow should move focus without switching mode")
			}
			selected(form)
			m, _ = update(m, special(tea.KeyEnter))
			selected(yaml)
			if findTarget(t, m, overrides.FormTabID) != form || findTarget(t, m, overrides.YAMLTabID) != yaml {
				t.Fatal("switching mode moved the tabs")
			}

			m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
			const invalid = "prepend: ["
			m, _ = update(m, tea.PasteMsg{Content: invalid})
			m, cmd := click(m, yaml)
			if c := m.profileDialogs.customization; cmd != nil || c.Editor.YAML.Value() != invalid || !c.HasUnstagedYAML() {
				t.Fatal("reselecting YAML lost or applied the unsaved text")
			}
			m, cmd = click(m, form)
			if c := m.profileDialogs.customization; cmd != nil || c.Editor.YAML.Value() != invalid || c.Editor.Mode != overrides.YAMLMode || m.failure == "" {
				t.Fatal("invalid YAML should stay selected, keep its text and show the validation error")
			}
			m.noColor, m.colorProfile = true, colorprofile.ASCII
			m.layout()
			if !strings.Contains(label(yaml), "*") || strings.Contains(label(form), "*") {
				t.Fatal("monochrome rendering did not identify the selected tab")
			}
		})
	}
}
