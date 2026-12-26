package tui

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestIncrementalListHighlightsOrdinaryRowsAndPreservesEdits(t *testing.T) {
	for _, palette := range []struct {
		name, surface, hover, selection, addedRule, removed, ruleText, ruleDelete, restoreHover string
	}{
		{prefs.ThemeDark, modalBackground, theme.HoverBackground, theme.SelectionBackground, "#2c473c", "#53393f", theme.Foreground, theme.Error, theme.Accent},
		{prefs.ThemeLight, "#f8fafb", "#d9e4eb", theme.MistSelection, "#d8ecdd", "#f6dadd", theme.MistBody, theme.MistRed, theme.MistBlue},
	} {
		for _, category := range []string{"rules", "proxies", "groups"} {
			t.Run(palette.name+"/"+category, func(t *testing.T) {
				m, b := customizationFixtureModel(t)
				m.theme, m.colorProfile, m.noColor = palette.name, colorprofile.TrueColor, false
				// Leave the first source node unreferenced so this case exercises
				// the red deleted row rather than the reference guard.
				b.saved.ProfileOverrideEnabled = true
				b.saved.ProfileOverride = []byte("proxy-groups: [{name: choice, type: select, proxies: [DIRECT]}]\n")
				b.saved.Edits.Rules.Prepend = []string{"DOMAIN,before.example.invalid,DIRECT"}
				b.saved.Edits.Rules.Append = []string{"DOMAIN,after.example.invalid,REJECT"}
				for _, prepend := range []bool{true, false} {
					name := "after"
					if prepend {
						name = "before"
					}
					b.saved.Edits.Proxies = append(b.saved.Edits.Proxies, mihomo.OutboundEdit{
						Name: name, Action: mihomo.OutboundAdd, Prepend: prepend,
						Fields: map[string]any{"type": "socks5", "server": "192.0.2.1", "port": 1080},
					})
					b.saved.Edits.Groups = append(b.saved.Edits.Groups, mihomo.OutboundEdit{
						Name: name + "-group", Action: mihomo.OutboundAdd, Prepend: prepend,
						Fields: map[string]any{"type": "select", "proxies": []any{"DIRECT"}},
					})
				}
				m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 34})
				m = openWorkspaceEditorFromCard(t, m, category)
				var cmd tea.Cmd
				m.focusIncremental(overrides.ListID)
				m.layout()
				first := findTarget(t, m, overrides.RowID(0))
				second := findTarget(t, m, overrides.RowID(1))
				if first.H != 2 || second.H != 2 || second.Y != first.Y+first.H+1 || second.X != first.X || second.W != first.W {
					t.Fatalf("expected two-line items with one non-item row between them: %+v %+v", first, second)
				}
				gapY := first.Y + first.H
				for _, target := range m.targets {
					if target.X <= first.X+2 && first.X+2 < target.X+target.W && target.Y <= gapY && gapY < target.Y+target.H {
						t.Fatalf("list gap unexpectedly hits %+v", target)
					}
				}
				lastIndex := m.profileDialogs.customization.RowCount() - 1
				last := findTarget(t, m, overrides.RowID(lastIndex))
				const titleColumn = 5
				initial := themeViewCells(m)
				expectThemeColor(t, "added item background", initial.CellAt(last.X+2, last.Y).Style.Bg, palette.addedRule)
				m, _ = update(m, tea.MouseMotionMsg{X: last.X + titleColumn, Y: last.Y})
				screen := themeViewCells(m)
				for y := range 2 {
					expectThemeColor(t, "selected added item stays green", screen.CellAt(first.X+2, first.Y+y).Style.Bg, palette.addedRule)
					expectThemeColor(t, "original item background", screen.CellAt(second.X+2, second.Y+y).Style.Bg, palette.surface)
					expectThemeColor(t, "hovered custom item background", screen.CellAt(last.X+2, last.Y+y).Style.Bg, palette.addedRule)
				}
				expectThemeColor(t, "gap background", screen.CellAt(first.X+2, gapY).Style.Bg, palette.surface)
				expectThemeColor(t, "selected entry number", screen.CellAt(first.X+2, first.Y).Style.Fg, palette.ruleText)
				expectThemeColor(t, "hovered title", screen.CellAt(last.X+titleColumn, last.Y).Style.Fg, palette.ruleText)
				if screen.CellAt(first.X, first.Y).Content != "›" || screen.CellAt(last.X, last.Y).Content == "›" {
					t.Fatal("only the focused selection should show the selection marker")
				}
				actionID := overrides.OutboundActions.ID
				if category == "rules" {
					actionID = overrides.RuleActions.ID
				}
				{
					m, _ = update(m, tea.MouseMotionMsg{X: second.X + titleColumn, Y: second.Y})
					ordinary := themeViewCells(m)
					for y := range 2 {
						expectThemeColor(t, "both lines of hovered item", ordinary.CellAt(second.X+titleColumn, second.Y+y).Style.Bg, palette.hover)
					}
					top := ordinary.CellAt(second.X+titleColumn, gapY)
					bottom := ordinary.CellAt(second.X+titleColumn, second.Y+second.H)
					if top.Content != "▄" || bottom.Content != "▀" {
						t.Fatalf("hover edges = %q / %q", top.Content, bottom.Content)
					}
					expectThemeColor(t, "hover top", top.Style.Fg, palette.hover)
					expectThemeColor(t, "hover bottom", bottom.Style.Fg, palette.hover)
					ordinaryRemove := findTarget(t, m, actionID("remove", 1))
					m, _ = update(m, tea.MouseMotionMsg{X: ordinaryRemove.X + 1, Y: ordinaryRemove.Y})
					ordinaryButton := themeViewCells(m)
					for y := second.Y - 1; y <= second.Y+second.H; y++ {
						x := second.X + titleColumn
						if !ordinaryButton.CellAt(x, y).Equal(initial.CellAt(x, y)) {
							t.Fatalf("icon hover changed the ordinary row or its spacing at %d,%d", x, y)
						}
					}
					expectThemeColor(t, "ordinary delete icon hover still changes ink", ordinaryButton.CellAt(ordinaryRemove.X+1, ordinaryRemove.Y).Style.Fg, palette.ruleDelete)
					m, _ = update(m, tea.MouseWheelMsg{X: second.X + titleColumn, Y: second.Y, Button: tea.MouseWheelDown})
					selected := themeViewCells(m)
					expectThemeColor(t, "ordinary item uses the same selection background", selected.CellAt(second.X+titleColumn, second.Y).Style.Bg, palette.selection)
					expectThemeColor(t, "selected rule detail remains readable", selected.CellAt(second.X+titleColumn, second.Y+1).Style.Fg, palette.ruleText)
					if selected.CellAt(second.X, second.Y).Content != "›" {
						t.Fatal("scroll selection lost its marker")
					}
					m, _ = click(m, last)
					clicked := themeViewCells(m)
					for y := range 2 {
						expectThemeColor(t, "clicked added row stays green", clicked.CellAt(last.X+titleColumn, last.Y+y).Style.Bg, palette.addedRule)
					}
					if m.profileDialogs.customization.Page.Selected != lastIndex || clicked.CellAt(last.X, last.Y).Content == "›" || clicked.CellAt(second.X, second.Y).Content == "›" {
						t.Fatal("click should move the list position without leaving a keyboard marker")
					}

					remove := findTarget(t, m, actionID("remove", lastIndex))
					m, _ = update(m, tea.MouseMotionMsg{X: remove.X + 1, Y: remove.Y})
					action := themeViewCells(m)
					expectThemeColor(t, "added row stays green beside delete", action.CellAt(last.X+titleColumn, last.Y).Style.Bg, palette.addedRule)
					expectThemeColor(t, "delete button hover", action.CellAt(remove.X+1, remove.Y).Style.Bg, palette.addedRule)
					expectThemeColor(t, "delete icon retains its hover color", action.CellAt(remove.X+1, remove.Y).Style.Fg, palette.ruleDelete)

					for _, id := range []string{actionID("relocate", lastIndex), remove.ID} {
						m, _ = update(m, special(tea.KeyTab))
						button := findTarget(t, m, id)
						focused := themeViewCells(m)
						expectThemeColor(t, "focused added row stays green", focused.CellAt(last.X+titleColumn, last.Y).Style.Bg, palette.addedRule)
						expectThemeColor(t, "focused added action keeps the green surface", focused.CellAt(button.X+1, button.Y).Style.Bg, palette.addedRule)
						if focused.CellAt(button.X, button.Y).Content != "›" {
							t.Fatalf("the focused action %s lost its marker", id)
						}
					}

					m, cmd = click(m, findTarget(t, m, actionID("remove", 1)))
					m.finishCustomization(t, cmd)
					second = findTarget(t, m, overrides.RowID(1))
					deleted := themeViewCells(m)
					for y := range 2 {
						expectThemeColor(t, "selected deleted row stays red", deleted.CellAt(second.X+titleColumn, second.Y+y).Style.Bg, palette.removed)
					}
					if deleted.CellAt(second.X, second.Y).Content == "›" {
						t.Fatal("deleting with the mouse left a keyboard marker on the row")
					}
					restore := findTarget(t, m, actionID("restore", 1))
					m, _ = update(m, special(tea.KeyTab))
					m, _ = update(m, tea.MouseMotionMsg{X: restore.X + 1, Y: restore.Y})
					restoring := themeViewCells(m)
					expectThemeColor(t, "restore button hover", restoring.CellAt(restore.X+1, restore.Y).Style.Bg, palette.removed)
					expectThemeColor(t, "removed row stays red beside restore", restoring.CellAt(second.X+titleColumn, second.Y).Style.Bg, palette.removed)
					expectThemeColor(t, "restore hover ink remains visible", restoring.CellAt(restore.X+1, restore.Y).Style.Fg, palette.restoreHover)
					if restoring.CellAt(restore.X, restore.Y).Content != "›" {
						t.Fatal("the focused restore action lost its marker")
					}
					m, cmd = update(m, special(tea.KeyEnter))
					m.finishCustomization(t, cmd)
					second = findTarget(t, m, overrides.RowID(1))
					restored := themeViewCells(m)
					expectThemeColor(t, "restored source row uses ordinary selection", restored.CellAt(second.X+titleColumn, second.Y).Style.Bg, palette.selection)
					if restored.CellAt(second.X, second.Y).Content != "›" {
						t.Fatal("the restored row lost its selection marker")
					}
				}
			})
		}
	}
}

