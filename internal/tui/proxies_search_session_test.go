package tui

import (
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
)

func proxySearchScrolledReferenceModel(t *testing.T, width int) Model {
	t.Helper()
	m := proxyHoverModel(t, 120)
	m.width, m.height = width, 24
	m.snapshot.Groups[1].All = append([]string(nil), m.snapshot.Groups[0].All[:60]...)
	m.snapshot.Groups[1].Now = m.snapshot.Groups[1].All[52]
	m.focus = "node.0.0"
	moveProxyFrame(&m, func(frame *proxies.Frame) { frame.BrowseReference("AUTO") })
	m.revealContentFocus()
	m.layout()
	if m.scroll <= 0 || len(m.proxies.History) == 0 || m.proxies.ActiveGroup != "AUTO" {
		t.Fatalf("fixture did not enter a scrolled referenced group: scroll=%d active=%s history=%+v", m.scroll, m.proxies.ActiveGroup, m.proxies.History)
	}
	return m
}

func TestProxiesSearchEscapeRestoresOriginalBrowsingSession(t *testing.T) {
	for _, width := range []int{80, 160} {
		for _, entry := range []string{"slash", "click"} {
			for _, exit := range []string{"editor", "results"} {
				t.Run(fmt.Sprintf("%d/%s/%s", width, entry, exit), func(t *testing.T) {
					m := proxySearchScrolledReferenceModel(t, width)
					location := m.proxyFrame().Location()
					activeGroup := m.proxies.ActiveGroup
					history := append([]proxies.Location(nil), m.proxies.History...)
					for i := range history {
						history[i].Expanded = maps.Clone(history[i].Expanded)
					}
					if entry == "click" {
						m, _ = clickTarget(t, m, "proxies.search-hint")
					} else {
						m, _ = update(m, key("/"))
					}
					if !m.proxies.Editing || m.focus != "proxies.search" {
						t.Fatal("explicit search entry did not open its editor")
					}
					m, _ = update(m, paste("节点 059"))
					if m.proxies.ActiveGroup != activeGroup || !reflect.DeepEqual(m.proxies.History, history) ||
						!reflect.DeepEqual(m.proxyFrame().VisibleGroups(), []int{1}) || !hasAction(m.contentTargets(), "node.1.59") {
						t.Fatalf("reference search left its group or omitted the matching member: active=%q groups=%v", m.proxies.ActiveGroup, m.proxyFrame().VisibleGroups())
					}
					if exit == "results" {
						m, _ = update(m, special(tea.KeyEnter))
						if m.proxies.Editing || m.proxyFrame().Query() == "" || m.focus != "node.1.59" {
							t.Fatal("Enter did not leave the filtered search results active")
						}
					}
					m, _ = update(m, special(tea.KeyEscape))
					if m.proxies.Editing || m.proxies.SearchReturn != nil || m.proxyFrame().Query() != "" || hasAction(m.targets, "proxies.search") {
						t.Fatalf("Escape did not end the complete search session: editing=%t query=%q", m.proxies.Editing, m.proxyFrame().Query())
					}
					if !reflect.DeepEqual(m.proxyFrame().Location(), location) || m.proxies.ActiveGroup != activeGroup ||
						!reflect.DeepEqual(m.proxies.History, history) {
						t.Fatalf("Escape changed the original browsing location: got=%+v active=%s history=%+v want=%+v active=%s history=%+v", m.proxyFrame().Location(), m.proxies.ActiveGroup, m.proxies.History, location, activeGroup, history)
					}
				})
			}
		}
	}
}

func TestProxiesSearchEnterFocusesFirstMatchingResult(t *testing.T) {
	for _, test := range []struct {
		name, query, focus string
		width              int
	}{
		{"wide node match", "US 01", "node.0.5", 160},
		{"wide group match", "PROXY", "group.0", 160},
		{"narrow directory", "HK 02", "group.0", 80},
		{"another narrow directory group", "JP 02", "group.5", 80},
	} {
		t.Run(test.name, func(t *testing.T) {
			m, backend := proxiesModel(t, test.width, 24)
			setProxyTestGroup(&m, "")
			m.layout()
			m, _ = update(m, key("/"))
			m, _ = update(m, tea.PasteMsg{Content: test.query})
			m, _ = update(m, special(tea.KeyEnter))
			if m.proxies.Editing || m.focus != test.focus || backend.selections != 0 || m.busy {
				t.Fatalf("Enter did not focus the first matching result without selecting: focus=%s want=%s editing=%t selections=%d", m.focus, test.focus, m.proxies.Editing, backend.selections)
			}
		})
	}
}

