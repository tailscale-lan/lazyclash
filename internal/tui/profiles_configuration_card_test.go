package tui

import (
	"fmt"
	"slices"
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

func TestProfilesWithSavedSubscriptionsReachGlobalOverrideFromCardMenu(t *testing.T) {
	for _, size := range [][2]int{{120, 32}, {80, 24}, {24, 16}} {
		for _, language := range []string{i18n.English, i18n.Chinese} {
			t.Run(fmt.Sprintf("%v/%s", size, language), func(t *testing.T) {
				m, b := customizationFixtureModel(t)
				m.locale = i18n.New(language)
				b.snapshot.Applied = "default"
				b.snapshot.ConfigReady = true
				m.adoptSnapshot(b.snapshot)
				m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})

				global := profileGlobalOverrideAction
				if header := m.pageHeader(); !header.enabled(global) ||
					!header.owns("profiles.runtime") || !header.owns("profiles.update-all") {
					t.Fatalf("configuration entries displaced runtime or batch header actions: %v", header.actions)
				}
				grid := m.profileView().Grid(dashboardBodyWidth(m.dashboardOptions()))
				if !slices.Equal(grid.Names, b.snapshot.Profiles) || len(grid.VisibleCards(0, grid.Total)) != 1 {
					t.Fatalf("unexpected saved cards: %v", grid.Names)
				}
				if hasAction(grid.Intro.Targets, global) ||
					strings.Contains(ansi.Strip(strings.Join(grid.Intro.Lines, "\n")), m.tr("customization.global_menu")) {
					t.Fatalf("the global override must not have a body entry: %v", grid.Intro.Targets)
				}
				target := findTarget(t, m, global)
				if target.Y >= dashboardGeometry(m.dashboardOptions()).HeaderHeight {
					t.Fatal("global override is not in the fixed subscription header")
				}
				m.focus = "profiles.create"
				m, _ = update(m, special(tea.KeyDown))
				assertFocus(t, m, "profile.0")
				m = openGlobalOverrideThroughProfileForTest(t, m)
				if m.form != customizationForm || m.profileDialogs.customization.Page.Name != globalOverridePage ||
					m.snapshot.Applied != "default" || b.overrideWrites != 0 {
					t.Fatal("opening global management from a saved card applied a subscription or modified the global override")
				}
				m, _ = update(m, special(tea.KeyEscape))
				if c := m.profileDialogs.customization; c.Page.Name != "hub" || c.Page.Focus != overrides.RowID(overrides.GlobalItem) {
					t.Fatalf("closing global management did not restore its workspace link: %q / %q", c.Page.Name, c.Page.Focus)
				}
				m, _ = update(m, special(tea.KeyEscape))
				if m.form != "" || m.focus != "profile.0" {
					t.Fatalf("closing the workspace did not restore its profile card: %q / %q", m.form, m.focus)
				}
			})
		}
	}
}

func openGlobalOverrideThroughProfileForTest(t *testing.T, m Model) Model {
	t.Helper()
	m.openCustomizationMenu(t)
	m, cmd := click(m, findTarget(t, m, overrides.RowID(overrides.GlobalItem)))
	m.finishCustomization(t, cmd)
	return m
}

func TestProfilesEmptyLibraryOffersCompactGlobalOverrideBeforeAndAfterCoreInstall(t *testing.T) {
	for _, installed := range []bool{false, true} {
		for _, language := range []string{i18n.English, i18n.Chinese} {
			t.Run(fmt.Sprintf("installed=%t/%s", installed, language), func(t *testing.T) {
				m, b := customizationFixtureModel(t)
				b.snapshot.Applied, b.snapshot.Profiles, b.snapshot.ProfileDetails = "default", nil, nil
				b.snapshot.Installed, b.snapshot.ConfigReady = installed, installed
				b.failProfileRead = true
				m.adoptSnapshot(b.snapshot)
				m.locale = i18n.New(language)
				m.theme, m.colorProfile, m.noColor = prefs.ThemeDark, colorprofile.TrueColor, false
				m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})

				global := profileGlobalOverrideAction
				target := findTarget(t, m, global)
				label, scope := m.tr("customization.global_menu"), m.tr("customization.scope.global_description")
				grid := m.profileView().Grid(dashboardBodyWidth(m.dashboardOptions()))
				if len(grid.VisibleCards(0, grid.Total)) != 0 || target.W != 3+ansi.StringWidth(label) || target.H != 1 ||
					target.Tooltip.MessageKey != "customization.scope.global_description" || hasAction(grid.Intro.Targets, global) {
					t.Fatalf("empty library did not offer one label-sized link: %+v", target)
				}
				if strings.Contains(ansi.Strip(m.View().Content), scope) {
					t.Fatal("scope explanation still appears in the page body")
				}
				canvas := themeViewCells(m)
				expectThemeColor(t, "link fill", canvas.CellAt(target.X+2, target.Y).Style.Bg, theme.Background)
				expectThemeColor(t, "remainder of link row", canvas.CellAt(target.X+target.W+1, target.Y).Style.Bg, theme.Background)

				if !installed {
					m.focus = "profiles.install"
					m, _ = update(m, special(tea.KeyUp))
					if m.focus != global {
						t.Fatalf("Up from Install landed on %q", m.focus)
					}
					m, _ = update(m, special(tea.KeyDown))
					assertFocus(t, m, "profiles.install")
				}
				m, _ = update(m, tea.MouseMotionMsg{X: target.X + 2, Y: target.Y})
				if m.tooltip.open != "" || m.tooltip.pointer.ID != global {
					t.Fatal("link scope tooltip did not wait for pointer dwell")
				}
				m, _ = update(m, m.tooltip.generation)
				if m.tooltip.open != global || m.tooltip.bounds.W == 0 || m.tooltip.pointer.Tooltip.Text != scope {
					t.Fatal("scope explanation is not available as a tooltip")
				}
				m, _ = update(m, tea.MouseClickMsg{X: target.X + 2, Y: target.Y, Button: tea.MouseRight})
				if m.menu.IsOpen() || m.profilesUI.Drag.Active() {
					t.Fatal("right-clicking the link acted on a subscription")
				}
				m.clickCustomization(t, global)
				if m.profileDialogs.customization.Page.Name != globalOverridePage || b.lastReadID != "" {
					t.Fatal("global management required a subscription")
				}
				m, _ = update(m, special(tea.KeyEscape))
				if m.form != "" || m.focus != global {
					t.Fatalf("closing global management did not restore the toolbar action: %q/%q", m.form, m.focus)
				}
			})
		}
	}
}

