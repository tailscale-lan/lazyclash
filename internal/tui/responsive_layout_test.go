package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
)

func TestWideningWindowDoesNotDropPairedCardsAtSidebarBreakpoint(t *testing.T) {
	for _, height := range []int{9, 18, 24, 40} {
		for _, page := range []string{"overview", "settings"} {
			pairedBefore := false
			for width := 80; width <= 160; width++ {
				o := dashboardOptions{Width: width, Height: height, Page: page, Snapshot: settingsTestSnapshot()}
				g := dashboardGeometry(o)
				paired := false
				if page == "overview" {
					cards := overviewFrame(o).Page(g.Width).Cards
					paired = cards[0].Y == cards[1].Y
				} else {
					body, _ := bodyText(o.settingsView().Layout(g.Width).Block)
					paired = strings.Contains(strings.Split(ansi.Strip(body), "\n")[1], o.Locale.T("settings.mihomo"))
				}
				if pairedBefore && !paired {
					t.Fatalf("%s reverted to one column while widening to %dx%d (body %d)", page, width, height, g.Width)
				}
				pairedBefore = paired
			}
			if !pairedBefore {
				t.Fatalf("%s never paired cards in a wide %d-row terminal", page, height)
			}
		}
	}
}

func TestWideShortWindowKeepsEveryNavigationDestinationReachable(t *testing.T) {
	for height := frame.SidebarMinHeight; height <= 30; height++ {
		o := dashboardOptions{Width: frame.SidebarMinWidth, Height: height, Page: "overview", Snapshot: settingsTestSnapshot()}
		screen, targets, _ := renderDashboard(o)
		if !dashboardGeometry(o).Sidebar {
			t.Fatalf("%dx%d folded the sidebar", o.Width, height)
		}
		if height > frame.SidebarMinHeight && len(visibleSidebarTargets(targets)) != len(prefs.StartPages()) {
			t.Fatalf("%dx%d scrolled navigation before using compact items", o.Width, height)
		}
		o.Sidebar = &sidebarState{}
		for _, page := range prefs.StartPages() {
			o.Focus = "nav." + page
			screen, targets, _ = renderDashboard(o)
			if !hasAction(targets, o.Focus) {
				t.Fatalf("%dx%d cannot reveal %s", o.Width, height, o.Focus)
			}
			assertCanvas(t, screen, o.Width, height)
			assertRegions(t, targets, o.Width, height)
		}
	}
}

func TestCoreStateRemainsVisibleWhenHintsAreHidden(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, plain := range []bool{false, true} {
			for _, width := range []int{30, 40, 80, 120, 160} {
				for _, page := range prefs.StartPages() {
					m := headerModel(page, width, 24)
					m.locale, m.noColor = i18n.New(language), plain
					m.keyHints.hidden = true
					for _, state := range []struct {
						service string
						active  bool
						compact string
					}{
						{"active", true, "ON"}, {"inactive", false, "OFF"}, {"activating", false, "WAIT"}, {"failed", false, "ERR"}, {"unknown", false, "?"},
					} {
						m.snapshot.Service = service.Status{State: state.service, Active: state.active}
						m.layout()
						o := m.navigationOptions()
						full, compact, _ := headerCoreState(o)
						g := dashboardGeometry(o)
						head := ansi.Strip(strings.Split(m.screen, "\n")[g.HeaderY])
						if g.Sidebar {
							if !strings.Contains(sidebarText(m.screen), full) {
								t.Fatalf("%s %s %d plain=%v hides core %s in the sidebar", language, page, width, plain, state.service)
							}
							if strings.Contains(head, full) {
								t.Fatalf("wide header repeats the sidebar core state: %q", head)
							}
							assertScreen(t, m, width, 24)
							continue
						}
						if plain && width < 40 && compact != state.compact {
							t.Fatalf("plain state %s is ambiguous: %q", state.service, compact)
						}
						if !strings.Contains(head, compact) {
							if !strings.Contains(head, full) {
								t.Fatalf("%s %s %d plain=%v hides core %s in the title: %q", language, page, width, plain, state.service, head)
							}
						}
						assertScreen(t, m, width, 24)
					}
				}
			}
		}
	}
}

func TestCoreHeaderPendingActionOverridesPreviousObservedState(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New(i18n.English), CoreAction: "stop", Snapshot: app.Snapshot{Installed: true, Service: service.Status{State: "active", Active: true}}}
	full, _, _ := headerCoreState(o)
	if !strings.Contains(full, "Stopping") || strings.Contains(full, "Running") {
		t.Fatalf("pending stop retained the old running badge: %q", full)
	}
}