func TestProxiesSearchFromNarrowMembersKeepsScopeAcrossResize(t *testing.T) {
	m, backend := proxiesModel(t, 80, 24)
	if m.proxies.ActiveGroup != "PROXY" || m.proxyFrame().ExpandedGroup("Japan") {
		t.Fatal("fixture did not start inside another group's members")
	}
	m, _ = update(m, key("/"))
	if !strings.Contains(ansi.Strip(m.screen), m.tr("proxies.search_group_placeholder")) {
		t.Fatal("group search did not identify its scope in the input")
	}
	for _, query := range []string{"JP 02", "PROXY"} {
		m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
		m, _ = update(m, tea.PasteMsg{Content: query})
		if !strings.Contains(ansi.Strip(m.screen), m.tr("proxies.search_no_members_match")) || hasAction(m.contentTargets(), "group.5") ||
			len(m.proxyFrame().Members(m.snapshot.Groups[0])) != 0 || m.proxies.ActiveGroup != "PROXY" {
			t.Fatalf("group query %q searched outside its members: active=%q visible=%v", query, m.proxies.ActiveGroup, m.proxyFrame().VisibleGroups())
		}
	}
	m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m, _ = update(m, paste("HK 02"))
	for _, size := range []tea.WindowSizeMsg{{Width: 160, Height: 40}, {Width: 40, Height: 16}} {
		m, _ = update(m, size)
		if !m.proxies.Editing || m.proxyFrame().Query() != "hk 02" || m.proxies.ActiveGroup != "PROXY" ||
			!reflect.DeepEqual(m.proxyFrame().VisibleGroups(), []int{0}) || !hasAction(m.contentTargets(), "node.0.2") || hasAction(m.contentTargets(), "node.0.1") {
			t.Fatalf("%dx%d widened group search or lost the matching member: active=%q visible=%v", size.Width, size.Height, m.proxies.ActiveGroup, m.proxyFrame().VisibleGroups())
		}
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.focus != "node.0.2" || m.proxies.Editing || backend.selections != 0 {
		t.Fatalf("Enter should focus the matching member without selecting it: focus=%s editing=%t selections=%d", m.focus, m.proxies.Editing, backend.selections)
	}
}

func TestProxiesGroupSearchRestoresPriorDirectoryQuery(t *testing.T) {
	m, backend := proxiesModel(t, 80, 24)
	setProxyTestGroup(&m, "")
	m.layout()
	root := m.proxyFrame().Location()
	m, _ = update(m, key("/"), paste("HK 01"), special(tea.KeyEnter), special(tea.KeyEnter))
	if m.proxies.ActiveGroup != "PROXY" || m.proxyFrame().Query() != "hk 01" || m.focus != "node.0.1" {
		t.Fatalf("entering the search result lost the directory query: active=%q query=%q focus=%q", m.proxies.ActiveGroup, m.proxyFrame().Query(), m.focus)
	}
	filtered := m.proxyFrame().Location()
	m, _ = update(m, key("/"))
	if !m.proxies.Editing || m.proxyFrame().Query() != "" || m.proxies.ActiveGroup != "PROXY" {
		t.Fatal("opening group search should start a fresh query in the current group")
	}
	m, _ = update(m, paste("US 01"), special(tea.KeyEnter))
	if m.focus != "node.0.5" || hasAction(m.contentTargets(), "node.0.1") {
		t.Fatalf("fresh group query was not applied to the current members: focus=%q", m.focus)
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.proxies.Editing || m.proxyFrame().Query() != "hk 01" || !reflect.DeepEqual(m.proxyFrame().Location(), filtered) ||
		!hasAction(m.contentTargets(), "node.0.1") || hasAction(m.contentTargets(), "node.0.5") {
		t.Fatalf("first Escape did not restore the prior filtered group: query=%q location=%+v", m.proxyFrame().Query(), m.proxyFrame().Location())
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.proxyFrame().SearchVisible() || !reflect.DeepEqual(m.proxyFrame().Location(), root) || backend.selections != 0 {
		t.Fatalf("second Escape did not restore the directory: location=%+v want=%+v", m.proxyFrame().Location(), root)
	}
}

func TestProxiesSearchWhileWideGroupIsExpandedStillSearchesDirectory(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	m, _ = update(m, key("/"))
	if !strings.Contains(ansi.Strip(m.screen), m.tr("proxies.search_placeholder")) {
		t.Fatal("wide directory search did not identify its scope in the input")
	}
	m, _ = update(m, paste("JP 02"))
	if !hasAction(m.contentTargets(), "node.5.1") || hasAction(m.contentTargets(), "group.0") {
		t.Fatalf("wide directory search did not find the match in another group: visible=%v", m.proxyFrame().VisibleGroups())
	}
}

func TestProxiesSearchScopeAndCountsSurviveResize(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, initial := range []int{frame.SidebarMinWidth - 1, frame.SidebarMinWidth} {
			t.Run(fmt.Sprintf("%s/%d", language, initial), func(t *testing.T) {
				m, backend := proxiesModel(t, initial, 24)
				m.locale = i18n.New(language)
				m, _ = update(m, key("/"))
				m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
				local := initial < frame.SidebarMinWidth
				if (m.proxyFrame().MemberGroup() != "") != local {
					t.Fatal("resizing before typing changed the search scope")
				}
				m, _ = update(m, paste("HK"))
				scope := m.tr("proxies.search_all")
				count := m.tr("proxies.search_results", 5, 8)
				groups := []int{0, 1, 4, 6, 9}
				compact := "8"
				if local {
					scope = m.tr("proxies.search_in_group", "PROXY")
					count = m.tr("proxies.members", 2)
					groups, compact = []int{0}, "2"
				}
				for _, width := range []int{40, 160, frame.SidebarMinWidth - 1, frame.SidebarMinWidth} {
					m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 16})
					hit := findTarget(t, m, "proxies.search")
					row := ansi.Strip(strings.Split(m.screen, "\n")[hit.Y])
					want := scope + " · " + count
					if width == 40 {
						want = scope + " · " + compact
					}
					if !strings.Contains(row, want) || !reflect.DeepEqual(m.proxyFrame().VisibleGroups(), groups) || !m.proxies.Editing || m.View().Cursor == nil {
						t.Fatalf("width %d: want %q, groups %v, got %q, groups %v", width, want, groups, row, m.proxyFrame().VisibleGroups())
					}
				}
				m, _ = update(m, special(tea.KeyEnter))
				m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
				if !reflect.DeepEqual(m.proxyFrame().VisibleGroups(), groups) || !strings.Contains(ansi.Strip(m.screen), scope+" · "+count) || backend.selections != 0 {
					t.Fatalf("focused result changed search scope after resize: %q", ansi.Strip(m.screen))
				}
			})
		}
	}
}

