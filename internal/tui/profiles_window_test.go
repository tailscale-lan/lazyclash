package tui

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

func TestProfileSlotsDependOnAvailableWidth(t *testing.T) {
	m := profileNavigationModel(240, 40)
	names := m.snapshot.Profiles
	for _, tc := range []struct{ available, columns, cardWidth int }{
		{40, 1, 40}, {89, 1, 89}, {90, 2, 44}, {97, 2, 47}, {98, 2, 48}, {147, 2, 72},
		{148, 3, 48}, {197, 3, 64}, {198, 4, 48}, {260, 4, 63},
	} {
		for _, count := range []int{1, len(names)} {
			m.snapshot.Profiles = names[:count]
			l := m.profileView().Grid(tc.available)
			if l.Columns != tc.columns || l.CardWidth != tc.cardWidth {
				t.Errorf("%d content cells, %d profiles: got %d columns of %d, want %d of %d",
					tc.available, count, l.Columns, l.CardWidth, tc.columns, tc.cardWidth)
			}
		}
	}
}

func TestProfileWindowMatchesFullGrid(t *testing.T) {
	for _, size := range [][2]int{{240, 21}, {200, 24}, {160, 45}, {120, 22}, {80, 24}, {30, 10}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m := profileNavigationModel(size[0], size[1])
			m.backend = &customizationFixtureBackend{fakeBackend: m.backend.(*fakeBackend)}
			for i := range 12 {
				m.snapshot.Profiles = append(m.snapshot.Profiles, fmt.Sprintf("p-%02d", i))
			}

			// Details can arrive out of order, and some cards have no details yet.
			m.snapshot.ProfileDetails[1].EditNotices = 2
			m.snapshot.ProfileDetails[2].EditNotices = 1
			m.snapshot.ProfileDetails[2].ValidationFailure.Code = "diagnostic.config.validationGeoSite"
			slices.Reverse(m.snapshot.ProfileDetails)
			o := m.dashboardOptions()
			g := dashboardGeometry(o)
			o.Body.Block = m.profileBlock(g.Width)
			keyboardTargets := slices.DeleteFunc(slices.Clone(o.Body.Targets), func(hit layout.Region) bool {
				return strings.HasPrefix(hit.ID, profiles.DragPrefix) || strings.HasPrefix(hit.ID, profiles.GripPrefix)
			})
			if !reflect.DeepEqual(keyboardTargets, m.profileView().Targets(g.Width)) {
				t.Fatal("logical focus and full-grid mouse targets differ")
			}
			for _, want := range keyboardTargets {
				if got, ok := m.contentTarget(want.ID); !ok || got != want {
					t.Fatalf("single lookup for %q: got %+v, want %+v", want.ID, got, want)
				}
			}
			if g.Width >= 90 && (!hasAction(keyboardTargets, "profiles.diagnostics.alpha") ||
				!hasAction(keyboardTargets, "profiles.validate.1") || hasAction(keyboardTargets, "profiles.diagnostics.beta") ||
				!hasAction(keyboardTargets, "profiles.refresh.5")) {
				t.Fatal("unexpected card actions for unordered or missing details")
			}
			rows := len(o.Body.Lines)
			cards := m.profileCards()
			last := cards[len(cards)-1]
			if rows != last.Y+last.H {
				t.Fatalf("grid scrolls past its last card: %d rows, last card %+v", rows, last)
			}
			for _, offset := range []int{0, 1, 9, 14, rows / 2, rows - g.Height - 1, rows} {
				m.scroll, o.Scroll = offset, offset
				window := o
				m.populatePageBody(&window)
				want, wantHits, wantRows := renderDashboard(o)
				got, hits, total := renderDashboard(window)
				if want != got || !reflect.DeepEqual(wantHits, hits) || wantRows != total {
					t.Fatalf("window differs at offset %d", offset)
				}
			}
		})
	}
}

