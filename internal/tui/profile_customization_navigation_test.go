package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func TestProfileCustomizationWorkspaceLayoutAndFocus(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height int
		wide          bool
	}{
		{name: "split", width: 120, height: 32, wide: true},
		{name: "stacked", width: 80, height: 24},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b := customizationFixtureModel(t)
			b.saved = app.ProfileCustomization{
				GlobalOverride:    []byte("dns:\n  nameserver: [223.5.5.5]\n"),
				ProfileOverride:   []byte("dns:\n  nameserver: [1.1.1.1]\n"),
				HasGlobalOverride: true, GlobalOverrideEnabled: true, HasProfileOverride: true,
				Edits: mihomo.ConfigEdits{Rules: mihomo.RuleEdits{
					Prepend: []string{"DOMAIN,work.example,DIRECT"},
					Append:  []string{"DOMAIN,after-match.example,DIRECT"},
				}},
			}
			m.openCustomizationMenu(t)
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			assertCanvas(t, m.View().Content, tc.width, tc.height)

			global := findTarget(t, m, overrides.RowID(0))
			rail := m.profileDialogs.customization.RailIDs(m.customizationWide())
			assertCustomizationReadingOrder(t, m, rail)
			if !tc.wide {
				assertCustomizationTabs(t, &m, append(rail, overrides.CloseID))
				if hasAction(m.targets, overrides.DocumentID) || hasAction(m.targets, overrides.PreviewPrefix+"source") {
					t.Fatal("narrow list unexpectedly painted aggregate preview")
				}
				m = enterAggregatePreview(t, m)
			} else if preview := findTarget(t, m, overrides.PreviewPrefix+"source"); preview.X < global.X+global.W {
				t.Fatalf("wide preview should sit beside the navigation: global=%+v preview=%+v", global, preview)
			}
			document, close := findTarget(t, m, overrides.DocumentID), findTarget(t, m, overrides.CloseID)
			if close.X+close.W != document.X+document.W || hasAction(m.targets, overrides.IncrementalEditID) ||
				hasAction(m.targets, overrides.PreviewPrefix+"rules") {
				t.Fatal("aggregate preview exposed a delta edit shortcut")
			}
			if screen := ansi.Strip(m.View().Content); m.profileDialogs.customization.PreviewTab != "effective" ||
				!strings.Contains(screen, "Final config") || !strings.Contains(screen, "223.5.5.5") {
				t.Fatalf("subscription preview did not show the final configuration by default:\n%s", screen)
			}

			title, raw, available := m.overrideView().Document()
			if title != "effective" || !available || !strings.Contains(string(raw), "work.example") ||
				!strings.Contains(string(raw), "MATCH,DIRECT") {
				t.Fatal("final configuration lost the effective rules")
			}

			focus := []string{overrides.PreviewPrefix + "source", overrides.PreviewPrefix + "effective",
				overrides.PreviewPrefix + "diff", overrides.PreviewPrefix + "diagnostics", overrides.DocumentID}
			if tc.wide {
				focus = append(rail, focus...)
			} else {
				focus = append(focus, overrides.BackID)
			}
			focus = append(focus, overrides.CloseID)
			focusCustomizationByTab(t, &m, focus[0])
			assertCustomizationTabs(t, &m, focus)
			focusCustomizationByTab(t, &m, overrides.PreviewPrefix+"diagnostics")
			m, _ = update(m, special(tea.KeyEnter))
			if screen := ansi.Strip(m.View().Content); m.form != customizationForm || !strings.Contains(screen, "An earlier MATCH rule") {
				t.Fatalf("diagnostics should open in the preview panel:\n%s", screen)
			}

			// Open global management directly, keeping diagnostics and the draft guard.
			if !tc.wide {
				m, _ = update(m, special(tea.KeyEscape))
			}
			global = findTarget(t, m, overrides.RowID(overrides.GlobalItem))
			m.profileDialogs.customization.Dirty = true
			m, cmd := click(m, global)
			if cmd != nil || m.profileDialogs.customization.Page.Name != "hub" ||
				!m.profileDialogs.customization.Dirty || m.failure != m.tr("customization.finish_draft") {
				t.Fatal("global management did not protect the unsaved profile draft")
			}
			m.profileDialogs.customization.Dirty = false
			m, cmd = click(m, findTarget(t, m, overrides.RowID(overrides.GlobalItem)))
			m.finishCustomization(t, cmd)
			screen := ansi.Strip(m.View().Content)
			if got := m.profileDialogs.customization.Page.Name; got != globalOverridePage ||
				hasAction(m.targets, overrides.RailID(false, overrides.GlobalItem)) ||
				!strings.Contains(screen, "223.5.5.5") || strings.Contains(screen, "1.1.1.1") {
				t.Fatalf("link did not open the independent global manager: %q\n%s", got, screen)
			}
			actions := []string{overrides.BackID, overrides.ToggleID, overrides.DeleteID, overrides.EditID}
			assertCustomizationReadingOrder(t, m, actions)
			assertCustomizationTabs(t, &m, append(actions, overrides.DocumentID, overrides.BackID))
			assertCustomizationTabs(t, &m, actions[:3])
			m, _ = update(m, special(tea.KeyEnter))
			if m.profileDialogs.customization.Page.Name != "confirm" || m.profileDialogs.customization.Page.Focus != overrides.BackID {
				t.Fatal("deleting an override must open a confirmation focused on Cancel")
			}
			m, _ = update(m, special(tea.KeyEnter))
			if !b.saved.HasGlobalOverride || b.overrideWrites != 0 || m.profileDialogs.customization.Page.Name != globalOverridePage {
				t.Fatal("the default action deleted the saved override")
			}
			m, _ = update(m, shiftTab())
			m, cmd = update(m, special(tea.KeyEnter))
			m.finishCustomization(t, cmd)
			m, cmd = update(m, special(tea.KeyEscape))
			m.finishCustomization(t, cmd)
			c := &m.profileDialogs.customization
			if b.overrideWrites != 1 || c.Page.Name != "hub" || c.Page.Focus != overrides.RowID(overrides.GlobalItem) ||
				c.Draft.GlobalOverrideEnabled || c.PreviewTab != "diagnostics" {
				t.Fatal("return from management did not refresh the status and restore the prior workspace and tab")
			}

			focusCustomizationByTab(t, &m, overrides.RowID(overrides.ProfileItem))
			m, _ = update(m, special(tea.KeyEnter))
			if screen := ansi.Strip(m.View().Content); !strings.Contains(screen, "1.1.1.1") || strings.Contains(screen, "223.5.5.5") {
				t.Fatalf("the disabled scope should retain and show its saved YAML:\n%s", screen)
			}
			if hasAction(m.targets, overrides.ToggleID) || hasAction(m.targets, overrides.DeleteID) ||
				b.saved.ProfileOverrideEnabled || strings.Contains(string(m.profileDialogs.customization.Draft.Effective), "1.1.1.1") {
				t.Fatal("a disabled local override should not have management controls or affect the effective config")
			}

			m, _ = update(m, special(tea.KeyEscape))
			if got := m.profileDialogs.customization.Page.Focus; got != overrides.RowID(1) {
				t.Fatalf("return from the scope focused %q, want the profile override entry", got)
			}
		})
	}
}

