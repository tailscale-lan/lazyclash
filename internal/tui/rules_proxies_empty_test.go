package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestRulesEmptyStateDistinguishesSourceAndSearch(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, size := range [][2]int{{80, 24}, {60, 18}} {
			for _, state := range []string{"empty", "no matches", "uninstalled", "stopped", "failed", "read failure while stopped", "invalid search"} {
				t.Run(fmt.Sprintf("%s/%v/%s", language, size, state), func(t *testing.T) {
					m := rulesModel(t, &fakeBackend{})
					m.locale = i18n.New(language)
					m.width, m.height = size[0], size[1]
					want, action := "rules.empty", ""
					switch state {
					case "empty":
						m.rules.Snapshot.Rules = nil
						m.rules.Search.SetValue("unmatched query")
					case "no matches":
						m.rules.Search.SetValue("unmatched query")
						want = "rules.no_matches"
					case "uninstalled", "stopped":
						want, action = "runtime.status.not_installed", "card.install"
						if state == "stopped" {
							want, action = "runtime.status.stopped", "core.start"
						}
						m.snapshot.Installed = state == "stopped"
						m.snapshot.Service.Active, m.snapshot.Service.State = false, "inactive"
						m.rules.Snapshot = app.RuleSnapshot{State: state}
						m.rules.Search.SetValue("unmatched query")
					case "failed", "read failure while stopped":
						if state == "read failure while stopped" {
							m.snapshot.Service.Active, m.snapshot.Service.State = false, "inactive"
						}
						m.rules.Snapshot = app.RuleSnapshot{State: "unavailable"}
						m.rules.Err = errors.New("rule read diagnostic")
						m.rules.Search.SetValue("unmatched query")
						want, action = "empty.rules.failed", "rules.retry"
					case "invalid search":
						m.rules.Search.SetValue("[")
						m.rules.Regex = true
						want, action = "rules.invalid_regex", "rules.empty.clear"
					}
					g := dashboardGeometry(m.dashboardOptions())
					body := m.rulesView().Window(g.Width, 0, -1)
					plain := ansi.Strip(strings.Join(body.Lines, "\n"))
					if !strings.Contains(plain, m.tr(want)) {
						t.Fatalf("wrong empty-state category: %s", plain)
					}
					if action != "" && !hasAction(body.Targets, action) {
						t.Fatalf("missing recovery action %s: %+v", action, body.Targets)
					}
					if action == "" && len(body.Targets) != 0 {
						t.Fatalf("unexpected empty-list action: %+v", body.Targets)
					}
					assertRulesProxyEmptyCentered(t, body.Lines, body.Targets, g.Width, g.Height)
					m.layout()
					if action == "rules.retry" {
						retry := findTarget(t, m, action)
						if row := ansi.Strip(strings.Split(m.screen, "\n")[retry.Y]); !strings.Contains(row, m.tr(want)) {
							t.Fatalf("rule retry is on a separate row at %v: %q", size, row)
						}
					}
					assertScreen(t, m, size[0], size[1])
				})
			}
		}
	}
}

