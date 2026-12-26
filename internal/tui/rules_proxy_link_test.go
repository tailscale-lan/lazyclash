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
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/rules"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestRulesProxyLinkLocatesExactGroupAndRestoresList(t *testing.T) {
	for _, test := range []struct {
		name, mode string
		width      int
		expanded   bool
	}{
		{name: "clipped table target in Global mode", mode: "global", width: 160},
		{name: "wrapped target in narrow layout", mode: "rule", width: 60, expanded: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			m := rulesMouseModel(t, 70, test.width, 20)
			label := strings.Repeat("实验组🚀", 7)
			name := label + "-primary"
			m.snapshot.Mode = app.ModeStatus{Actual: test.mode, Desired: test.mode}
			m.snapshot.Groups = []controller.Group{
				{Name: label + "-other", Type: "Selector"},
				{Name: name, Type: "Selector", Now: "active-node", All: []string{"other-node", "active-node"}},
			}
			m.syncProxies()
			rule := m.rules.Snapshot.Rules[23]
			rule.Proxy, rule.Size, rule.Extra = name, -1, &controller.RuleExtra{Disabled: true}
			m.rules.Snapshot.Rules[23] = rule
			m.rules.Search.SetValue("example.invalid")
			m.selectRule("rule.23")
			m.revealRule()
			m.layout()
			if test.expanded {
				m, _ = update(m, special(tea.KeyEnter))
				if m.rules.Expanded != rules.Identity(rule) {
					t.Fatal("Enter did not expand the long target within Rules")
				}
			}

			lines := strings.Split(m.screen, "\n")
			var fragments strings.Builder
			var link layout.Region
			for _, target := range m.targets {
				if target.ID == "rules.proxy.23" {
					fragments.WriteString(ansi.Strip(ansi.Cut(lines[target.Y], target.X, target.X+target.W)))
					link = target
				}
			}
			displayed := fragments.String()
			if test.expanded && displayed != name {
				t.Fatalf("wrapped hit regions cover %q, want complete group %q", displayed, name)
			}
			if !test.expanded && (!strings.HasSuffix(displayed, "…") || !strings.HasPrefix(name, strings.TrimSuffix(displayed, "…"))) {
				t.Fatalf("clipped hit region covers %q", displayed)
			}
			if hasAction(m.focusTargets(), link.ID) || !strings.Contains(m.contextHelp(), m.tr("navigation.rules.open_proxy")) {
				t.Fatal("the proxy action must be reachable from the focused rule without an extra Tab stop")
			}
			if test.expanded {
				// Scroll the start of the rule out of view. Returning should keep
				// the same visible fragment instead of revealing the whole rule.
				m.scroll += link.Y - dashboardGeometry(m.dashboardOptions()).Y
				m.layout()
				link = findTarget(t, m, link.ID)
			}

			scroll, expanded := m.scroll, m.rules.Expanded
			m, _ = click(m, link)
			if m.page != "proxies" || m.proxies.ActiveGroup != name || m.focus != "node.1.1" || !hasAction(m.targets, "node.1.1") {
				t.Fatalf("click did not reveal the exact group's observed member: page=%s group=%q focus=%s", m.page, m.proxies.ActiveGroup, m.focus)
			}
			m, _ = update(m, key("5"))
			if m.page != "rules" || m.focus != "rule.23" || m.scroll != scroll ||
				m.rules.Search.Value() != "example.invalid" || m.rules.Expanded != expanded {
				t.Fatalf("return lost the rule browsing position: page=%s focus=%s scroll=%d want=%d", m.page, m.focus, m.scroll, scroll)
			}
			m, _ = update(m, special(tea.KeyRight))
			if m.page != "proxies" || m.proxies.ActiveGroup != name || m.focus != "node.1.1" || m.snapshot.Mode.Actual != test.mode {
				t.Fatalf("Right did not reopen the same group in %s mode", test.mode)
			}
		})
	}
}

