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
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func (m *Model) focusTargets() []layout.Region {
	controls, _ := m.tabTargets()
	return controls
}

func pageNavigationModel() Model {
	m := ready(&fakeBackend{})
	m.width, m.height = 120, 32
	m.browsePage("overview")
	m.layout()
	return m
}

func TestPageNavigationArrowsSwitchContentWithoutLeavingSidebar(t *testing.T) {
	m := pageNavigationModel()
	for _, step := range []struct {
		key  tea.KeyPressMsg
		page string
	}{
		{special(tea.KeyUp), "overview"},
		{special(tea.KeyDown), "proxies"},
		{key("j"), "profiles"},
		{key("k"), "proxies"},
		{special(tea.KeyEnd), "settings"},
		{special(tea.KeyDown), "settings"},
		{special(tea.KeyHome), "overview"},
	} {
		m, _ = update(m, step.key)
		if m.page != step.page || m.focus != "nav."+step.page {
			t.Fatalf("%s: page=%s focus=%s; wanted navigation on %s", step.key.String(), m.page, m.focus, step.page)
		}
		g := dashboardGeometry(m.dashboardOptions())
		row := strings.Split(m.screen, "\n")[g.HeaderY]
		if !strings.Contains(ansi.Strip(ansi.Cut(row, g.X, m.width)), pageTitle(step.page)) {
			t.Fatal("navigation selection changed without updating the content header")
		}
		assertScreen(t, m, m.width, m.height)
	}
}

func TestPageNavigationEnterRestoresActionFocusWithoutActivatingIt(t *testing.T) {
	calls := 0
	backend := &fakeBackend{snapshot: app.Snapshot{Installed: true, ConfigReady: true, HasRun: true, GuideDismissed: true, Service: service.Status{Active: true, State: "active"}}, control: func(context.Context, string) error { calls++; return nil }}
	m := ready(backend)
	m.width, m.height = 120, 32
	m.snapshot = app.Snapshot{Installed: true, ConfigReady: true, HasRun: true, GuideDismissed: true, Service: service.Status{Active: true, State: "active"}}
	m.focus = "core.toggle"
	m.returnToNavigation()
	m.layout()
	id := m.id
	m, _ = update(m, special(tea.KeyEnter))
	if m.focus != "core.toggle" || m.page != "overview" || m.id != id || m.busy || m.failure != "" || calls != 0 {
		t.Fatalf("entering content activated the restored action: focus=%s busy=%v calls=%d failure=%q", m.focus, m.busy, calls, m.failure)
	}
	m, cmd := update(m, special(tea.KeyEnter))
	if !m.busy || m.id == id {
		t.Fatal("a subsequent Enter on the focused core toggle did not activate it")
	}
	actionCmd(t, cmd)()
	if calls != 1 {
		t.Fatalf("stop action ran %d times; expected exactly once", calls)
	}
	if m.cancel != nil {
		m.cancel()
	}
}

func TestPageNavigationOverviewStartsAtCardBeforeItsControls(t *testing.T) {
	m := pageNavigationModel()
	m.snapshot.Installed = true
	m.layout()
	m, _ = update(m, special(tea.KeyEnter))
	if !strings.HasPrefix(m.focus, "overview.card.") || m.busy || m.wizard.Open || m.form != "" {
		t.Fatalf("Overview did not enter a safe card focus: %s", m.focus)
	}
	id := m.id
	m, _ = update(m, special(tea.KeyEnter))
	if strings.HasPrefix(m.focus, "overview.card.") || m.busy || m.id != id || m.wizard.Open || m.form != "" {
		t.Fatal("entering a card's controls performed an action")
	}
}

