package tui

import (
	"context"
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/profile"
)

func TestProfileFocusFollowsActionAfterReorder(t *testing.T) {
	for _, tc := range []struct {
		action      string
		away, mouse bool
	}{
		{"refresh", false, false},
		{"validate", false, false},
		{"menu", true, false},
		{"refresh", true, true},
	} {
		t.Run(tc.action, func(t *testing.T) {
			ids := []string{"work", "travel", "office", "four", "five", "six", "seven"}
			b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Profiles: ids, ProfileDetails: profileFixtures(ids...)}}
			if tc.action == "validate" {
				info := &b.snapshot.ProfileDetails[0]
				info.Validated = false
				info.ValidationFailure = profile.ValidationFailure{Code: "diagnostic.config.validationGeoSite"}
			}
			var got string
			b.refresh = func(_ context.Context, id string) error { got = "refresh:" + id; return nil }
			b.validateSaved = func(_ context.Context, id string) error { got = "validate:" + id; return nil }
			m := profileInteractionsModel(b, 80, 24)
			t.Cleanup(m.cancel)
			prefix := "profiles." + tc.action + "."
			m.focus = prefix + "0"
			m.layout()
			findTarget(t, m, m.focus)
			if tc.away {
				m.navigate("settings")
			}
			b.snapshot.Profiles = append([]string{"default"}, ids[1:]...)
			b.snapshot.Profiles = append(b.snapshot.Profiles, "work")
			m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: b.snapshot})
			if tc.away {
				m.navigate("profiles")
				m.layout()
			}
			if m.focus != prefix+"6" || m.scroll == 0 {
				t.Fatalf("reordered action not revealed: focus=%s scroll=%d", m.focus, m.scroll)
			}
			target := findTarget(t, m, m.focus)
			var cmd tea.Cmd
			if tc.mouse {
				m, cmd = click(m, target)
			} else {
				m, cmd = update(m, special(tea.KeyEnter))
			}
			if tc.action == "menu" {
				if !m.menu.IsOpen() || m.profileDialogs.menuProfile != "work" {
					t.Fatalf("opened menu for %q", m.profileDialogs.menuProfile)
				}
				return
			}
			finishProfileJob(t, m, cmd)
			if got != tc.action+":work" {
				t.Fatalf("activated %q after reorder", got)
			}
		})
	}
}

func TestProfileFocusFallsBackToCardWhenActionDisappears(t *testing.T) {
	for _, tc := range []struct {
		action string
		ids    []string
		want   string
	}{
		{"profiles.refresh.1", []string{"alpha", "gamma"}, "profile.1"},
		{"profiles.menu.1", []string{"alpha"}, "profile.0"},
		{"profiles.validate.1", []string{"alpha", "gamma", "beta"}, "profile.2"},
		{"profiles.refresh.1", nil, "profiles.create"},
	} {
		t.Run(tc.action, func(t *testing.T) {
			m := profileNavigationModel(120, 32)
			t.Cleanup(m.cancel)
			if tc.action == "profiles.validate.1" {
				info := &m.snapshot.ProfileDetails[2]
				info.Validated = false
				info.ValidationFailure = profile.ValidationFailure{Code: "diagnostic.config.validationGeoSite"}
			}
			m.focus = tc.action
			m.layout()
			findTarget(t, m, tc.action)
			next := m.snapshot
			next.Profiles, next.ProfileDetails = tc.ids, profileFixtures(tc.ids...)
			m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: next})
			if m.focus != tc.want || !hasAction(m.targets, m.focus) {
				t.Fatalf("stale control %q moved to %q, want %q", tc.action, m.focus, tc.want)
			}
		})
	}
}

func TestProfileTabVisitsEachCardBeforeItsActionsInBothDirections(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {115, 32}, {160, 32}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m, b := profileClickModel(t, true, false, false, false)
			b.snapshot.Profiles = append(b.snapshot.Profiles, "other", "third")
			b.snapshot.ProfileDetails = append(b.snapshot.ProfileDetails, profileFixtures("other", "third")...)
			m.adoptSnapshot(b.snapshot)
			m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			m, _ = update(m, special(tea.KeyEnd))
			assertFocus(t, m, "profile.2")
			for _, want := range []string{"profiles.refresh.2", "profiles.menu.2"} {
				m, _ = update(m, special(tea.KeyTab))
				if m.focus != want || !m.targetVisible(want) {
					t.Fatalf("Tab landed on %q, want %q", m.focus, want)
				}
			}
			for _, want := range []string{"profiles.refresh.2", "profile.2", "profiles.menu.1", "profiles.refresh.1", "profile.1", "profiles.menu.0"} {
				m, _ = update(m, shiftTab())
				if m.focus != want || !m.targetVisible(want) {
					t.Fatalf("Shift+Tab landed on %q, want %q", m.focus, want)
				}
			}
		})
	}
}