func TestProxiesSearchShortcutWorksWhileClosedSidebarOwnsFocus(t *testing.T) {
	m := proxySearchScrolledReferenceModel(t, 160)
	m.returnToNavigation()
	m.layout()
	scroll := m.scroll
	browsingFocus := m.pageViews["proxies"].focus
	if m.focus != "nav.proxies" || m.sidebarOpen || scroll <= 0 {
		t.Fatal("fixture did not retain navigation ownership over a scrolled proxy view")
	}
	m, _ = update(m, key("/"))
	if !m.proxies.Editing || m.focus != "proxies.search" {
		t.Fatal("slash did not open proxy search from the visible sidebar")
	}
	m, _ = update(m, paste("unmatched search"), special(tea.KeyEscape))
	if m.focus != "nav.proxies" || m.scroll != scroll || m.proxies.Editing {
		t.Fatalf("Escape lost sidebar ownership or its original scroll: focus=%s scroll=%d want=%d", m.focus, m.scroll, scroll)
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.focus != browsingFocus {
		t.Fatalf("entering the list after search lost its original focus: got=%s want=%s", m.focus, browsingFocus)
	}
}

func TestProxiesSearchShortcutDoesNotEscapeAnOpenNavigationDrawer(t *testing.T) {
	m, _ := proxiesModel(t, 80, 24)
	m.sidebarOpen, m.focus = true, "menu"
	m.layout()
	m, _ = update(m, key("/"))
	if m.proxies.Editing || !m.sidebarOpen || m.focus != "menu" || hasAction(m.targets, "proxies.search-hint") {
		t.Fatal("slash opened proxy search through the navigation drawer")
	}
}

func TestProxiesSearchClickMatchesPaintedFooterHint(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{20, 32, 40, 80, 160} {
			t.Run(fmt.Sprintf("%s/%d", lang, width), func(t *testing.T) {
				m, _ := proxiesModel(t, width, 24)
				m.locale = i18n.New(lang)
				label := m.tr("navigation.proxies.searchKey")
				navigation := "menu"
				if width >= frame.SidebarMinWidth {
					navigation = "nav.proxies"
				}
				for _, focus := range []string{navigation, "group.0"} {
					m.focus = focus
					m.layout()
					line := strings.Split(m.screen, "\n")[m.height-1]
					painted := strings.Contains(ansi.Strip(line), label)
					if hasAction(m.focusTargets(), "proxies.search-hint") || hasAction(m.targets, "proxies.search-hint") != painted || width >= 80 && !painted {
						t.Fatalf("focus %s: footer search target differs from painted hint or owns Tab: %q", focus, ansi.Strip(line))
					}
					if !painted {
						continue
					}
					hit := findTarget(t, m, "proxies.search-hint")
					if hit.Y != m.height-1 || hit.H != 1 || ansi.Strip(ansi.Cut(line, hit.X, hit.X+hit.W)) != label {
						t.Fatalf("focus %s: click region does not match %q: %+v in %q", focus, label, hit, ansi.Strip(line))
					}
					editing, _ := click(m, hit)
					if !editing.proxies.Editing || editing.focus != "proxies.search" || !hasAction(editing.targets, "proxies.search") || hasAction(editing.targets, hit.ID) {
						t.Fatal("clicking the footer did not replace its shortcut with a focused search")
					}
					editing, _ = update(editing, special(tea.KeyEscape))
					if editing.focus != focus || hasAction(editing.targets, "proxies.search") {
						t.Fatal("Escape did not close search and restore the owner of the footer hint")
					}
				}
			})
		}
	}
}