func TestRulesProxyLinkRequiresAnAvailableGroup(t *testing.T) {
	m := rulesModel(t, &fakeBackend{})
	m.snapshot.Mode.Actual = "rule"
	m.snapshot.Groups = []controller.Group{{Name: "PROXY", Type: "Selector", All: []string{"standalone"}}}
	m.snapshot.Proxies = map[string]controller.Proxy{"standalone": {Type: "Shadowsocks"}}
	m.rules.Snapshot.Rules = append(m.rules.Snapshot.Rules, controller.Rule{Index: 3, Type: "Domain", Payload: "single-node.com", Proxy: "standalone"})
	m.syncProxies()
	m.layout()
	if !hasAction(m.targets, "rules.proxy.0") {
		t.Fatal("the group has no link")
	}
	for _, id := range []string{"rules.proxy.1", "rules.proxy.2", "rules.proxy.3"} {
		if hasAction(m.targets, id) {
			t.Fatalf("unexpected link for a built-in target or standalone node: %s", id)
		}
	}
	for _, state := range []string{"direct", "unavailable"} {
		t.Run(state, func(t *testing.T) {
			if state == "direct" {
				m.snapshot.Mode.Actual = "direct"
			} else {
				m.snapshot.Mode.Actual, m.snapshot.APIError = "rule", "fixture unavailable"
			}
			m.syncProxies()
			m.layout()
			if hasAction(m.targets, "rules.proxy.0") || strings.Contains(m.contextHelp(), m.tr("navigation.rules.open_proxy")) {
				t.Fatal("an unavailable group still has an action")
			}
			m, _ = update(m, special(tea.KeyRight))
			if m.page != "rules" {
				t.Fatal("Right opened an unavailable destination")
			}
		})
	}
}

func TestRulesProxyLinkStartsANewReferencePath(t *testing.T) {
	for _, width := range []int{80, 160} {
		m, backend := proxiesModel(t, width, 32)
		m.snapshot.Mode = app.ModeStatus{Actual: "global", Desired: "global"}
		m.syncProxies()
		m.focus = "group.8" // GLOBAL
		m.layout()
		m, _ = update(m, key("o"))
		m.focus = "node.8.0" // GLOBAL -> PROXY
		m.layout()
		m, _ = update(m, key("o"))
		if m.proxies.ActiveGroup != "PROXY" {
			t.Fatal("fixture did not enter the previous proxy group")
		}

		m.browsePage("rules")
		m.rules.Active, m.rules.Received = true, true
		m.rules.Source = rules.SourceOf(m.snapshot)
		m.rules.Snapshot = app.RuleSnapshot{State: "ready", Rules: []controller.Rule{{Index: 0, Type: "Match", Proxy: "YouTube"}}}
		m.focus = "rule.0"
		m, _ = update(m, special(tea.KeyRight))
		if m.proxies.ActiveGroup != "YouTube" || m.focus != "node.3.0" || !hasAction(m.targets, "proxies.reference.3.0") {
			t.Fatalf("width %d: rule link hid the valid YouTube -> PROXY reference (focus %s)", width, m.focus)
		}
		m, _ = update(m, key("o"))
		if m.proxies.ActiveGroup != "PROXY" {
			t.Fatal("could not enter the referenced group")
		}
		m, _ = update(m, special(tea.KeyEscape))
		if m.proxies.ActiveGroup != "YouTube" || m.focus != "node.3.0" {
			t.Fatal("Escape did not restore the linked group")
		}
		m, _ = update(m, special(tea.KeyEscape))
		if len(m.proxies.History) != 0 || m.proxies.ActiveGroup != "GLOBAL" || m.focus != "node.8.0" || backend.selections != 0 {
			t.Fatalf("width %d: did not restore the Global directory: group=%s focus=%s", width, m.proxies.ActiveGroup, m.focus)
		}
	}
}

func TestRulesProxyLinkReturnGroupDoesNotCountAsAnAncestor(t *testing.T) {
	m, _ := proxiesModel(t, 160, 32) // Rule directory with PROXY expanded.
	m.browsePage("rules")
	m.rules.Active, m.rules.Received = true, true
	m.rules.Source = rules.SourceOf(m.snapshot)
	m.rules.Snapshot = app.RuleSnapshot{State: "ready", Rules: []controller.Rule{{Index: 0, Type: "Match", Proxy: "GLOBAL"}}}
	m.focus = "rule.0"
	m, _ = update(m, special(tea.KeyRight))
	m, _ = update(m, key("o")) // GLOBAL -> PROXY
	if m.proxies.ActiveGroup != "PROXY" || len(m.proxies.History) != 2 {
		t.Fatal("the saved directory blocked a valid reference")
	}
	if !m.proxyFrame().ReferenceInPath("PROXY", "GLOBAL") {
		t.Fatal("the actual parent must still count as an ancestor")
	}
}

