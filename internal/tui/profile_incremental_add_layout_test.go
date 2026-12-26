package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestIncrementalAddLayoutUsesLocalizedCellWidths(t *testing.T) {
	for _, tc := range []struct{ lang, style string }{
		{i18n.English, prefs.IconsBasic}, {i18n.Chinese, prefs.IconsBasic},
		{i18n.English, prefs.IconsNerd}, {i18n.Chinese, prefs.IconsNerd},
	} {
		for _, page := range []string{"rules", "proxies", "groups"} {
			t.Run(tc.lang+"/"+tc.style+"/"+page, func(t *testing.T) {
				m, backend := customizationFixtureModel(t)
				m.locale = i18n.New(tc.lang)
				m.iconStyle = tc.style
				m.loadIncremental(t, backend.snapshot.Applied, page)
				fillIncrementalAddLayoutFixture(&m, page)
				nouns := map[string][2]string{"rules": {"rules", "规则"}, "proxies": {"nodes", "节点"}, "groups": {"groups", "代理组"}}
				noun := nouns[page]
				prepend, appendPrefix := "⤒ ", "⤓ "
				if tc.style == prefs.IconsNerd {
					prepend, appendPrefix = m.icons().Glyph(widget.IconPrepend)+"  ", m.icons().Glyph(widget.IconAppend)+"  "
				}
				labels := []string{prepend + "Prepend " + noun[0], appendPrefix + "Append " + noun[0]}
				if tc.lang == i18n.Chinese {
					labels = []string{prepend + "添加前置" + noun[1], appendPrefix + "添加后置" + noun[1]}
				}
				ids := []string{overrides.PrependID, overrides.AppendID}
				widths := []int{ansi.StringWidth(labels[0]) + 3, ansi.StringWidth(labels[1]) + 3}
				pairWidth := widths[0] + widths[1] + 1
				for _, tc := range []struct {
					width int
					stack bool
				}{{80, false}, {pairWidth, false}, {pairWidth - 1, true}, {min(widths[0], widths[1]), true}} {
					block := m.overrideView().AddButtons(tc.width)
					wantRows := 1
					if tc.stack {
						wantRows = 2
					}
					if len(block.Lines) != wantRows || len(block.Targets) != 2 {
						t.Fatalf("width %d, expected %d rows with both buttons: %+v", tc.width, wantRows, block)
					}
					for i, hit := range block.Targets {
						x, y := 0, 0
						if tc.stack {
							y = i
						} else if i == 1 {
							x = widths[0] + 1
						}
						if hit.ID != ids[i] || hit.X != x || hit.Y != y || hit.W != min(widths[i], tc.width) || hit.H != 1 {
							t.Fatalf("width %d: misplaced or stretched button %d: %+v", tc.width, i, hit)
						}
						label := labels[i]
						if hit.W < widths[i] {
							label = layout.Crop(label, hit.W-3)
						}
						button := m.modalButton(ids[i], label, widget.ButtonModalAccent, m.profileDialogs.customization.Page.Focus)
						button.Options.Compact = true
						if face := layout.Slice(block.Lines[y], x, x+hit.W); ansi.Strip(face) != ansi.Strip(widget.Button(label, button.Options)) ||
							!strings.Contains(face, widget.Button(label, button.Options)) {
							t.Fatalf("width %d: wrong label, button style or hit extent: %q", tc.width, face)
						}
					}
				}
			})
		}
	}
}

func TestVisualAddButtonsStayBelowInputsAndInTabOrder(t *testing.T) {
	for _, tc := range []struct{ page, fullWidthField, lastField string }{
		{"rules", overrides.RuleContentID, overrides.PolicyID},
		{"proxies", overrides.LinksID, overrides.LinksID},
		{"groups", overrides.GroupNameID, overrides.MembersID},
	} {
		t.Run(tc.page, func(t *testing.T) {
			m, _ := customizationFixtureModel(t)
			m.locale = i18n.New(i18n.Chinese)
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
			m = openWorkspaceEditorFromCard(t, m, tc.page)
			fillIncrementalAddLayoutFixture(&m, m.profileDialogs.customization.Page.Name)
			input := findTarget(t, m, tc.fullWidthField)
			last := findTarget(t, m, tc.lastField)
			prepend, appendHit := findTarget(t, m, overrides.PrependID), findTarget(t, m, overrides.AppendID)
			if prepend.X != input.X || prepend.Y != last.Y+last.H+1 ||
				appendHit.X != prepend.X+prepend.W+1 || appendHit.Y != prepend.Y {
				t.Fatalf("wide buttons should start at the left just after inputs: %+v %+v vs %+v", prepend, appendHit, last)
			}
			if footer := m.overrideView().Buttons(); footer[1].Options.Kind != widget.ButtonPrimary {
				t.Fatal("Save should remain the primary action")
			}
			m, _ = update(m, tea.WindowSizeMsg{Width: 28, Height: 20})
			prepend, appendHit = findTarget(t, m, overrides.PrependID), findTarget(t, m, overrides.AppendID)
			if prepend.X != appendHit.X || appendHit.Y != prepend.Y+1 {
				t.Fatalf("narrow buttons should stack from the same left edge: %+v %+v", prepend, appendHit)
			}
			m.focusIncremental(tc.lastField)
			for _, id := range []string{overrides.PrependID, overrides.AppendID, overrides.FilterID} {
				m, _ = update(m, special(tea.KeyTab))
				if focus := m.profileDialogs.customization.Page.Focus; focus != id {
					t.Fatalf("Tab focused %q, expected %q", focus, id)
				}
			}
			m, _ = click(m, otherIncrementalModeTab(t, m))
			focus := m.incrementalFocusOrder()
			if slices.Contains(focus, overrides.PrependID) || slices.Contains(focus, overrides.AppendID) {
				t.Fatal("the Advanced editor must not contain the visual add buttons")
			}
		})
	}
}

func fillIncrementalAddLayoutFixture(m *Model, page string) {
	e := &m.profileDialogs.customization.Editor
	switch page {
	case "rules":
		e.Input(overrides.RuleContentID).SetValue("fixture.example.invalid")
	case "proxies":
		e.Area(overrides.LinksID).SetValue("socks5://192.0.2.1:1080#fixture")
	case "groups":
		e.Input(overrides.GroupNameID).SetValue("fixture")
		e.Members = []string{"DIRECT"}
	}
	m.layout()
}
