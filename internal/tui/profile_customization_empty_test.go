package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestWorkspaceEmptyDetailsCenterBetweenTitleAndFooter(t *testing.T) {
	for _, width := range []int{118, 80} {
		for _, language := range []string{i18n.Chinese, i18n.English} {
			for _, pane := range []struct {
				name, key, action string
				item, groupRows   int
			}{
				{"local", "no_yaml", overrides.EditID, overrides.ProfileItem, 1},
				{"global", "no_yaml", overrides.EditID, -1, 2},
				{"rules", "empty_rules", overrides.IncrementalEditID, overrides.RulesItem, 1},
				{"nodes", "empty_proxies", overrides.IncrementalEditID, overrides.ProxiesItem, 1},
				{"groups", "empty_groups", overrides.IncrementalEditID, overrides.GroupsItem, 1},
			} {
				t.Run(fmt.Sprintf("%d/%s/%s", width, language, pane.name), func(t *testing.T) {
					m, b := customizationFixtureModel(t)
					m.locale = i18n.New(language)
					m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 24})
					isGlobal := pane.item < 0
					if isGlobal {
						m.finishCustomization(t, m.openGlobalOverride())
					} else {
						m.finishCustomization(t, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
						m, _ = click(m, findTarget(t, m, overrides.RowID(pane.item)))
					}
					x, end := widget.DialogPadding, width-widget.DialogPadding
					body := 3 // Below dialog title and divider; 24 rows isn't floating.
					wide := m.customizationWide() && !isGlobal
					if wide {
						rail := findTarget(t, m, overrides.BackID)
						x = rail.X + rail.W + 3
					}
					if !wide && !isGlobal {
						body++ // Detail title, omitted when the rail already labels the pane.
					}
					closeID := overrides.CloseID
					if isGlobal {
						closeID = overrides.BackID
					}
					footer := findTarget(t, m, closeID).Y
					rows := strings.Split(ansi.Strip(m.View().Content), "\n")
					notice := m.tr("customization.workspace." + pane.key)
					assertWorkspaceTextCentered(t, rows, x, end, body+(footer-body-pane.groupRows)/2-1, notice)
					if isGlobal {
						assertWorkspaceTextCentered(t, rows, x, end, body+(footer-body-pane.groupRows)/2, m.tr("customization.workspace.empty_global_hint"))
					}
					action := findTarget(t, m, pane.action)
					if action.Y != footer {
						t.Fatal("existing footer action moved into the empty state", action)
					}
					if pane.name == "local" {
						assertCustomizationReadingOrder(t, m, []string{overrides.CloseID, overrides.EditID})
						if strings.Count(strings.Join(rows, "\n"), m.tr("customization.workspace.edit_local")) != 1 {
							t.Fatalf("Edit must occur only once: %+v", action)
						}
					}
					if hasAction(m.targets, overrides.DocumentID) || b.overrideWrites != 0 {
						t.Fatal("empty preview unexpectedly had a document or made a write")
					}
				})
			}
		}
	}
}

func assertWorkspaceTextCentered(t *testing.T, rows []string, left, right, y int, want string) {
	t.Helper()
	if y < 0 || y >= len(rows) {
		t.Fatalf("expected row %d outside screen", y)
	}
	line := ansi.Cut(rows[y], left, right)
	x := (right - left - ansi.StringWidth(want)) / 2
	if x < 0 || ansi.Cut(line, x, x+ansi.StringWidth(want)) != want || strings.TrimSpace(line) != want {
		t.Fatalf("row %d not centered at column %d: got %q, want %q", y, left+x, line, want)
	}
}

func TestWorkspaceEmptyLocalKeepsCreateAndCloseInShortTerminal(t *testing.T) {
	m, b := customizationFixtureModel(t)
	m.locale = i18n.New(i18n.English)
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m.finishCustomization(t, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
	m, _ = click(m, findTarget(t, m, overrides.RowID(overrides.ProfileItem)))
	focusCustomizationByTab(t, &m, overrides.EditID)
	for _, height := range []int{9, 8} {
		m, _ = update(m, tea.WindowSizeMsg{Width: 24, Height: height})
		if m.profileDialogs.customization.Page.Focus != overrides.EditID {
			t.Fatal("resizing lost focus on the footer create button")
		}
		actions := []string{overrides.BackID, overrides.CloseID, overrides.EditID}
		assertCustomizationReadingOrder(t, m, actions)
		focusCustomizationByTab(t, &m, overrides.BackID)
		assertCustomizationTabs(t, &m, actions)
	}
	if b.overrideWrites != 0 {
		t.Fatal("resizing wrote an override")
	}
}
