package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func assertSettingsDestination(t *testing.T, m Model, title, target string, job uint64) {
	t.Helper()
	if m.page != "settings" || m.focus != target || m.id != job || m.busy || m.menu.IsOpen() || m.form != "" || m.network.Open || m.wizard.Open || m.settings.PointerFocus {
		t.Fatalf("section jump activated an action or misplaced focus: %s/%s, job %d, menu %t", m.page, m.focus, m.id, m.menu.IsOpen())
	}
	hit := findTarget(t, m, target)
	body := strings.Split(m.screen, "\n")
	g := dashboardGeometry(m.navigationOptions())
	if hit.Y <= g.Y || !strings.Contains(ansi.Strip(strings.Join(body[g.Y:hit.Y], "\n")), m.tr(title)) {
		t.Fatalf("section title %s not above target %s:\n%s", title, target, ansi.Strip(m.screen))
	}
}

func TestSettingsSectionShortcuts(t *testing.T) {
	for _, size := range [][2]int{{40, 16}, {80, 24}, {160, 45}} {
		for _, lang := range []string{i18n.English, i18n.Chinese} {
			t.Run(fmt.Sprintf("%s/%dx%d", lang, size[0], size[1]), func(t *testing.T) {
				m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
				directionCleanup(t, &m)
				m.width, m.height, m.locale = size[0], size[1], i18n.New(lang)
				m.navigate("settings")
				m.settings.Tab = settings.Resources
				m.layout()
				before := m.id
				narrow := size[0] < 84
				if !strings.Contains(ansi.Strip(m.screen), m.tr("settings.instance.system")) || hasAction(m.targets, settingsSectionsID) != narrow {
					t.Fatalf("missing section shortcut or instance:\n%s", ansi.Strip(m.screen))
				}
				for i, tc := range []struct{ title, target string }{
					{"settings.interface", "settings.language"},
					{"settings.mihomo", settings.Resources.ID()},
					{"settings.network", "network.terminalDetails"},
					{"settings.core", "install"},
				} {
					if !narrow || i%2 == 0 {
						m, _ = update(m, key("/"))
					} else {
						m, _ = clickTarget(t, m, settingsSectionsID)
					}
					if !m.menu.SelectOpen(settingsSectionsID) || len(m.menu.Items()) != 4 || m.menu.Items()[i].ID != tc.title {
						t.Fatalf("unexpected menu for %s: %+v", tc.title, m.menu.Items())
					}
					if i%2 == 0 {
						m, _ = update(m, special(tea.KeyHome))
						for range i {
							m, _ = update(m, special(tea.KeyDown))
						}
						m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
						if !m.menu.IsOpen() {
							t.Fatal("repeated Enter selected an item")
						}
						m, _ = update(m, special(tea.KeyEnter))
					} else {
						m, _ = update(m, menuMouse(m.menu, i, tea.MouseLeft))
					}
					assertSettingsDestination(t, m, tc.title, tc.target, before)
					m, _ = update(m, special(tea.KeyTab), shiftTab())
					if m.focus != tc.target || m.settings.Tab != settings.Resources {
						t.Fatalf("Tab lost jump destination %s", tc.target)
					}
				}

				// Dismissing the menu restores the original body control.
				scroll := m.scroll
				if narrow {
					m, _ = clickTarget(t, m, settingsSectionsID)
				} else {
					m, _ = update(m, key("/"))
				}
				if m.menu.SelectedItem().ID != "settings.core" {
					t.Fatal("opening the section menu lost the focused section")
				}
				m, _ = update(m, special(tea.KeyEscape))
				assertSettingsDestination(t, m, "settings.core", "install", before)
				if m.scroll != scroll {
					t.Fatalf("dismissing the section menu scrolled from %d to %d", scroll, m.scroll)
				}
			})
		}
	}
}

func TestSettingsSectionMenuSurvivesResizeAndKeepsOverviewReturn(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.width, m.height, m.focus = 40, 16, "core.manage"
	m.layout()
	m, _ = update(m, special(tea.KeyEnter))
	job := m.id
	assertSettingsDestination(t, m, "settings.core", "install", job)
	findTarget(t, m, "settings.returnOverview")
	scroll := m.scroll
	m, _ = update(m, key("/"))
	if m.menu.SelectedItem().ID != "settings.core" {
		t.Fatal("menu did not start in the focused section")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.scroll != scroll || m.focus != "install" || m.page != "settings" {
		t.Fatal("dismissing the menu lost the original target")
	}
	m, _ = update(m, key("/"), special(tea.KeyUp))
	m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 45})
	if !m.menu.SelectOpen(settingsSectionsID) || m.menu.SelectedItem().ID != "settings.network" {
		t.Fatal("resize changed the pending destination")
	}
	m, _ = update(m, special(tea.KeyEnter))
	for _, size := range [][2]int{{40, 16}, {80, 24}, {120, 32}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		assertSettingsDestination(t, m, "settings.network", "network.terminalDetails", job)
	}
	m, _ = clickTarget(t, m, "settings.returnOverview")
	if m.page != "overview" || m.focus != "core.manage" || m.id != job {
		t.Fatalf("lost overview origin: %s/%s", m.page, m.focus)
	}
}