func TestProxiesEmptyStateDistinguishesDirectorySearchAndFailure(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, size := range [][2]int{{80, 24}, {60, 18}} {
			for _, state := range []string{"empty", "no profiles", "unselected", "other mode", "no matches", "uninstalled", "stopped", "failed service", "failed", "direct", "empty group"} {
				t.Run(fmt.Sprintf("%s/%v/%s", language, size, state), func(t *testing.T) {
					m, backend := proxiesModel(t, size[0], size[1])
					m.locale = i18n.New(language)
					m.proxies.ActiveGroup, m.proxies.History = "", nil
					m.proxies.Expanded = map[string]bool{}
					m.snapshot.Applied, m.snapshot.Profiles = "", nil
					want := "proxies.no_groups"
					switch state {
					case "empty":
						m.snapshot.Applied = "work"
						m.snapshot.Groups = nil
						m.proxies.Search.SetValue("unmatched query")
					case "no profiles", "unselected":
						m.snapshot.Profiles = []string{"default"}
						m.snapshot.Groups = []controller.Group{{Name: "GLOBAL", Type: "Selector"}}
						want = "proxies.no_profiles"
						if state == "unselected" {
							m.snapshot.Profiles = append(m.snapshot.Profiles, "work")
							want = "dashboard.profile.unselected"
						}
					case "other mode":
						m.snapshot.Groups = []controller.Group{{Name: "PROXY", Type: "Selector"}}
						m.snapshot.Mode.Actual, m.snapshot.Mode.Desired = "global", "global"
						want = "proxies.no_groups_for_mode"
					case "no matches":
						m.proxies.Search.SetValue("unmatched query")
						want = "proxies.search_no_match"
					case "uninstalled", "stopped":
						m.snapshot.Installed = state == "stopped"
						m.snapshot.Service.Active, m.snapshot.Service.State = false, "inactive"
						m.proxies.Search.SetValue("unmatched query")
						want = "proxies.core_idle"
					case "failed service":
						m.snapshot.Service.Active, m.snapshot.Service.State = false, "failed"
						want = "runtime.status.failed"
					case "failed":
						m.snapshot.APIError = "proxy read diagnostic"
						m.proxies.Search.SetValue("unmatched query")
						want = "empty.proxies.failed"
					case "direct":
						m.snapshot.Mode.Actual, m.snapshot.Mode.Desired = "direct", "direct"
						want = "proxies.direct.description"
					case "empty group":
						m.snapshot.Groups = []controller.Group{{Name: "Empty", Type: "Selector"}}
						m.proxies.ActiveGroup = "Empty"
						want = "proxies.empty_group"
					}
					g := dashboardGeometry(m.dashboardOptions())
					body, hits := bodyText(m.proxyBlock(g.Width))
					plain := ansi.Strip(body)
					if !strings.Contains(plain, m.tr(want)) {
						t.Fatalf("wrong empty-state category: %s", plain)
					}
					if state == "no matches" && (strings.TrimSpace(plain) != m.tr(want) || len(hits) != 0) {
						t.Fatalf("no-match directory should only show its message: body=%q targets=%+v", plain, hits)
					}
					wantLink := state == "no profiles" || state == "unselected"
					if hasAction(hits, "proxies.profiles") != wantLink {
						t.Fatalf("unexpected subscription link for %s: %+v", state, hits)
					}
					if hasAction(hits, "card.install") != (state == "uninstalled") || hasAction(hits, "core.start") != (state == "stopped" || state == "failed service") {
						t.Fatalf("wrong core action in proxy directory: %+v", hits)
					}
					if state != "empty group" {
						assertRulesProxyEmptyCentered(t, strings.Split(body, "\n"), hits, g.Width, g.Height)
					}
					if state == "no matches" && m.proxies.Search.Value() != "unmatched query" {
						t.Fatal("counting the unfiltered directory mutated the live search")
					}
					if backend.selections != 0 {
						t.Fatal("rendering an empty state selected a proxy")
					}
					m.layout()
					assertScreen(t, m, size[0], size[1])
				})
			}
		}
	}
}

func TestProxyEmptyProfileLinkOpensRelevantControl(t *testing.T) {
	for _, tc := range []struct {
		input, profile, focus string
	}{
		{"keyboard", "", "profiles.url"},
		{"mouse", "work", "profile.0"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			m, backend := proxiesModel(t, 40, 16)
			m.snapshot.Groups, m.snapshot.Applied = nil, ""
			m.snapshot.Profiles = nil
			if tc.profile != "" {
				m.snapshot.Profiles = []string{tc.profile}
			}
			setProxyTestGroup(&m, "")
			m.focus = "content"
			m.layout()
			hit := findTarget(t, m, "proxies.profiles")
			if tc.input == "mouse" {
				m, _ = update(m, tea.MouseClickMsg{X: hit.X + hit.W/2, Y: hit.Y, Button: tea.MouseLeft})
			} else {
				for range len(m.focusTargets()) {
					m, _ = update(m, special(tea.KeyTab))
					if m.focus == hit.ID {
						break
					}
				}
				if m.focus != hit.ID || m.contextHelp() != m.controlActionHelp(m.tr("proxies.open_profiles")) {
					t.Fatalf("keyboard subscription link unavailable: %s %s", m.focus, m.contextHelp())
				}
				m, _ = update(m, special(tea.KeyEnter))
			}
			if m.page != "profiles" || m.focus != tc.focus || backend.selections != 0 {
				t.Fatalf("subscription link opened %s at %s", m.page, m.focus)
			}
		})
	}
}