func TestProfileGlobalToolbarControlStaysInPlaceWithAndWithoutCards(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, size := range [][2]int{{132, 32}, {80, 24}, {70, 20}, {36, 16}, {24, 16}, {20, 8}} {
			t.Run(fmt.Sprintf("%s/%v", language, size), func(t *testing.T) {
				m, b := customizationFixtureModel(t)
				m.locale = i18n.New(language)
				b.snapshot.ConfigReady = true
				b.snapshot.Installed = true
				m.adoptSnapshot(b.snapshot)
				m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				global := profileGlobalOverrideAction
				target := findTarget(t, m, global)
				runtime := findTarget(t, m, "profiles.runtime")
				refresh := findTarget(t, m, "profiles.update-all")
				if target.Y != runtime.Y || target.Y != refresh.Y || !(runtime.X < refresh.X && refresh.X < target.X) {
					t.Fatalf("toolbar order or layout changed: %+v %+v %+v", runtime, refresh, target)
				}
				g := dashboardGeometry(m.dashboardOptions())
				if target.X+target.W != g.HeaderX+g.HeaderWidth || target.Y >= g.HeaderHeight ||
					layout.Overlap(runtime, refresh) || layout.Overlap(refresh, target) {
					t.Fatal("toolbar controls overlapped or spilled out of the header")
				}
				check := func() {
					t.Helper()
					for _, targets := range [][]layout.Region{m.targets, m.focusTargets()} {
						count := 0
						for _, hit := range targets {
							if hit.ID == global {
								count++
							}
						}
						if count != 1 {
							t.Fatalf("expected exactly one global override toolbar location; got %d", count)
						}
					}
					if hasAction(m.contentTargets(), global) {
						t.Fatal("a duplicate global override action appeared in the body")
					}
				}
				check()
				m.focus = refresh.ID
				m, _ = update(m, special(tea.KeyTab))
				if m.focus != global {
					t.Fatal("Tab did not move to Global override after the refresh button")
				}
				b.snapshot.Profiles, b.snapshot.ProfileDetails, b.snapshot.ConfigReady = nil, nil, false
				m.adoptSnapshot(b.snapshot)
				m.layout()
				if empty := findTarget(t, m, global); empty != target {
					t.Fatalf("removing the cards and neighboring actions moved Global override: %+v vs %+v", empty, target)
				}
				check()
			})
		}
	}
}

func TestProfilesWithoutASubscriptionCanStillViewTheRunningConfiguration(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	backend.snapshot.Applied, backend.snapshot.Profiles, backend.snapshot.ProfileDetails = "default", nil, nil
	backend.snapshot.ConfigReady = true
	backend.failProfileRead = true
	m.adoptSnapshot(backend.snapshot)
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
	findTarget(t, m, profileGlobalOverrideAction)
	if grid := m.profileView().Grid(dashboardBodyWidth(m.dashboardOptions())); len(grid.VisibleCards(0, grid.Total)) != 0 || len(grid.Names) != 0 {
		t.Fatal("the built-in configuration must not appear as a saved subscription")
	}
	m, cmd := clickTarget(t, m, "profiles.runtime")
	m, _ = update(m, profileJobMessage(t, cmd))
	if m.form != "runtime-config" || m.snapshot.Applied != "default" || backend.lastReadID != "" || !strings.Contains(ansi.Strip(m.View().Content), "MATCH,DIRECT") {
		t.Fatal("the default runtime configuration did not open independently of a subscription editor")
	}
}