func TestRulesProxyLinkHoverTracksScroll(t *testing.T) {
	m := rulesMouseModel(t, 40, 160, 24)
	m.snapshot.Mode.Actual = "rule"
	m.snapshot.Groups = []controller.Group{{Name: "默认代理", Type: "Selector"}}
	m.syncProxies()
	m.layout()

	link := findTarget(t, m, "rules.proxy.0")
	m, _ = update(m, tea.MouseWheelMsg{X: link.X, Y: link.Y, Button: tea.MouseWheelDown})
	if m.hover != "rules.proxy.3" || m.focus != "rule.0" {
		t.Fatalf("scroll left hover on the wrong link or moved focus: hover=%s focus=%s", m.hover, m.focus)
	}
	row := findTarget(t, m, "rule.3")
	expectThemeColor(t, "link hover leaves row alone", themeViewCells(m).CellAt(row.X, row.Y).Style.Bg, theme.Background)
	m, _ = update(m, tea.MouseMotionMsg{X: link.X - 2, Y: link.Y})
	if m.hover != "rule.3" {
		t.Fatalf("the routing arrow still hovers the link: hover=%s", m.hover)
	}
	expectThemeColor(t, "rule body hover", themeViewCells(m).CellAt(row.X, row.Y).Style.Bg, theme.HoverBackground)
}

func openFilteredRuleLink(t *testing.T, width int, lang string) (Model, int) {
	t.Helper()
	m := rulesMouseModel(t, 40, width, 20)
	m.locale = i18n.New(lang)
	m.snapshot.Mode.Actual = "rule"
	m.snapshot.Groups = []controller.Group{{Name: "默认代理", Type: "Selector", Now: "node", All: []string{"node", "another"}}}
	m.syncProxies()
	m.rules.Search.SetValue("example.invalid")
	m.selectRule("rule.23")
	m.revealRule()
	m.layout()
	scroll := m.scroll
	m, _ = update(m, special(tea.KeyRight))
	if m.page != "proxies" || m.ruleOrigin == nil || m.ruleOrigin.number != 24 || !hasAction(m.targets, returnRuleID) {
		t.Fatalf("%d: no return action from rule 24: %s/%s\n%s", width, m.page, m.focus, ansi.Strip(m.screen))
	}
	return m, scroll
}

func TestRulesProxyReturnKeepsQueryAndPosition(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{26, 40, 49, 50, 54, 60, 70, 80, 114, 115, 120, 160} {
			t.Run(fmt.Sprintf("%s/%d", lang, width), func(t *testing.T) {
				m, scroll := openFilteredRuleLink(t, width, lang)
				assertScreen(t, m, m.width, m.height)
				header := findTarget(t, m, returnRuleID)
				if !strings.Contains(m.contextHelp(), "Backspace "+m.tr("rules.return_label", 24)) {
					t.Fatalf("missing shortcut on proxy page: %q", m.contextHelp())
				}
				if width >= 80 && !strings.Contains(ansi.Strip(m.screen), "Backspace") {
					t.Fatalf("visible footer omitted the shortcut: %q", strings.Split(ansi.Strip(m.screen), "\n")[m.height-1])
				}
				if width%2 == 0 {
					m, _ = click(m, header)
				} else {
					m, _ = update(m, special(tea.KeyBackspace))
				}
				if m.page != "rules" || m.focus != "rule.23" || m.rules.Search.Value() != "example.invalid" || m.scroll != scroll || m.busy {
					t.Fatalf("lost source %s/%s, scroll %d want %d, query %q", m.page, m.focus, m.scroll, scroll, m.rules.Search.Value())
				}
				m, _ = update(m, key("2"))
				if m.ruleOrigin != nil || m.pageHeader().owns(returnRuleID) {
					t.Fatal("ordinary navigation retained a completed rule link")
				}
			})
		}
	}
}