func TestProfileTargetRejectsUnavailableControls(t *testing.T) {
	m := profileNavigationModel(120, 32)
	v := m.profileView()
	for _, id := range []string{"profile.-1", "profile.00", "profile.5", "profiles.validate.0",
		"profiles.diagnostics.alpha", "profiles.refresh.5", "profiles.menu.invalid"} {
		if _, ok := v.Target(96, id); ok {
			t.Fatalf("unexpected target %q", id)
		}
	}
	v.Busy = true
	if _, ok := v.Target(96, "profiles.menu.0"); ok {
		t.Fatal("found disabled menu")
	}
	v.Busy, v.NeedsCore = false, true
	if _, ok := v.Target(96, "profiles.refresh.0"); ok {
		t.Fatal("found refresh without core")
	}
	v.Snapshot.Profiles = nil
	if hit, ok := v.Target(96, "profiles.install"); !ok || hit != v.Targets(96)[0] {
		t.Fatalf("missing or misplaced install action: %+v", hit)
	}
}

func TestProfileVisibleCardsMatchGridAcrossRowBoundaries(t *testing.T) {
	m := profileNavigationModel(120, 32)
	m.snapshot.Profiles = append(m.snapshot.Profiles, "default", "alpha")
	m.snapshot.ProfileDetails[2].ValidationFailure.Code = "diagnostic.config.validationGeoSite"
	for _, width := range []int{40, 90, 148, 198} {
		grid := m.profileView().Grid(width)
		if !slices.Equal(grid.Names, []string{"alpha", "beta", "gamma", "delta", "epsilon"}) {
			t.Fatalf("unexpected card order: %v", grid.Names)
		}
		for start := 0; start <= grid.Total; start++ {
			for _, height := range []int{0, 1, 5, 12} {
				got := grid.VisibleCards(start, start+height)
				var want []layout.Region
				for i := range grid.Names {
					card := grid.Card(i)
					if _, visible := layout.Clip(card, 0, start, width, height); visible {
						want = append(want, card)
					}
				}
				if !slices.Equal(got, want) {
					t.Fatalf("width %d at %d height %d: got %v, want %v", width, start, height, got, want)
				}
			}
		}
	}
}

func profileBenchmarkModel(n int) Model {
	m := profileNavigationModel(120, 32)
	m.snapshot.Profiles = make([]string, n)
	for i := range n {
		m.snapshot.Profiles[i] = fmt.Sprintf("profile-%05d", i)
	}
	m.snapshot.Applied = m.snapshot.Profiles[0]
	m.snapshot.ProfileDetails = profileFixtures(m.snapshot.Profiles...)
	slices.Reverse(m.snapshot.ProfileDetails)
	m.layout()
	return m
}

func BenchmarkProfileNavigation(b *testing.B) {
	for _, n := range []int{5, 1000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			m := profileBenchmarkModel(n)
			b.Cleanup(func() { m.stopRuntime() })
			b.Run("Tab", func(b *testing.B) {
				m.focus = "profile.0"
				b.ReportAllocs()
				for b.Loop() {
					key := special(tea.KeyTab)
					if m.focus != "profile.0" {
						key.Mod = tea.ModShift
					}
					m, _ = update(m, key)
				}
			})
			b.Run("Resize", func(b *testing.B) {
				m.focus = "profile.0"
				b.ReportAllocs()
				var i int
				for b.Loop() {
					m, _ = update(m, tea.WindowSizeMsg{Width: 120 + i%2, Height: 32})
					i++
				}
			})
		})
	}
}

func BenchmarkProfileKeyboardTargets(b *testing.B) {
	for _, n := range []int{8, 1000, 5000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			m := profileBenchmarkModel(n)
			b.Cleanup(func() { m.stopRuntime() })
			v := m.profileView()
			b.ReportAllocs()
			for b.Loop() {
				_ = v.Targets(96)
			}
		})
	}
}

func BenchmarkProfileImportToolbar(b *testing.B) {
	for _, width := range []int{40, 96} {
		b.Run(fmt.Sprint(width), func(b *testing.B) {
			m := profileNavigationModel(120, 32)
			m.profilesUI.URL.SetValue("https://example.invalid/sub")
			v := m.profileView()
			b.ReportAllocs()
			for b.Loop() {
				_ = v.Toolbar(width)
			}
		})
	}
}