func TestProxiesSearchShortcutWorksWithHiddenHints(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	hint := findTarget(t, m, "proxies.search-hint")
	m, save := update(m, ctrlT())
	m = finishKeyHintsSave(t, m, save)
	if !m.keyHints.hidden || hasAction(m.targets, hint.ID) {
		t.Fatal("hiding the footer retained its mouse shortcut")
	}
	m, _ = update(m, key("/"))
	if !m.proxies.Editing || !hasAction(m.targets, "proxies.search") {
		t.Fatal("hiding hints disabled the slash shortcut")
	}
	m, _ = update(m, special(tea.KeyTab))
	if m.proxies.Editing || !hasAction(m.targets, "proxies.search") {
		t.Fatal("tabbing away from an empty editor unexpectedly closed the search session")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if !m.keyHints.hidden || hasAction(m.targets, "proxies.search") || hasAction(m.targets, hint.ID) {
		t.Fatal("ending search restored the hidden footer or left an idle field")
	}
}

func TestProxiesSearchFieldStaysPinnedAndFitsWindowHeight(t *testing.T) {
	for _, size := range []struct{ width, height, fieldRows int }{{40, 16, 1}, {80, 24, 1}, {160, 24, 1}, {80, 25, 3}, {160, 40, 3}} {
		t.Run(fmt.Sprintf("%dx%d", size.width, size.height), func(t *testing.T) {
			m := proxySearchScrolledReferenceModel(t, size.width)
			m, _ = update(m, tea.WindowSizeMsg{Width: size.width, Height: size.height})
			m, _ = update(m, key("/"))
			before := findTarget(t, m, "proxies.search")
			if before.H != size.fieldRows || hasAction(m.contentTargets(), before.ID) {
				t.Fatalf("expected a fixed %d-row search field: %+v", size.fieldRows, before)
			}
			if size.fieldRows == 3 {
				lines := strings.Split(m.screen, "\n")
				top := ansi.Strip(ansi.Cut(lines[before.Y], before.X, before.X+before.W))
				bottom := ansi.Strip(ansi.Cut(lines[before.Y+2], before.X, before.X+before.W))
				if top != "╭"+strings.Repeat("─", before.W-2)+"╮" || bottom != "╰"+strings.Repeat("─", before.W-2)+"╯" {
					t.Fatalf("search field lost its full outline: top=%q bottom=%q", top, bottom)
				}
			}
			m, _ = update(m, paste("节点"))
			m.scroll = 10
			m.layout()
			after := findTarget(t, m, "proxies.search")
			if before != after || hasAction(m.contentTargets(), after.ID) {
				t.Fatalf("editing or scrolling moved search: before=%+v after=%+v", before, after)
			}
		})
	}
}

func TestProxiesSearchShortcutRevealsFieldInShortScrollingBody(t *testing.T) {
	m := proxySearchScrolledReferenceModel(t, 40)
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 7})
	m.revealContentFocus()
	m.layout()
	if m.scroll == 0 || hasAction(m.contentTargets(), "proxies.search") {
		t.Fatal("short-window fixture should be browsing scrolled members without a search field")
	}
	location := m.proxyFrame().Location()
	m, _ = update(m, key("/"))
	if !hasAction(m.targets, "proxies.search") || !hasAction(m.contentTargets(), "proxies.search") || m.View().Cursor == nil {
		t.Fatal("slash did not reveal the editable field")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if !reflect.DeepEqual(m.proxyFrame().Location(), location) || hasAction(m.targets, "proxies.search") {
		t.Fatal("Escape did not restore the scrolled member list")
	}
}