func focusCustomizationByTab(t *testing.T, m *Model, id string) {
	t.Helper()
	for range len(m.customizationFocusOrder()) {
		if m.profileDialogs.customization.Page.Focus == id {
			return
		}
		*m, _ = update(*m, special(tea.KeyTab))
	}
	t.Fatalf("Tab did not reach customization action %q", id)
}

func assertCustomizationTabs(t *testing.T, m *Model, ids []string) {
	t.Helper()
	for i, id := range ids {
		if i != 0 {
			*m, _ = update(*m, special(tea.KeyTab))
		}
		if got := m.profileDialogs.customization.Page.Focus; got != id {
			t.Fatalf("Tab focus = %q, want %q", got, id)
		}
	}
	for i := len(ids) - 2; i >= 0; i-- {
		*m, _ = update(*m, shiftTab())
		if got := m.profileDialogs.customization.Page.Focus; got != ids[i] {
			t.Fatalf("Shift+Tab focus = %q, want %q", got, ids[i])
		}
	}
	for range len(ids) - 1 {
		*m, _ = update(*m, special(tea.KeyTab))
	}
}

func assertCustomizationReadingOrder(t *testing.T, m Model, ids []string) {
	t.Helper()
	var last layout.Region
	for i, id := range ids {
		target := findTarget(t, m, id)
		if i != 0 && (target.Y < last.Y || target.Y == last.Y && target.X < last.X+last.W) {
			t.Fatalf("targets are not in visual order: %+v, %+v", last, target)
		}
		last = target
	}
}

func TestProfileCustomizationWorkspaceVisibleFocusAtCompactSizes(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height int
		draft         bool
	}{
		{name: "wide", width: 120, height: 24},
		{name: "narrow", width: 40, height: 16},
		{name: "compact", width: 24, height: 16},
		{name: "compact draft", width: 24, height: 16, draft: true},
	} {
		for _, lang := range []string{i18n.English, i18n.Chinese} {
			t.Run(lang+"/"+tc.name, func(t *testing.T) {
				m, _ := customizationFixtureModel(t)
				m.locale = i18n.New(lang)
				cmd := m.openProfileCustomization("p-stable-profile-id", "profile-card")
				m.finishCustomization(t, cmd)
				if tc.draft {
					c := &m.profileDialogs.customization
					c.Dirty, c.PreviewTab = true, "source"
				}
				m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
				ids := m.customizationFocusOrder()
				start := slices.Index(ids, m.profileDialogs.customization.Page.Focus)
				if start < 0 {
					t.Fatal("initial focus does not belong to the workspace")
				}
				ids = append(append([]string(nil), ids[start:]...), ids[:start]...)
				for _, id := range ids {
					if got := m.profileDialogs.customization.Page.Focus; got != id {
						t.Fatalf("focus = %q, want %q", got, id)
					}
					findTarget(t, m, id)
					m, _ = update(m, special(tea.KeyTab))
				}
			})
		}
	}
}