func TestProxyReadFailureRetryRecoversTheDirectory(t *testing.T) {
	for _, input := range []string{"keyboard", "mouse"} {
		t.Run(input, func(t *testing.T) {
			m, backend := proxiesModel(t, 40, 16)
			m.locale = i18n.New(i18n.Chinese)
			m.snapshot.APIError = "fixture proxy read failure"
			m.focus = "content"
			m.layout()
			hit := findTarget(t, m, "proxies.retry")
			row := ansi.Strip(strings.Split(m.screen, "\n")[hit.Y])
			if !strings.Contains(row, m.tr("empty.proxies.failed")) || !strings.Contains(row, m.tr("empty.retry")) {
				t.Fatalf("expected the error and its retry on the same row: %q", row)
			}
			var cmd tea.Cmd
			if input == "mouse" {
				m, cmd = update(m, tea.MouseClickMsg{X: hit.X + hit.W/2, Y: hit.Y, Button: tea.MouseLeft})
			} else {
				for range len(m.focusTargets()) {
					m, _ = update(m, special(tea.KeyTab))
					if m.focus == "proxies.retry" {
						break
					}
				}
				assertFocus(t, m, "proxies.retry")
				m, cmd = update(m, special(tea.KeyEnter))
			}
			if !m.busy || hasAction(m.targets, "proxies.retry") {
				t.Fatal("retry remained available while reading")
			}
			m, _ = update(m, actionCmd(t, cmd)())
			if m.page != "proxies" || !m.proxyFrame().Ready() || !hasAction(m.targets, "group.0") || backend.selections != 0 {
				t.Fatal("retry did not restore the proxy directory in place")
			}
		})
	}
}

func TestIdleRulesListImmediatelyDropsRowsFromThePreviousProcess(t *testing.T) {
	for _, installed := range []bool{false, true} {
		m := rulesModel(t, &fakeBackend{})
		m.rules.Search.SetValue("one.example.invalid")
		if len(m.rules.List(m.coreListIdle()).Rows) != 1 {
			t.Fatal("expected a cached, filtered row before the core stopped")
		}
		m.snapshot.Installed = installed
		m.snapshot.Service.Active, m.snapshot.Service.State = false, "inactive"
		m.layout()
		if m.rulesView().CountLabel() != "" || len(m.rules.List(m.coreListIdle()).Rows) != 0 || hasAction(m.targets, "rule.0") {
			t.Fatal("stopped core exposed a previous process's rule count or row")
		}
		if _, ok := m.selectRule("rule.0"); ok || m.rulesView().EmptyState().Detail != m.tr("rules.core_idle") {
			t.Fatal("stopped core retained the old rule as a keyboard target")
		}
	}
}

