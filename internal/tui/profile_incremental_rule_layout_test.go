package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func TestIncrementalRuleListDoesNotJumpWhenPreviewAddsStatus(t *testing.T) {
	for _, height := range []int{30, 31, 32, 44} {
		t.Run(fmt.Sprint(height), func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			var raw strings.Builder
			raw.WriteString("rules:\n  - DOMAIN,first.example.invalid,DIRECT\n")
			for i := range 18 {
				fmt.Fprintf(&raw, "  - DOMAIN,tail-%02d.example.invalid,DIRECT\n", i)
			}
			backend.saved.ProfileOverride = []byte(raw.String())
			backend.saved.HasProfileOverride, backend.saved.ProfileOverrideEnabled = true, true
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: height})
			m.loadIncremental(t, backend.snapshot.Applied, "rules")
			row := func() int {
				t.Helper()
				for y, line := range strings.Split(ansi.Strip(m.View().Content), "\n") {
					if strings.Contains(line, "first.exam") {
						return y
					}
				}
				t.Fatal("first rule not visible")
				return -1
			}
			start := row()
			for _, action := range []string{"remove", "restore"} {
				var cmd tea.Cmd
				m, cmd = clickTarget(t, m, overrides.RuleActions.ID(action, 0))
				if got := row(); !m.busy || got != start {
					t.Fatalf("%s preview: first row moved from %d to %d (busy=%t)", action, start, got, m.busy)
				}
				m.finishCustomization(t, cmd)
				if got := row(); got != start {
					t.Fatalf("%s finished: first row moved from %d to %d", action, start, got)
				}
			}
		})
	}
}

func TestIncrementalAddButtonsUseBoundaryArrows(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		for _, category := range []string{"rules", "proxies", "groups"} {
			t.Run(lang+"/"+category, func(t *testing.T) {
				m, backend := customizationFixtureModel(t)
				m.locale = i18n.New(lang)
				m.loadIncremental(t, backend.snapshot.Applied, category)
				fillIncrementalAddLayoutFixture(&m, category)
				block := m.overrideView().AddButtons(40)
				if len(block.Targets) != 2 || block.Targets[0].ID != overrides.PrependID || block.Targets[1].ID != overrides.AppendID {
					t.Fatalf("unexpected add button targets: %+v", block.Targets)
				}
				for i, want := range []string{"⤒ ", "⤓ "} {
					line := ansi.Strip(block.Lines[block.Targets[i].Y])
					if !strings.Contains(line, want) || strings.ContainsAny(line, "↑↓") {
						t.Fatalf("button %d does not use %q: %q", i, want, line)
					}
				}
			})
		}
	}
}
