package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestIncrementalRuleRestoresAllMatchingTextWithoutChangingOtherEdits(t *testing.T) {
	const repeated = "DOMAIN,duplicate.example.invalid,DIRECT"
	const head = "DOMAIN,added.example.invalid,DIRECT"
	const tail = "DOMAIN,tail.example.invalid,REJECT"
	const source = "rules:\n  - " + repeated + "\n  - DOMAIN,other.example.invalid,DIRECT\n  - " + repeated + "\n  - " + repeated + "\n  - MATCH,DIRECT\n"
	m, backend := customizationFixtureModel(t)
	backend.saved.ProfileOverride = []byte(source)
	backend.saved.HasProfileOverride, backend.saved.ProfileOverrideEnabled = true, true
	backend.saved.Edits.Rules = mihomo.RuleEdits{
		Prepend: []string{head}, Append: []string{tail},
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m.loadIncremental(t, backend.snapshot.Applied, "rules")
	const firstIndex, secondIndex, thirdIndex = 1, 3, 4
	assertRows := func(removed bool) {
		t.Helper()
		c := &m.profileDialogs.customization
		rows := c.Rules()
		if len(rows) != 7 || rows[0].Text != head || rows[len(rows)-1].Text != tail ||
			rows[firstIndex].Text != repeated || rows[secondIndex].Text != repeated || rows[thirdIndex].Text != repeated ||
			rows[firstIndex].Removed != removed || rows[secondIndex].Removed != removed || rows[thirdIndex].Removed != removed {
			t.Fatalf("editor lost original placement, neighbors or occurrence: %+v", rows)
		}
		count := 3
		if removed {
			count = 0
		}
		got := 0
		for _, row := range c.Draft.View.Rules {
			if row.Text == repeated {
				got++
			}
		}
		if got != count {
			t.Fatalf("effective rules contain %d duplicate occurrences, want %d", got, count)
		}
	}
	assertRows(false)
	m.clickCustomization(t, overrides.RuleActions.ID("remove", secondIndex))
	assertRows(true)
	if got := m.profileDialogs.customization.Draft.Edits.Rules.Remove; !slices.Equal(got, []string{repeated}) {
		t.Fatalf("clicking an occurrence should record one exact-text removal: %+v", got)
	}
	if m.profileDialogs.customization.Page.Selected != secondIndex {
		t.Fatal("deleting a source rule moved selection away from its editor row")
	}
	if hasAction(m.targets, overrides.RuleActions.ID("remove", secondIndex)) || hasAction(m.targets, overrides.RuleActions.ID("relocate", secondIndex)) {
		t.Fatal("a removed source rule should only offer restoration")
	}

	m.focusIncremental(overrides.FilterID)
	m, _ = update(m, paste("duplicate.example.invalid"))
	if got := filteredEditorRows(m); !slices.Equal(got, []int{firstIndex, secondIndex, thirdIndex}) {
		t.Fatalf("filter lost removed rules or shifted their indices: %v", got)
	}
	m, _ = update(m, special(tea.KeyEnter)) // Filter -> list.
	m, _ = update(m, special(tea.KeyDown))  // Filter changes select the first match.
	m, _ = update(m, special(tea.KeyTab))   // List -> selected removed occurrence's restore action.
	if got := m.profileDialogs.customization.Page.Focus; got != overrides.RuleActions.ID("restore", secondIndex) {
		t.Fatalf("Tab should focus restore for occurrence two: %q", got)
	}
	m, cmd := update(m, special(tea.KeyEnter))
	m.finishCustomization(t, cmd)
	assertRows(false)
	staged := m.profileDialogs.customization.Draft.Edits.Rules
	if len(staged.Remove) != 0 || !slices.Equal(staged.Prepend, []string{head}) || !slices.Equal(staged.Append, []string{tail}) {
		t.Fatalf("restoring the text group disturbed its surrounding edits: %+v", staged)
	}
	if backend.saveCount != 0 || len(backend.saved.Edits.Rules.Remove) != 0 {
		t.Fatal("restoring a rule must remain a draft operation until explicit Save")
	}
}

func TestIncrementalRuleRemovalKeepsItsRedUnderSelectionAndFocus(t *testing.T) {
	for _, palette := range []struct{ name, red, selected, ink, restoreHover string }{
		{prefs.ThemeDark, "#53393f", theme.SelectionBackground, theme.Foreground, theme.Accent},
		{prefs.ThemeLight, "#f6dadd", theme.MistSelection, theme.MistBody, theme.MistBlue},
	} {
		t.Run(palette.name, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			m.theme, m.colorProfile, m.noColor = palette.name, colorprofile.TrueColor, false
			backend.saved.Edits.Rules.Prepend = []string{"DOMAIN,added.example.invalid,DIRECT"}
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
			m.loadIncremental(t, backend.snapshot.Applied, "rules")
			const index = 1 // The original MATCH rule follows the added domain.
			checkRow := func(step, background, marker string) {
				t.Helper()
				row := findTarget(t, m, overrides.RowID(index))
				screen := themeViewCells(m)
				for y := range 2 {
					for _, x := range []int{0, 2, 5, row.W - 2} {
						expectThemeColor(t, step+" background", screen.CellAt(row.X+x, row.Y+y).Style.Bg, background)
					}
				}
				expectThemeColor(t, step+" rule type", screen.CellAt(row.X+5, row.Y+1).Style.Fg, palette.ink)
				if strings.TrimSpace(screen.CellAt(row.X, row.Y).Content) != marker {
					t.Fatalf("%s: wrong row selection marker", step)
				}
			}
			row := findTarget(t, m, overrides.RowID(index))
			m, _ = click(m, row)
			m, _ = update(m, tea.MouseMotionMsg{})
			if screen := themeViewCells(m); screen.CellAt(row.X, row.Y).Content == "›" {
				t.Fatal("click left a keyboard marker on the original rule")
			}
			m, _ = update(m, special(tea.KeyEnd))
			checkRow("before delete", palette.selected, "›")
			m.clickCustomization(t, overrides.RuleActions.ID("remove", index))
			row = findTarget(t, m, overrides.RowID(index))
			clicked := themeViewCells(m)
			expectThemeColor(t, "clicked delete", clicked.CellAt(row.X+5, row.Y).Style.Bg, palette.red)
			if clicked.CellAt(row.X, row.Y).Content == "›" {
				t.Fatal("draft update left a keyboard marker on the deleted rule")
			}
			m, _ = update(m, special(tea.KeyEnd))
			checkRow("focused deleted rule", palette.red, "›")

			row = findTarget(t, m, overrides.RowID(index))
			m, _ = update(m, tea.MouseWheelMsg{X: row.X + 2, Y: row.Y, Button: tea.MouseWheelUp})
			if m.profileDialogs.customization.Page.Selected != 0 {
				t.Fatal("wheel should select the previous rule")
			}
			row = findTarget(t, m, overrides.RowID(index))
			m, _ = update(m, tea.MouseWheelMsg{X: row.X + 2, Y: row.Y, Button: tea.MouseWheelDown})
			checkRow("reselected by wheel", palette.red, "›")
			row = findTarget(t, m, overrides.RowID(index))
			restore := findTarget(t, m, overrides.RuleActions.ID("restore", index))
			m.noColor = true
			if plain := themeViewCells(m); plain.CellAt(row.X, row.Y).Content != "›" || plain.CellAt(restore.X+1, restore.Y).Content != "↶" {
				t.Fatal("uncolored selection lost the row marker or restore glyph")
			}
			m.noColor = false
			m, _ = update(m, special(tea.KeyTab))
			checkRow("focused restore", palette.red, "")
			if focused := themeViewCells(m); focused.CellAt(restore.X, restore.Y).Content != "›" || focused.CellAt(restore.X+1, restore.Y).Content != "↶" {
				t.Fatal("Tab should focus the restore glyph without hiding it")
			}
			m, _ = update(m, tea.MouseMotionMsg{X: restore.X + 1, Y: restore.Y})
			checkRow("focused and hovered restore", palette.red, "")
			expectThemeColor(t, "restore hover ink", themeViewCells(m).CellAt(restore.X+1, restore.Y).Style.Fg, palette.restoreHover)
			m, cmd := update(m, special(tea.KeyEnter))
			m.finishCustomization(t, cmd)
			checkRow("restored", palette.selected, "›")
		})
	}
}