func TestOverviewHeadingActionsRequireExplicitActivationAfterEnteringCard(t *testing.T) {
	for _, action := range []struct{ card, id string }{
		{"dashboard.control.core", "core.manage"},
		{"dashboard.profile.title", "card.profiles"},
		{"dashboard.overview.network", "network.configure"},
		{"dashboard.control.routingMode", "card.proxies"},
	} {
		t.Run(action.id, func(t *testing.T) {
			reads, mutations := 0, 0
			backend := &fakeBackend{snapshot: app.Snapshot{
				Installed: true, ConfigReady: true, HasRun: true, GuideDismissed: true,
				Service:       service.Status{Active: true, State: "active"},
				Mode:          app.ModeStatus{Desired: "rule", Actual: "rule", Running: true},
				TerminalProxy: shellproxy.Status{State: "off", Shell: "bash"},
			}}
			backend.getSettings = func(context.Context) (app.RuntimeSettings, error) { reads++; return app.RuntimeSettings{}, nil }
			backend.control = func(context.Context, string) error { mutations++; return nil }
			backend.mode = func(context.Context, string) error { mutations++; return nil }
			m := ready(backend)
			defer m.stopRuntime()
			m.width, m.height, m.focus = 160, 45, "overview.card."+action.card
			m.layout()
			id := m.id
			m, _ = update(m, special(tea.KeyEnter))
			if m.page != "overview" || m.focus != action.id || m.id != id || m.busy || m.network.Open || m.wizard.Open || reads != 0 || mutations != 0 {
				t.Fatalf("entering a card activated its heading navigation: page=%s focus=%s", m.page, m.focus)
			}
		})
	}
}

func TestPageNavigationNetworkSettingsRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name, shell, target string
		host, mouse         bool
		width, height       int
	}{
		{"current shell", "zsh", "network.terminalDetails", false, false, 120, 32},
		{"sudo host", "", "network.terminalDetails", true, true, 40, 16},
		{"root shell and host", "bash", "network.terminalDetails", true, true, 160, 45},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := settingsTestSnapshot()
			if !tc.host {
				s.Capabilities.Scope, s.Capabilities.TUN = "user", app.Capability{}
			}
			s.TerminalProxy.State = "unsupported"
			if tc.shell != "" {
				s.TerminalProxy = shellproxy.Status{State: "off", Shell: tc.shell}
			}
			m := ready(&fakeBackend{snapshot: s})
			directionCleanup(t, &m)
			m.width, m.height, m.focus = tc.width, tc.height, "network.configure"
			m.settings.Tab = settings.Resources
			m.revealContentFocus()
			m.layout()
			scroll, id := m.scroll, m.id
			if tc.mouse {
				m, _ = clickTarget(t, m, "network.configure")
			} else {
				m, _ = update(m, special(tea.KeyEnter))
			}
			if m.page != "settings" || m.focus != tc.target || m.settings.Tab != settings.Resources || m.network.Open || m.id != id {
				t.Fatalf("configuration landed at %s/%s instead of %s", m.page, m.focus, tc.target)
			}
			if !strings.Contains(ansi.Strip(m.screen), m.tr("settings.network")) || !hasAction(m.targets, tc.target) {
				t.Fatal("the network section and focused row must both be visible")
			}
			if hits := m.contentTargets(); !hasAction(hits, "network.terminalDetails") || !hasAction(hits, "network.tunDetails") {
				t.Fatal("network settings rows do not match the current session and service scope")
			}
			if tc.mouse {
				m, _ = clickTarget(t, m, "network.returnOverview")
			} else {
				m, _ = update(m, special(tea.KeyEscape))
			}
			if m.page != "overview" || m.focus != "network.configure" || !hasAction(m.targets, m.focus) || m.scroll != scroll {
				t.Fatalf("return from settings lost the overview action: %s/%s, scroll %d, want %d", m.page, m.focus, m.scroll, scroll)
			}
		})
	}
}

func TestUnavailableTUNDetailsAreReadOnly(t *testing.T) {
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}})
	directionCleanup(t, &m)
	m.navigate("settings")
	m.focus = "network.tunDetails"
	m.activate(m.focus)
	m.layout()
	if !m.network.Open || len(m.network.Controls) != 1 || m.network.Controls[0] != "ports.cancel" ||
		!strings.Contains(ansi.Strip(m.screen), m.tr("network.tunConfig.userHelp")) {
		t.Fatalf("unavailable TUN must explain the limitation with only Close, got %v\n%s", m.network.Controls, ansi.Strip(m.screen))
	}
}