func TestIncrementalRuleAddedColorsRespectTerminalProfile(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	backend.saved.Edits.Rules.Append = []string{"DOMAIN,added.example.invalid,REJECT"}
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 34})
	m.loadIncremental(t, backend.snapshot.Applied, "rules")
	m.focusIncremental(overrides.ListID)
	for _, tc := range []struct {
		name       string
		profile    colorprofile.Profile
		background color.Color
	}{
		{prefs.ThemeDark, colorprofile.ANSI256, ansi.IndexedColor(236)},
		{prefs.ThemeLight, colorprofile.ANSI256, ansi.IndexedColor(194)},
		{prefs.ThemeDark, colorprofile.ANSI, ansi.BasicColor(0)},
		{prefs.ThemeLight, colorprofile.ANSI, ansi.BasicColor(7)},
		{prefs.ThemeDark, colorprofile.ASCII, nil},
	} {
		t.Run(tc.name+"/"+tc.profile.String(), func(t *testing.T) {
			m.theme, m.colorProfile, m.noColor = tc.name, tc.profile, false
			m.hover = ""
			m.layout()
			added := findTarget(t, m, overrides.RowID(1))
			plain := themeViewCells(m)
			if got := plain.CellAt(added.X+2, added.Y).Style.Bg; got != tc.background {
				t.Fatalf("base added-rule swatch got %v (%T), want %v", got, got, tc.background)
			}
			m, _ = update(m, tea.MouseMotionMsg{X: added.X + 2, Y: added.Y})
			hovered := themeViewCells(m)
			if got := hovered.CellAt(added.X+2, added.Y).Style.Bg; got != tc.background {
				t.Fatalf("hover added-rule swatch got %v (%T), want %v", got, got, tc.background)
			}
			m, _ = click(m, added)
			clicked := themeViewCells(m)
			if clicked.CellAt(added.X+2, added.Y).Style.Bg != tc.background || clicked.CellAt(added.X, added.Y).Content == "›" {
				t.Fatal("click should preserve the added background without a focus marker")
			}
			m, _ = update(m, special(tea.KeyEnd))
			selected := themeViewCells(m)
			if got := selected.CellAt(added.X+2, added.Y).Style.Bg; got != tc.background ||
				selected.CellAt(added.X, added.Y).Content != "›" {
				t.Fatalf("selection replaced the added background or marker, got %v (%T), want %v", got, got, tc.background)
			}
		})
	}
}

