package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

type profileDiagnosticsFixtureBackend struct {
	*customizationFixtureBackend
	applications int
}

func (b *profileDiagnosticsFixtureBackend) Apply(context.Context, string) error {
	b.applications++
	return nil
}

func TestProfileCardDiagnosticsLinkOpensSameWorkspaceWithoutApplying(t *testing.T) {
	for _, tc := range []struct {
		width                     int
		keyboard, selected, stale bool
	}{
		{118, false, false, false},
		{80, true, true, false},
		{80, false, false, true},
		{32, true, true, false},
	} {
		t.Run(fmt.Sprint(tc), func(t *testing.T) {
			m, fixture := customizationFixtureModel(t)
			b := &profileDiagnosticsFixtureBackend{customizationFixtureBackend: fixture}
			m.backend, m.locale = b, i18n.New(i18n.English)
			const id = "profile-with-diagnostics"
			b.snapshot.Profiles = []string{id, "without-diagnostics"}
			b.snapshot.ProfileDetails = []app.ProfileInfo{
				{ID: id, Name: "Diagnostics source", Validated: true, EditNotices: 1},
				{ID: "without-diagnostics", Name: "Other subscription", Validated: true},
			}
			if tc.selected {
				b.snapshot.Applied = id
			} else {
				b.snapshot.Applied = "without-diagnostics"
			}
			if !tc.stale {
				b.saved.Edits.Rules.Append = []string{"DOMAIN,after-match.invalid,DIRECT"}
			}
			m.adoptSnapshot(b.snapshot)
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: 30})
			linkID := profiles.DiagnosticsPrefix + id
			link := findTarget(t, m, linkID)
			card := findTarget(t, m, "profile.0")
			if link.Y <= card.Y || link.Y >= card.Y+card.H ||
				hasAction(m.targets, profiles.DiagnosticsPrefix+"without-diagnostics") {
				t.Fatal("diagnostic link must be a distinct card detail; a zero count must not create a link")
			}
			var cmd tea.Cmd
			if tc.keyboard {
				m.focus = "profile.0"
				for tries := 0; m.focus != linkID && tries < 12; tries++ {
					m, _ = update(m, special(tea.KeyTab))
				}
				if m.focus != linkID {
					t.Fatal("Tab did not reach the diagnostic link within its card")
				}
				m, cmd = update(m, special(tea.KeyEnter))
			} else {
				m, cmd = click(m, link)
			}
			m.finishCustomization(t, cmd)
			c := &m.profileDialogs.customization
			if m.form != customizationForm || c.id != id || c.PreviewTab != "diagnostics" ||
				!c.AggregatePreview(m.customizationWide()) || !hasAction(m.targets, overrides.PreviewPrefix+"diagnostics") ||
				b.applications != 0 || m.snapshot.Applied != b.snapshot.Applied {
				t.Fatal("the card link did not open the ordinary diagnostics tab for its own subscription")
			}
			want := "An earlier MATCH"
			if tc.stale {
				want = m.tr("customization.workspace.no_diagnostics")
			}
			if !strings.Contains(ansi.Strip(m.View().Content), want) {
				t.Fatalf("view does not show the current diagnostic or empty state: %s", m.View().Content)
			}
			m, _ = clickTarget(t, m, overrides.CloseID)
			if m.form != "" || m.focus != "profile.0" || m.scroll != 0 {
				t.Fatal("closing diagnostics did not return to the originating card")
			}
		})
	}
}

func TestProfileCardDiagnosticBiasDoesNotReplaceHigherPriorityWarnings(t *testing.T) {
	m, b := customizationFixtureModel(t)
	const id = "diagnostics-priority"
	b.snapshot.Profiles = []string{id}
	b.snapshot.Applied = id
	b.snapshot.ProfileDetails = []app.ProfileInfo{{ID: id, Name: "Diagnostics source", EditNotices: 3, Validated: true, Pending: true}}
	m.adoptSnapshot(b.snapshot)
	m, _ = update(m, tea.WindowSizeMsg{Width: 118, Height: 32})
	if hasAction(m.targets, profiles.DiagnosticsPrefix+id) {
		t.Fatal("a refresh failure must not be turned into a diagnostics link")
	}
	if plain := ansi.Strip(m.View().Content); !strings.Contains(plain, m.tr("profiles.refresh_failed")) ||
		strings.Contains(plain, m.tr("customization.card_notices", 3)) {
		t.Fatal("higher-priority status was replaced")
	}
}

func TestProfileCardDiagnosticReturnRestoresScrollAndStableCard(t *testing.T) {
	m, fixture := customizationFixtureModel(t)
	b := &profileDiagnosticsFixtureBackend{customizationFixtureBackend: fixture}
	m.backend = b
	const diagnosed = "scrolled-profile"
	b.snapshot.Profiles, b.snapshot.ProfileDetails = nil, nil
	for i := 0; i < 12; i++ {
		id := fmt.Sprintf("profile-%d", i)
		info := app.ProfileInfo{ID: id, Name: id, Validated: true}
		if i == 8 {
			id, info.ID, info.Name, info.EditNotices = diagnosed, diagnosed, "Scrolled profile", 1
		}
		b.snapshot.Profiles = append(b.snapshot.Profiles, id)
		b.snapshot.ProfileDetails = append(b.snapshot.ProfileDetails, info)
	}
	b.snapshot.Applied = b.snapshot.Profiles[0]
	m.adoptSnapshot(b.snapshot)
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m.focusProfileByID(diagnosed)
	m.layout()
	initialScroll := m.scroll
	if initialScroll == 0 {
		t.Fatal("test must scroll away from the top of a real card list")
	}
	linkID := profiles.DiagnosticsPrefix + diagnosed
	m.clickCustomization(t, linkID)
	m, _ = clickTarget(t, m, overrides.CloseID)
	if m.scroll != initialScroll || m.focus != "profile.8" {
		t.Fatalf("normal return lost the initiating card or scroll: %s at %d (was %d)", m.focus, m.scroll, initialScroll)
	}

	m.clickCustomization(t, linkID)
	b.snapshot.Profiles[8], b.snapshot.Profiles[10] = b.snapshot.Profiles[10], b.snapshot.Profiles[8]
	m.adoptSnapshot(b.snapshot)
	m.layout()
	m, _ = clickTarget(t, m, overrides.CloseID)
	if m.focus != "profile.10" || !hasAction(m.targets, linkID) || b.applications != 0 {
		t.Fatal("return after reordering did not find the initiating profile by stable ID")
	}
}