func TestIncrementalRuleRemovedStatusUsesYAMLInAdvancedAndRemainsRestorableInVisual(t *testing.T) {
	for _, palette := range []struct{ name, surface, restoreHover string }{
		{prefs.ThemeDark, "#53393f", theme.Accent}, {prefs.ThemeLight, "#f6dadd", theme.MistBlue},
	} {
		t.Run(palette.name, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			m.theme, m.colorProfile, m.noColor = palette.name, colorprofile.TrueColor, false
			backend.saved.Edits.Rules.Prepend = []string{"DOMAIN,added.example.invalid,DIRECT"}
			backend.saved.Edits.Rules.Remove = []string{"MATCH,DIRECT"}
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
			m.loadIncremental(t, backend.snapshot.Applied, "rules")
			row := findTarget(t, m, overrides.RowID(1))
			restore := findTarget(t, m, overrides.RuleActions.ID("restore", 1))
			visual := themeViewCells(m)
			for y := range 2 {
				expectThemeColor(t, "removed rule background", visual.CellAt(row.X+2, row.Y+y).Style.Bg, palette.surface)
			}
			if visual.CellAt(restore.X+1, restore.Y).Content != "↶" {
				t.Fatal("removed row lacks the restore glyph")
			}
			for _, pos := range [][2]int{{row.X + 2, row.Y + 1}, {restore.X + 1, restore.Y}} {
				m, _ = update(m, tea.MouseMotionMsg{X: pos[0], Y: pos[1]})
				hovered := themeViewCells(m)
				for y := range 2 {
					expectThemeColor(t, "removed rule background stays red on hover", hovered.CellAt(row.X+2, row.Y+y).Style.Bg, palette.surface)
				}
			}
			expectThemeColor(t, "restore icon hover still changes ink", themeViewCells(m).CellAt(restore.X+1, restore.Y).Style.Fg, palette.restoreHover)
			m.noColor = true
			if themeViewCells(m).CellAt(restore.X+1, restore.Y).Content != "↶" {
				t.Fatal("removed row is not identifiable without color")
			}
			m.noColor = false
			m, _ = click(m, otherIncrementalModeTab(t, m))
			yaml := m.profileDialogs.customization.Editor.YAML.Value()
			decoded, err := mihomo.DecodeRuleEditorYAML([]byte(yaml))
			if err != nil || !strings.Contains(yaml, "\nremove:\n") || !slices.Equal(decoded.Remove, []string{"MATCH,DIRECT"}) || strings.Contains(yaml, "occurrence:") {
				t.Fatalf("advanced editor should expose the root removal entry: %q", yaml)
			}
			if hasAction(m.targets, overrides.RowID(1)) || hasAction(m.targets, restore.ID) {
				t.Fatal("advanced mode should show only the YAML, not removal rows or actions")
			}
			m, _ = click(m, otherIncrementalModeTab(t, m))
			preview := themeViewCells(m)
			row = findTarget(t, m, overrides.RowID(1))
			restore = findTarget(t, m, restore.ID)
			if preview.CellAt(restore.X+1, restore.Y).Content != "↶" {
				t.Fatal("returning to the visual editor should restore its rule actions")
			}
			expectThemeColor(t, "visual removed rule background", preview.CellAt(row.X+2, row.Y).Style.Bg, palette.surface)
		})
	}
}