func TestRulesProxyReturnDoesNotOverrideSearchOrEscape(t *testing.T) {
	m, _ := openFilteredRuleLink(t, 80, i18n.English)
	m, _ = update(m, key("/"), key("a"), special(tea.KeyBackspace))
	if m.page != "proxies" || m.proxies.Search.Value() != "" || !m.proxies.Editing || strings.Contains(m.contextHelp(), "Backspace") {
		t.Fatal("return action took Backspace from proxy search")
	}
	m, _ = update(m, special(tea.KeyEscape), special(tea.KeyEscape))
	if m.page != "proxies" || m.ruleOrigin == nil {
		t.Fatal("Esc skipped the proxy reference stack")
	}
	m, _ = update(m, key("1"), key("2"), special(tea.KeyBackspace))
	if m.page != "proxies" || m.pageHeader().owns(returnRuleID) {
		t.Fatal("an unrelated visit inherited the previous rule link")
	}
}

func TestRulesProxyReturnWhileSourceChanges(t *testing.T) {
	for _, first := range []string{"status", "rules", "sidebar"} {
		t.Run(first, func(t *testing.T) {
			m, _ := openFilteredRuleLink(t, 120, i18n.English)
			m, _ = update(m, special(tea.KeyBackspace))
			changed, status := m.rules.Snapshot, m.snapshot
			status.Generation = "replacement"
			if first == "rules" {
				changed.Source.Generation = status.Generation
				status.Source = changed.Source
				m, _ = update(m, rules.ReadResult{Generation: m.rules.Generation, Snapshot: changed})
			}
			want := "rules.search"
			if first == "sidebar" {
				m, _ = update(m, special(tea.KeyEscape))
				want = "nav.rules"
			}
			m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: status})
			if !m.rules.Pending {
				t.Fatal("missing read of replacement source")
			}
			m, _ = update(m, rules.ReadResult{Generation: m.rules.Generation, Snapshot: changed})
			if m.focus != want || m.pageViews["rules"].focus != "rules.search" || m.ruleOrigin != nil ||
				m.rules.Search.Value() != "example.invalid" || m.rules.Editing || m.scroll != 0 {
				t.Fatalf("return after source change: focus=%q saved=%q scroll=%d", m.focus, m.pageViews["rules"].focus, m.scroll)
			}
		})
	}
}

func TestRulesProxyReturnValidatesRetainedAndFreshRows(t *testing.T) {
	for _, when := range []string{"retained", "fresh", "source", "moved", "same"} {
		t.Run(when, func(t *testing.T) {
			m, _ := openFilteredRuleLink(t, 80, i18n.English)
			before := m.rules.Snapshot
			changed := before
			changed.Rules = slices.Clone(before.Rules)
			changed.Rules[23].Proxy = "new target"
			switch when {
			case "retained":
				m.rules.Snapshot = changed
			case "source":
				m.snapshot.Service.PID++
			}
			m, _ = update(m, special(tea.KeyBackspace))
			if when == "fresh" || when == "moved" || when == "same" {
				if m.focus != "rule.23" || !m.rules.Pending {
					t.Fatalf("missing initial selection/read: %s", m.focus)
				}
				if when == "moved" {
					m, _ = update(m, special(tea.KeyDown))
				}
				if when == "same" {
					changed = before
					changed.Rules = slices.Clone(before.Rules)
					changed.Rules[23].Size++
				}
				m, _ = update(m, rules.ReadResult{Generation: m.rules.Generation, Snapshot: changed})
			}
			notice := slices.ContainsFunc(m.notification.Items, func(n notice.Item) bool { return n.Message == m.tr("rules.return_changed", 24) })
			if when == "moved" || when == "same" {
				want := "rule.23"
				if when == "moved" {
					want = "rule.24"
				}
				if m.focus != want || notice {
					t.Fatalf("took focus from surviving selection: %s, notice=%v", m.focus, notice)
				}
				return
			}
			if m.page != "rules" || m.focus != "rules.search" || m.rules.Editing || m.rules.Search.Value() != "example.invalid" || m.rules.Expanded != "" || m.scroll != 0 || !notice {
				t.Fatalf("stale link rebound to %s, query=%q scroll=%d notice=%v\n%s", m.focus, m.rules.Search.Value(), m.scroll, notice, ansi.Strip(m.screen))
			}
		})
	}
}