func TestPageNavigationNetworkSettingsReturnAfterCapabilityLoss(t *testing.T) {
	s := settingsTestSnapshot()
	s.Capabilities.Scope, s.Capabilities.TUN = "user", app.Capability{}
	s.TerminalProxy = shellproxy.Status{State: "off", Shell: "fish"}
	m := ready(&fakeBackend{snapshot: s})
	directionCleanup(t, &m)
	m.width, m.height, m.focus = 80, 24, "network.configure"
	m, _ = update(m, special(tea.KeyEnter))
	m.snapshot.TerminalProxy.State = "unsupported"
	m.layout()
	m, _ = update(m, special(tea.KeyEscape))
	if m.page != "overview" || m.focus != "network.configure" || !hasAction(m.targets, "network.configure") {
		t.Fatalf("return after the shell became unavailable lost its card: %s/%s", m.page, m.focus)
	}
}

func TestPageNavigationCoreCardControlsAndManagementShortcut(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.width, m.height, m.focus = 120, 32, "overview.card.dashboard.control.core"
	m.layout()
	id := m.id
	m, _ = update(m, special(tea.KeyEnter))
	if m.focus != "core.manage" || m.wizard.Open || m.busy || m.id != id {
		t.Fatalf("entering the core card did not safely focus Manage: %s", m.focus)
	}
	m, _ = update(m, special(tea.KeyTab))
	if m.focus != "core.toggle" || m.busy {
		t.Fatalf("Tab did not focus the service control: %s", m.focus)
	}
	m, _ = update(m, key("i"))
	if m.page != "overview" || !m.wizard.Open || m.wizard.Step != core.Manage || m.wizard.Focus != "check-update" || m.busy || m.id != id {
		t.Fatal("the independent i shortcut did not open version details directly")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.wizard.Open || m.page != "overview" || m.focus != "core.toggle" {
		t.Fatal("closing shortcut-opened details lost the original core control")
	}
	m, _ = update(m, shiftTab())
	if m.focus != "core.manage" || m.contextHelp() != m.controlActionHelp(m.tr("navigation.controls.manageCore")) {
		t.Fatalf("Shift+Tab did not restore Manage and its action hint: %s / %s", m.focus, m.contextHelp())
	}
}

func TestPageNavigationOverviewManageRevealsInstalledVersionAndReturns(t *testing.T) {
	for _, tc := range []struct {
		entry, language string
		width, height   int
		openDetails     bool
	}{
		{"enter", i18n.English, 160, 45, true},
		{"space", i18n.Chinese, 80, 24, false},
		{"click", i18n.Chinese, 40, 16, true},
	} {
		t.Run(tc.entry, func(t *testing.T) {
			m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
			directionCleanup(t, &m)
			m.locale, m.width, m.height = i18n.New(tc.language), tc.width, tc.height
			m.focus = "overview.card.dashboard.control.core"
			if tc.entry == "click" {
				m.scroll = 1 // The link remains visible in the partially scrolled card.
				m.pageViews["settings"] = pageViewState{focus: "restart", scroll: 200}
			}
			m.layout()
			id, scroll := m.id, m.scroll
			if tc.entry == "click" {
				m, _ = clickTarget(t, m, "core.manage")
			} else {
				m, _ = update(m, special(tea.KeyEnter))
				if m.focus != "core.manage" || m.page != "overview" {
					t.Fatalf("entering the card focused %s/%s", m.page, m.focus)
				}
				activate := special(tea.KeyEnter)
				if tc.entry == "space" {
					activate = special(tea.KeySpace)
				}
				m, _ = update(m, activate)
			}
			if m.page != "settings" || m.focus != "install" || m.wizard.Open || m.busy || m.id != id {
				t.Fatalf("Manage should navigate to the installed-version row: page=%s focus=%s details=%t busy=%t", m.page, m.focus, m.wizard.Open, m.busy)
			}
			if m.pageHeader().owns("network.returnOverview") {
				t.Fatal("Manage exposed the network settings return button")
			}
			row := settingsPaintedTarget(t, m.screen, m.targets, "install")
			if !strings.HasPrefix(row, "›") || !strings.Contains(row, m.snapshot.Version) {
				t.Fatalf("installed version and focus should both be visible: %q", row)
			}
			if tc.width == 40 {
				g := dashboardGeometry(m.navigationOptions())
				hit := findTarget(t, m, "install")
				before := strings.Split(m.screen, "\n")[g.Y:hit.Y]
				if m.scroll == 0 || !strings.Contains(ansi.Strip(strings.Join(before, "\n")), m.tr("settings.core")) {
					t.Fatal("narrow settings did not reveal the core management title above the focused version")
				}
			}
			m, _ = update(m, special(tea.KeyTab))
			if m.focus != settings.AutostartID || !hasAction(m.targets, m.focus) || m.wizard.Open || m.busy || m.id != id {
				t.Fatalf("Tab from the installed version should focus Autostart: focus=%s", m.focus)
			}
			m, _ = update(m, shiftTab())
			if m.focus != "install" || !hasAction(m.targets, m.focus) {
				t.Fatalf("Shift+Tab from Autostart should focus the installed version: focus=%s", m.focus)
			}
			if tc.openDetails {
				m, _ = update(m, special(tea.KeyEnter))
				if !m.wizard.Open || m.wizard.Step != core.Manage || m.wizard.Focus != "check-update" || m.busy || m.id != id {
					t.Fatal("activating the installed version did not open its details")
				}
				m, _ = update(m, special(tea.KeyEscape))
				if m.wizard.Open || m.page != "settings" || m.focus != "install" || !hasAction(m.targets, m.focus) {
					t.Fatalf("Esc from details should restore the visible version row: %s/%s", m.page, m.focus)
				}
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.page != "overview" || m.focus != "core.manage" || !hasAction(m.targets, m.focus) || m.scroll != scroll {
				t.Fatalf("Esc from settings should restore the Manage link: page=%s focus=%s scroll=%d", m.page, m.focus, m.scroll)
			}
		})
	}
}

func TestPageNavigationOrdinarySettingsKeepsItsOwnBackAction(t *testing.T) {
	for _, entry := range []string{"after leaving settings", "same-page digit", "same-page sidebar"} {
		t.Run(entry, func(t *testing.T) {
			m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
			directionCleanup(t, &m)
			m.width, m.height = 160, 45
			m.layout()
			m, _ = clickTarget(t, m, "core.manage")
			if m.page != "settings" {
				t.Fatal("Manage did not open Settings")
			}
			if entry == "after leaving settings" {
				m, _ = update(m, key("6"))
			}
			if entry == "same-page sidebar" {
				m, _ = clickTarget(t, m, "nav.settings")
			} else {
				m, _ = update(m, key("7"))
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.page != "settings" || m.focus != "nav.settings" {
				t.Fatalf("opening Settings from navigation inherited a previous Manage link: %s/%s", m.page, m.focus)
			}
		})
	}
}

func TestOverviewManageIgnoresStaleActivation(t *testing.T) {
	for _, tc := range []struct {
		name                             string
		ready, installed, busy, quitting bool
	}{
		{name: "missing snapshot", installed: true},
		{name: "uninstalled", ready: true},
		{name: "busy", ready: true, installed: true, busy: true},
		{name: "quitting", ready: true, installed: true, quitting: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := ready(&fakeBackend{snapshot: onboardingDefaultSnapshot()})
			m.focus = "core.manage"
			m.snapshotReady, m.snapshot.Installed, m.busy, m.quitting = tc.ready, tc.installed, tc.busy, tc.quitting
			if cmd := m.activate(m.focus); cmd != nil || m.page != "overview" || m.wizard.Open || m.wizard.Inline || strings.Contains(m.contextHelp(), "Enter") {
				t.Fatal("stale Manage focus exposed installation or management")
			}
		})
	}
}

func TestPageNavigationRemovingCoreMovesWebsiteFocusToInstallation(t *testing.T) {
	m := pageNavigationModel()
	m.snapshot.Installed = true
	m.focus = "overview.card.dashboard.website.title"
	m.layout()
	if !hasAction(m.contentTargets(), m.focus) {
		t.Fatal("installed overview lost its website card")
	}
	m.snapshot.Installed = false
	m.layout()
	if m.focus != "setup.install" || !hasAction(m.contentTargets(), m.focus) {
		t.Fatalf("uninstalled overview left an invisible website focus: %s", m.focus)
	}
}

func TestPageNavigationEscapeReturnsToSidebarWithoutDismissingToast(t *testing.T) {
	m := pageNavigationModel()
	m.navigate("overview")
	m.notification.Items = []notice.Item{{ID: 77, Kind: "error", Page: "profiles", Context: "Update", Message: "Subscription is unavailable"}}
	m.layout()
	m, _ = update(m, special(tea.KeyEscape))
	if m.focus != "nav.overview" || m.page != "overview" {
		t.Fatalf("Escape did not return to current-page navigation: %s / %s", m.page, m.focus)
	}
	if len(m.notification.Items) != 1 || m.notification.Items[0].ID != 77 {
		t.Fatal("an ordinary toast consumed or was dismissed by navigation Escape")
	}
}

func TestPageNavigationDigitKeysEnterContent(t *testing.T) {
	m := pageNavigationModel()
	for index, page := range prefs.StartPages() {
		m, _ = update(m, key(fmt.Sprint(index+1)))
		if m.page != page || strings.HasPrefix(m.focus, "nav.") || m.focus == "menu" || m.sidebarOpen {
			t.Fatalf("shortcut %d did not enter %s content: page=%s focus=%s", index+1, page, m.page, m.focus)
		}
		if m.busy || m.wizard.Open || m.form != "" {
			t.Fatal("a page shortcut activated an operation")
		}
	}
}

func TestPageNavigationRestoresScrollSelectionAndDraft(t *testing.T) {
	m := pageNavigationModel()
	for index := 0; index < 40; index++ {
		m.snapshot.Profiles = append(m.snapshot.Profiles, fmt.Sprintf("profile-%02d", index))
	}
	m.navigate("profiles")
	m.profilesUI.URL.SetValue("https://example.invalid/unfinished-subscription")
	m.focusBodyControl("profile.20")
	m.layout()
	wantScroll := m.scroll
	if wantScroll == 0 {
		t.Fatal("fixture did not focus a profile below the fold")
	}
	m.returnToNavigation()
	m, _ = update(m, special(tea.KeyEnd), key("3"))
	if m.page != "profiles" || m.focus != "profile.20" || m.scroll != wantScroll || m.profilesUI.URL.Value() != "https://example.invalid/unfinished-subscription" {
		t.Fatalf("returning reset the profile view: focus=%s scroll=%d want=%d draft=%q", m.focus, m.scroll, wantScroll, m.profilesUI.URL.Value())
	}
	m, _ = update(m, key("3"))
	if m.focus != "profile.20" || m.scroll != wantScroll {
		t.Fatal("selecting the current page reset its content position")
	}
}

func TestPageNavigationRestoresProfilesAndNodesByIdentity(t *testing.T) {
	t.Run("profile", func(t *testing.T) {
		m := pageNavigationModel()
		m.snapshot.Profiles = []string{"alpha", "beta", "gamma"}
		m.navigate("profiles")
		m.focus = "profile.1" // beta
		m.browsePage("settings")
		m.snapshot.Profiles = []string{"gamma", "alpha", "beta"}
		m.navigate("profiles")
		assertFocus(t, m, "profile.2")
	})
	t.Run("node", func(t *testing.T) {
		m := pageNavigationModel()
		m.snapshot.Installed, m.snapshot.Service.Active = true, true
		m.snapshot.Groups = []controller.Group{{Name: "A", Type: "Selector", All: []string{"a1"}}, {Name: "B", Type: "Selector", All: []string{"b1", "b2"}}}
		setProxyTestGroup(&m, "B")
		m.navigate("proxies")
		m.focus = "node.1.1"
		m.browsePage("overview")
		m.snapshot.Groups = []controller.Group{{Name: "B", Type: "Selector", All: []string{"b2", "b1"}}, {Name: "A", Type: "Selector", All: []string{"a1"}}}
		m.navigate("proxies")
		if m.focus != "node.0.0" || m.proxies.ActiveGroup != "B" {
			t.Fatalf("restored a different proxy after reordering: focus=%s group=%s", m.focus, m.proxies.ActiveGroup)
		}
	})
}

func TestPageNavigationCompactDrawerBrowsesAndEntersContent(t *testing.T) {
	m := pageNavigationModel()
	m.width, m.height = 80, 24
	m.returnToNavigation()
	m.layout()
	m, _ = update(m, special(tea.KeyDown))
	if !m.sidebarOpen || m.page != "overview" || m.focus != "nav.overview" {
		t.Fatal("opening the drawer skipped the current page")
	}
	m, _ = update(m, special(tea.KeyDown))
	if !m.sidebarOpen || m.page != "proxies" || m.focus != "nav.proxies" {
		t.Fatal("drawer browsing failed to update content while keeping navigation open")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.sidebarOpen || m.page != "proxies" || strings.HasPrefix(m.focus, "nav.") || m.focus == "menu" {
		t.Fatal("Enter did not close the drawer and enter its current page")
	}
	m.returnToNavigation()
	m, _ = update(m, special(tea.KeyDown), special(tea.KeyDown))
	if m.page != "profiles" {
		t.Fatal("fixture did not browse to another page")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.sidebarOpen || m.focus != "menu" || m.page != "profiles" {
		t.Fatal("closing the drawer reverted the page or did not return to Menu")
	}
}

func TestPageNavigationMouseFocusFollowsSidebarAndDrawer(t *testing.T) {
	for _, width := range []int{120, 80} {
		for index, page := range prefs.StartPages() {
			t.Run(fmt.Sprintf("%d/%s", width, page), func(t *testing.T) {
				setup := func() Model {
					m := pageNavigationModel()
					m.width, m.height = width, 32
					directionCleanup(t, &m)
					m.layout()
					return m
				}
				clicked, keyboard := setup(), setup()
				if width < frame.SidebarMinWidth {
					clicked.returnToNavigation()
					clicked.activate("menu")
					clicked.layout()
				}
				clicked, _ = clickTarget(t, clicked, "nav."+page)
				keyboard, _ = update(keyboard, key(fmt.Sprint(index+1)))
				if clicked.page != page || clicked.focus != keyboard.focus || clicked.sidebarOpen ||
					strings.HasPrefix(clicked.focus, "nav.") || clicked.focus == "menu" {
					t.Fatalf("click entered %s/%s, digit entered %s/%s", clicked.page, clicked.focus, keyboard.page, keyboard.focus)
				}
				if clicked.busy || clicked.menu.IsOpen() || clicked.dashboardDimmed() || clicked.connections.Detail != nil {
					t.Fatal("navigation activated the first control")
				}
			})
		}
	}
}

func TestPageNavigationClickDrawerDuringWrite(t *testing.T) {
	m := pageNavigationModel()
	directionCleanup(t, &m)
	m.width, m.height = 80, 24
	m.newJob("action")
	m.layout()
	id := m.id
	m, _ = clickTarget(t, m, "menu")
	if !m.sidebarOpen {
		t.Fatal("clicking the menu while busy did not open the drawer")
	}
	m, _ = clickTarget(t, m, "nav.logs")
	if m.page != "logs" || m.sidebarOpen || !m.busy || m.id != id {
		t.Fatal("navigating during a background write disturbed the active job")
	}
}

func TestPageNavigationCanBrowseDuringBackgroundWriteWithoutCanceling(t *testing.T) {
	m := pageNavigationModel()
	m.begin("Updating", "Updated", func(context.Context) error { return nil }, notificationOperation{Key: "profile.refresh:work", Context: "Work profile"})
	defer m.cancel()
	m.returnToNavigation()
	m.layout()
	id, operationCtx := m.id, m.opCtx
	m, _ = update(m, special(tea.KeyDown))
	if m.page != "proxies" || m.focus != "nav.proxies" || !m.busy || m.id != id || operationCtx.Err() != nil {
		t.Fatal("browsing during a background write canceled or replaced the operation")
	}
	m, _ = update(m, special(tea.KeyEnter), special(tea.KeyEscape))
	if m.focus != "nav.proxies" || !m.busy || m.id != id || operationCtx.Err() != nil {
		t.Fatal("returning to navigation canceled a background write")
	}
}

func TestPageNavigationActiveFocusSurvivesSnapshotReordering(t *testing.T) {
	t.Run("profile", func(t *testing.T) {
		m := pageNavigationModel()
		m.snapshot.Profiles = []string{"alpha", "beta", "gamma"}
		m.navigate("profiles")
		m.focus = "profile.1"
		m.layout()
		m.snapshot.Profiles = []string{"gamma", "alpha", "beta"}
		m.layout()
		if m.focus != "profile.2" || m.pageViews["profiles"].profile != "beta" {
			t.Fatalf("refresh reassigned active profile focus: focus=%s identity=%s", m.focus, m.pageViews["profiles"].profile)
		}
	})
	t.Run("node", func(t *testing.T) {
		m := pageNavigationModel()
		m.snapshot.Installed, m.snapshot.Service.Active = true, true
		m.snapshot.Groups = []controller.Group{{Name: "A", Type: "Selector", All: []string{"a1"}}, {Name: "B", Type: "Selector", All: []string{"b1", "b2"}}}
		setProxyTestGroup(&m, "B")
		m.navigate("proxies")
		m.focus = "node.1.1"
		m.layout()
		m.snapshot.Groups = []controller.Group{{Name: "B", Type: "Selector", All: []string{"b2", "b1"}}, {Name: "A", Type: "Selector", All: []string{"a1"}}}
		m.layout()
		if m.focus != "node.0.0" || m.pageViews["proxies"].node != "b2" {
			t.Fatalf("refresh reassigned active proxy focus: focus=%s identity=%s", m.focus, m.pageViews["proxies"].node)
		}
		m.snapshot.Groups[0].All = []string{"b1"}
		m.layout()
		assertFocus(t, m, "group.0")
	})
}

func TestPageNavigationExternallyInstalledCoreRestoresVisibleCardFocus(t *testing.T) {
	m := pageNavigationModel()
	m.navigate("overview")
	m.layout()
	oldFocus := m.focus
	if oldFocus != "setup.install" {
		t.Fatalf("fixture did not focus the setup action: %s", oldFocus)
	}
	m.snapshot.Installed = true
	m.layout()
	if m.focus == oldFocus || !strings.HasPrefix(m.focus, "overview.card.") {
		t.Fatalf("removed guide left an invisible content focus: %s", m.focus)
	}
	found := false
	for _, target := range m.contentTargets() {
		found = found || target.ID == m.focus
	}
	if !found {
		t.Fatal("fallback Overview card has no current content target")
	}
}

func TestPageNavigationOverviewCardIDsRemainUniqueAndStableAcrossResize(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, state := range []struct {
			name                      string
			installed, guideDismissed bool
		}{
			{name: "setup"},
			{name: "dismissed", guideDismissed: true},
			{name: "installed", installed: true},
			{name: "installed-dismissed", installed: true, guideDismissed: true},
		} {
			t.Run(fmt.Sprintf("%s/%s", language, state.name), func(t *testing.T) {
				m := pageNavigationModel()
				m.locale = i18n.New(language)
				m.snapshot.Installed, m.snapshot.GuideDismissed = state.installed, state.guideDismissed
				setup := !state.installed
				m.focus = "overview.card.dashboard.overview.ipInfo"
				if setup {
					m.focus = "setup.install"
				}
				wantFocus := m.focus
				var wantIDs []string
				if !setup {
					wantIDs = []string{
						"overview.card.dashboard.control.core", "overview.card.dashboard.profile.title",
						"overview.card.dashboard.overview.network", "overview.card.dashboard.control.routingMode",
						"overview.card.dashboard.website.title", "overview.card.dashboard.overview.ipInfo", "overview.card.dashboard.traffic.title",
					}
				}
				for _, width := range []int{20, 30, 60, 120, 240, 20} {
					m.width = width
					m.layout()
					if width == 20 && !setup && dashboardBodyWidth(m.navigationOptions()) != 16 {
						t.Fatal("narrow fixture no longer exercises a 16-column card body")
					}
					cards := m.overviewCards()
					if len(cards) != len(wantIDs) {
						t.Fatalf("width %d: found %d cards; want %d", width, len(cards), len(wantIDs))
					}
					seen := make(map[string]bool)
					ids := make([]string, len(cards))
					for index, card := range cards {
						if seen[card.ID] {
							t.Fatalf("width %d: duplicate Overview card ID %s", width, card.ID)
						}
						seen[card.ID] = true
						ids[index] = card.ID
					}
					if strings.Join(ids, "\n") != strings.Join(wantIDs, "\n") {
						t.Fatalf("width %d: consolidated card IDs changed: got %v, want %v", width, ids, wantIDs)
					}
					if m.focus != wantFocus {
						t.Fatalf("width %d: resizing moved focus from %s to %s", width, wantFocus, m.focus)
					}
				}
			})
		}
	}
}