func TestSettingsSectionMenuCancelAfterResize(t *testing.T) {
	for _, cancel := range []tea.Msg{special(tea.KeyEscape), tea.MouseClickMsg{X: 0, Y: 15, Button: tea.MouseLeft}} {
		m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
		directionCleanup(t, &m)
		m.width, m.height = 160, 45
		m.navigate("settings")
		m.jumpToSettingsSection("settings.network")
		m.layout()
		job := m.id
		m, _ = update(m, key("/"), special(tea.KeyHome))
		m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
		if !m.menu.SelectOpen(settingsSectionsID) || m.menu.SelectedItem().ID != "settings.interface" {
			t.Fatal("resize dismissed the menu or lost its pending selection")
		}
		m, _ = update(m, cancel)
		assertSettingsDestination(t, m, "settings.network", "network.terminalDetails", job)
	}
}

func TestSettingsSectionMenuRejectsMissingTargetsAndEditors(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.page, m.focus, m.width, m.height = "settings", "settings.language", 80, 24
	m.layout()
	m, _ = update(m, key("/"), special(tea.KeyEnd), special(tea.KeyUp))
	m.snapshot = app.Snapshot{}
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
	if m.menu.IsOpen() {
		t.Fatal("a disappeared selection was transferred to another section")
	}
	m, _ = update(m, key("/"))
	var ids []string
	for _, item := range m.menu.Items() {
		ids = append(ids, item.ID)
	}
	if !slices.Equal(ids, []string{"settings.interface", "settings.core"}) {
		t.Fatalf("uninstalled section choices: %v", ids)
	}
	m, _ = update(m, special(tea.KeyEscape))
	m.snapshot = settingsTestSnapshot()
	m.settings.Tab = settings.Resources
	m.snapshot.CoreSettings.GeoAutoUpdate = "on"
	m.openCoreNumber("settings.geoUpdateInterval")
	m.layout()
	m, _ = update(m, key("/"))
	if m.menu.IsOpen() || m.settings.Number.ID == "" || !strings.Contains(m.settings.Number.Input.Value(), "/") {
		t.Fatal("section shortcut intercepted numeric editor input")
	}
	m, _ = update(m, special(tea.KeyEscape))
	m.openNetwork("system")
	m, _ = update(m, key("/"))
	if !m.network.Open || m.menu.IsOpen() {
		t.Fatal("section menu opened behind a modal")
	}
}

func TestSettingsTabSwitchPreservesScrolledCard(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		t.Run(lang, func(t *testing.T) {
			m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
			directionCleanup(t, &m)
			m.width, m.height, m.locale = 40, 24, i18n.New(lang)
			m.navigate("settings")
			m.jumpToSettingsSection("settings.mihomo")
			// Scrolling past the card's top padding leaves both its heading
			// and its tab strip visible. Switching tabs must not restore padding.
			for _, link := range m.settingsSectionLinks() {
				if link.Bounds.ID == "settings.mihomo" {
					m.scroll = link.Bounds.Y + 1
				}
			}
			m.layout()
			scroll := m.scroll
			tab := findTarget(t, m, settings.Access.ID())
			check := func(want settings.Tab) {
				t.Helper()
				hit := findTarget(t, m, want.ID())
				if m.settings.Tab != want || m.focus != want.ID() || m.scroll != scroll || hit.Y != tab.Y {
					t.Fatalf("switching to %s moved the viewport: scroll %d -> %d, tab row %d -> %d", want.ID(), scroll, m.scroll, tab.Y, hit.Y)
				}
			}
			m, _ = update(m, special(tea.KeyRight))
			check(settings.Network)
			m, _ = click(m, findTarget(t, m, settings.Resources.ID()))
			check(settings.Resources)
			m, _ = update(m, special(tea.KeyHome))
			check(settings.Access)

			// If the strip was scrolled away, keyboard navigation must still
			// bring back the newly selected tab and its underline.
			m.scroll = tab.Y + scroll - dashboardGeometry(m.navigationOptions()).Y + 1
			m.layout()
			m, _ = update(m, special(tea.KeyRight))
			if hit := findTarget(t, m, settings.Network.ID()); hit.H != tab.H {
				t.Fatalf("new tab is only partly visible: %+v", hit)
			}
		})
	}
}

func TestSettingsHeaderScopeAndSectionBreakpoint(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.locale = i18n.New(i18n.Chinese)
	m.navigate("settings")
	for _, scope := range []string{"user", "system", ""} {
		m.snapshot.Capabilities.Scope = scope
		for _, width := range []int{40, 83, 84, 120} {
			m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 32})
			lines := strings.Split(ansi.Strip(m.screen), "\n")
			header := strings.Join(lines[:3], "\n")
			if strings.Contains(header, "用户实例") || strings.Contains(header, "系统实例") != (scope == "system") ||
				strings.Contains(header, "分区") != (width < 84) || hasAction(m.focusTargets(), settingsSectionsID) != (width < 84) {
				t.Fatalf("%s/%d unexpected header or focus order: %s", scope, width, header)
			}
		}
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = update(m, shiftTab())
	if m.focus != settingsSectionsID {
		t.Fatalf("expected section focus, got %q", m.focus)
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
	if m.focus != "settings.language" || !m.targetVisible(m.focus) {
		t.Fatalf("hidden section button retained focus %q", m.focus)
	}
}