func TestIncrementalRuleFilterUsesUnlabeledSharedInput(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height int
	}{
		{"visual split", 128, 36},
		{"visual stacked", 80, 24},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			m.locale = i18n.New(i18n.Chinese)
			backend.saved.Edits.Rules.Prepend = []string{"DOMAIN,alpha.example.invalid,DIRECT", "DOMAIN,beta.example.invalid,REJECT"}
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			m.loadIncremental(t, backend.snapshot.Applied, "rules")
			// The stacked list is below the form and may start offscreen.
			if tc.width < 100 {
				m.focusIncremental(overrides.FilterID)
				m.layout()
			}
			field := findTarget(t, m, overrides.FilterID)
			body := ansi.Strip(m.View().Content)
			lines := strings.Split(body, "\n")
			line := layout.Slice(lines[field.Y+1], field.X, field.X+field.W)
			if field.H != 3 || field.W > widget.MaxInputWidth || field.InputWidth != widget.InputTextWidth(field.W, 9, true) ||
				!strings.HasPrefix(layout.Slice(lines[field.Y], field.X, field.X+1), "╭") || !strings.HasPrefix(line, "│ 筛选条件") ||
				!strings.Contains(line, " Aa ab .*") || m.profileDialogs.customization.Editor.Input(overrides.FilterID).Placeholder != m.tr("rules.search_placeholder") ||
				strings.Contains(body, m.incrementalLabel("filter")) {
				t.Fatalf("expected the full shared search input without a caption: %+v, %q", field, line)
			}
			count := findTarget(t, m, overrides.ListID)
			if count.X < field.X+field.W || strings.TrimSpace(layout.Slice(lines[count.Y], count.X, count.X+count.W)) != "3" {
				t.Fatalf("unfiltered total belongs outside the frame: field %+v, count %+v", field, count)
			}
			m, _ = click(m, field)
			m, _ = update(m, paste("beta"))
			field = findTarget(t, m, overrides.FilterID)
			cursor := m.View().Cursor
			if c := &m.profileDialogs.customization; c.Page.Focus != overrides.FilterID || c.Editor.Input(overrides.FilterID).Value() != "beta" ||
				cursor == nil || cursor.X != field.X+2+len("beta") || cursor.Y != field.Y+1 {
				t.Fatalf("the filter did not retain mouse focus, input and its cursor: %+v", cursor)
			}
			m, _ = update(m, special(tea.KeyEnter))
			if c := &m.profileDialogs.customization; c.Page.Focus != overrides.ListID || c.Page.Selected != 1 || m.View().Cursor != nil ||
				!hasAction(m.targets, overrides.RowID(1)) || hasAction(m.targets, overrides.RowID(0)) {
				t.Fatal("Enter should focus the only filtered rule and hide the input cursor")
			}
		})
	}
}