func TestRulesInvalidSearchRecoveryKeepsPage(t *testing.T) {
	m := rulesModel(t, &fakeBackend{})
	m.rules.Search.SetValue("[")
	m.rules.Regex = true
	m.focus, m.scroll = "rules.empty.clear", 1000
	m.layout()
	assertSearchTabStop(t, m, "rules.empty.clear")
	if m.contextHelp() != m.tr("empty.rules.clear_hint") {
		t.Fatal("rule empty-state recovery did not advertise its Enter action")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.page != "rules" || m.scroll != 0 || m.rules.Search.Value() != "" || len(m.rules.List(m.coreListIdle()).Rows) != len(sampleRules()) || !m.rules.Editing {
		t.Fatal("rule empty-state recovery did not restore the rule search")
	}
}

func TestProxiesNoMatchesUsesInlineClearInNarrowDirectoryAndGroup(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, view := range []string{"directory", "group"} {
			t.Run(language+"/"+view, func(t *testing.T) {
				m, backend := proxiesModel(t, 40, 16)
				m.locale = i18n.New(language)
				message := m.tr("proxies.search_no_match")
				if view == "group" {
					message = m.tr("proxies.search_no_members_match")
				} else {
					setProxyTestGroup(&m, "")
				}
				m, _ = update(m, key("/"), paste("unmatched query"))
				g := dashboardGeometry(m.dashboardOptions())
				body, hits := bodyText(m.proxyBlock(g.Width))
				if hasAction(hits, "proxies.empty.clear") {
					t.Fatalf("no-match %s presented a second clear action: %+v", view, hits)
				}
				firstBodyRow := 0
				for _, hit := range hits {
					if hit.ID == "proxies.directory" || hit.ID == "group.0" {
						firstBodyRow = max(firstBodyRow, hit.Y+hit.H)
					}
				}
				lines := strings.Split(body, "\n")[firstBodyRow:]
				if got := strings.TrimSpace(ansi.Strip(strings.Join(lines, "\n"))); got != message {
					t.Fatalf("no-match %s should only show its message in the viewport: %q", view, got)
				}
				assertRulesProxyEmptyCentered(t, lines, nil, g.Width, g.Height-firstBodyRow)
				m.scroll = 1000
				m.layout()
				assertSearchTabStop(t, m, "proxies.clear")
				m, _ = update(m, special(tea.KeyTab))
				if m.focus != "proxies.clear" || m.proxies.Editing {
					t.Fatalf("Tab from search should focus inline clear: focus=%q editing=%t", m.focus, m.proxies.Editing)
				}
				group := m.proxies.ActiveGroup
				m, _ = update(m, special(tea.KeyEnter))
				if m.page != "proxies" || m.proxies.ActiveGroup != group || m.scroll != 0 || m.proxies.Search.Value() != "" || m.focus != "proxies.search" || !m.proxies.Editing || backend.selections != 0 {
					t.Fatal("inline clear did not restore the editable search in place")
				}
				result := "group.0"
				if view == "group" {
					result = "node.0.0"
				}
				if strings.Contains(ansi.Strip(m.screen), message) || !hasAction(m.contentTargets(), result) {
					t.Fatal("inline clear did not restore results")
				}
			})
		}
	}
}

func assertSearchTabStop(t *testing.T, m Model, id string) {
	t.Helper()
	count := 0
	for _, target := range m.focusTargets() {
		if target.ID == id {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("search action %s has %d Tab stops", id, count)
	}
	if !hasAction(m.targets, id) || m.scroll != 0 {
		t.Fatalf("search action %s is hidden by stale scrolling", id)
	}
}

func assertRulesProxyEmptyCentered(t *testing.T, lines []string, hits []layout.Region, width, height int) {
	t.Helper()
	first, last := -1, -1
	for y, line := range lines {
		plain := ansi.Strip(line)
		if strings.TrimSpace(plain) == "" {
			continue
		}
		if first < 0 {
			first = y
		}
		last = y
		left := len(plain) - len(strings.TrimLeft(plain, " "))
		occupied := ansi.StringWidth(strings.TrimSpace(plain))
		for _, hit := range hits {
			if hit.Y == y {
				// Buttons reserve their focus gutter even when it is blank.
				left = min(left, hit.X)
				occupied = max(ansi.StringWidth(strings.TrimRight(plain, " ")), hit.X+hit.W) - left
				break
			}
		}
		right := width - left - occupied
		if left-right < -1 || left-right > 1 {
			t.Fatalf("empty row is not horizontally centered: %q", plain)
		}
	}
	if first < 0 || len(lines) != height || first-(height-last-1) < -1 || first-(height-last-1) > 1 {
		t.Fatalf("empty state is not vertically centered in %d rows: first=%d last=%d actual=%d", height, first, last, len(lines))
	}
}