func TestIncrementalListNavigationKeepsUncoloredSelection(t *testing.T) {
	m, b := customizationFixtureModel(t)
	m.noColor = true
	b.saved.Edits.Rules.Prepend = []string{"DOMAIN,fixture.example.invalid,DIRECT"}
	b.saved.Edits.Rules.Append = []string{"DOMAIN,another.example.invalid,REJECT"}
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 24})
	m.finishCustomization(t, m.openProfileCustomizationPage("p-stable-profile-id", "profile-card", "rules"))
	m.focusIncremental(overrides.ListID)
	m.layout()
	m, _ = update(m, special(tea.KeyDown))
	second := findTarget(t, m, overrides.RowID(1))
	m, _ = update(m, tea.MouseWheelMsg{X: second.X + 2, Y: second.Y + 1, Button: tea.MouseWheelDown})
	for _, index := range []int{2, 1} {
		target := findTarget(t, m, overrides.RowID(index))
		screen := themeViewCells(m)
		if marker := screen.CellAt(target.X, target.Y); marker.Content != "›" || marker.Style.Bg != nil {
			t.Fatalf("uncolored selection lost its marker on item %d", index)
		}
		m, _ = update(m, special(tea.KeyUp))
	}
}

// Capture all filtered row IDs, including entries outside a short viewport.
func filteredEditorRows(m Model) []int {
	c := &m.profileDialogs.customization
	m.profileDialogs.detachEditors()
	block := m.overrideView().List(80, 8+2*c.RowCount(), false)
	var ids []int
	for _, t := range block.Targets {
		if i, ok := overrides.RowIndex(t.ID); ok {
			ids = append(ids, i)
		}
	}
	return ids
}
