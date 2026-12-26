package tui

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
)

func TestProxiesRootEnterTogglesAndOOnlyOpens(t *testing.T) {
	for _, width := range []int{80, 160} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, backend := proxiesModel(t, width, 13)
			for row := range 12 {
				m.snapshot.Groups = append(m.snapshot.Groups, controller.Group{
					Name: fmt.Sprintf("Extra group %02d", row), Type: "Selector", Now: "HK 01", All: []string{"HK 01"},
				})
			}
			setProxyTestGroup(&m, "")
			m.layout()
			m, _ = update(m, special(tea.KeyEnd))
			_, group, _, ok := m.proxyFrame().AtFocus()
			if !ok || len(group.All) == 0 || m.scroll == 0 {
				t.Fatalf("fixture did not reach a nonempty, scrolled directory heading: focus=%s group=%s scroll=%d", m.focus, group.Name, m.scroll)
			}
			heading, scroll := m.focus, m.scroll
			m, cmd := update(m, special(tea.KeyRight))
			if cmd != nil || m.focus != heading || m.scroll != scroll || m.proxyFrame().ExpandedGroup(group.Name) {
				t.Fatal("Right on a root heading changed its disclosure")
			}
			m, cmd = update(m, special(tea.KeyEnter))
			if cmd != nil || !m.proxyFrame().ExpandedGroup(group.Name) || len(m.proxies.History) != 0 {
				t.Fatal("Enter did not open the root group")
			}
			if m.proxyFrame().Narrow() {
				m, _ = update(m, special(tea.KeyHome))
			}
			if m.focus != heading {
				t.Fatalf("could not reach the expanded heading: focus=%s want=%s", m.focus, heading)
			}
			opened := m.proxyFrame().Location()
			m, cmd = update(m, key("o"))
			if cmd != nil || !reflect.DeepEqual(m.proxyFrame().Location(), opened) {
				t.Fatal("o on an open root heading changed its disclosure or position")
			}
			m, cmd = update(m, special(tea.KeyEnter))
			if cmd != nil || m.proxyFrame().ExpandedGroup(group.Name) || m.focus != heading {
				t.Fatal("Enter did not close the root group and focus its heading")
			}
			scroll = m.scroll
			m, cmd = update(m, key("o"))
			if cmd != nil || !m.proxyFrame().ExpandedGroup(group.Name) || len(m.proxies.History) != 0 {
				t.Fatal("o did not open the root group")
			}
			m, cmd = update(m, special(tea.KeyEscape))
			if cmd != nil || m.proxyFrame().ExpandedGroup(group.Name) || m.focus != heading || m.scroll != scroll || backend.selections != 0 {
				t.Fatalf("Escape did not restore the opening heading and scroll: focus=%s scroll=%d want=%s/%d selections=%d", m.focus, m.scroll, heading, scroll, backend.selections)
			}
			m, _ = update(m, special(tea.KeyLeft))
			if m.focus != heading || m.scroll != scroll {
				t.Fatal("Left moved focus out of the group list")
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.focus != "nav.proxies" && m.focus != "menu" {
				t.Fatalf("Escape from the collapsed directory did not return to navigation: %s", m.focus)
			}
		})
	}
}

func TestProxiesEnterSelectsTheFocusedMemberAndOBrowsesTheReference(t *testing.T) {
	for _, width := range []int{80, 160} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, backend := proxiesModel(t, width, 32)
			const parent, child = 2, 5 // ChatGPT and Japan
			backend.snapshot.Groups[parent].Now = "PROXY"
			m.snapshot.Groups[parent].Now = "PROXY"
			setProxyTestGroup(&m, "ChatGPT")
			m.focus = "node.2.1"
			m.rememberPageView()
			m.revealContentFocus()
			m.layout()
			m, cmd := update(m, special(tea.KeyEnter))
			if cmd == nil || !m.busy || m.proxies.PendingGroup != "ChatGPT" || m.proxies.PendingNode != "Japan" ||
				m.snapshot.Groups[parent].Now != "PROXY" || len(m.proxies.History) != 0 {
				t.Fatal("Enter on the reference did not submit the parent group's selection")
			}
			m, _ = update(m, actionCmd(t, cmd)())
			if m.snapshot.Groups[parent].Now != "Japan" || m.snapshot.Groups[child].Now != "JP 01" || backend.selections != 1 {
				t.Fatal("confirmation did not update exactly the parent Selector")
			}
			m, cmd = update(m, key("o"))
			if cmd != nil || m.busy || !reflect.DeepEqual(m.proxyFrame().VisibleGroups(), []int{child}) ||
				m.focus != "node.5.0" || backend.selections != 1 {
				t.Fatalf("o did not open only the referenced group at its current member: focus=%s groups=%v", m.focus, m.proxyFrame().VisibleGroups())
			}
			m, _ = update(m, special(tea.KeyHome))
			m, cmd = update(m, special(tea.KeyEnter))
			if m.proxyFrame().Narrow() {
				if m.focus != "node.2.1" || m.proxies.ActiveGroup != "ChatGPT" || len(m.proxies.History) != 0 || backend.selections != 1 {
					t.Fatal("Enter on the back heading did not return to the original reference")
				}
				m, _ = update(m, key("o"))
			} else if cmd != nil || m.focus != "group.5" || !reflect.DeepEqual(m.proxyFrame().VisibleGroups(), []int{child}) {
				t.Fatal("Enter on the nested wide heading changed the nested view")
			}
			m.focus = "node.5.1"
			m.rememberPageView()
			m, cmd = update(m, key("o"))
			if cmd != nil || m.focus != "node.5.1" || len(m.proxies.History) != 1 || backend.selections != 1 {
				t.Fatal("o on a leaf was treated as selection or navigation")
			}
			m, cmd = update(m, special(tea.KeyEnter))
			if cmd == nil || m.proxies.PendingGroup != "Japan" || m.proxies.PendingNode != "JP 02" || m.snapshot.Groups[child].Now != "JP 01" {
				t.Fatal("Enter did not submit the nested Selector member without optimistic selection")
			}
			m, _ = update(m, actionCmd(t, cmd)())
			if m.snapshot.Groups[parent].Now != "Japan" || m.snapshot.Groups[child].Now != "JP 02" || backend.selections != 2 {
				t.Fatal("confirmation did not update exactly the nested Selector")
			}
			m, cmd = update(m, special(tea.KeyEscape))
			if cmd != nil || m.focus != "node.2.1" || len(m.proxies.History) != 0 || backend.selections != 2 {
				t.Fatalf("Escape did not return to the source reference: focus=%s history=%d", m.focus, len(m.proxies.History))
			}
		})
	}
}

func TestProxiesAutomaticReferencesBrowseWithoutSelectingAndRestoreScroll(t *testing.T) {
	for _, width := range []int{80, 160} {
		for _, policy := range []string{"URLTest", "Fallback", "LoadBalance", "Relay"} {
			t.Run(fmt.Sprintf("%d/%s", width, policy), func(t *testing.T) {
				m, backend := proxiesModel(t, width, 15)
				for _, i := range []int{0, 1} {
					group := &m.snapshot.Groups[i]
					group.All = nil
					for n := range 24 {
						group.All = append(group.All, fmt.Sprintf("leaf %02d", n))
					}
					group.Now = group.All[0]
				}
				m.snapshot.Groups[0].All = append(m.snapshot.Groups[0].All, "AUTO")
				m.snapshot.Groups[1].All = append(m.snapshot.Groups[1].All, "Japan")
				m.snapshot.Groups[1].Type = policy
				m.focus = "node.0.24"
				m.rememberPageView()
				m.revealContentFocus()
				m.layout()
				parent := m.proxyFrame().Location()
				m, cmd := update(m, key("o"))
				if cmd != nil || !reflect.DeepEqual(m.proxyFrame().VisibleGroups(), []int{1}) || parent.Scroll == 0 {
					t.Fatalf("fixture did not enter from a scrolled parent: scroll=%d groups=%v", parent.Scroll, m.proxyFrame().VisibleGroups())
				}
				m, _ = update(m, special(tea.KeyEnd))
				middle := m.proxyFrame().Location()
				if middle.Focus != "node.1.24" || middle.Scroll == 0 {
					t.Fatalf("fixture did not reach the scrolled nested reference: focus=%s scroll=%d", middle.Focus, middle.Scroll)
				}
				m, cmd = update(m, special(tea.KeyEnter))
				if cmd != nil || m.busy || !reflect.DeepEqual(m.proxyFrame().Location(), middle) || len(m.proxies.History) != 1 {
					t.Fatal("Enter on an automatic group's reference changed selection or entered the reference")
				}
				m, cmd = update(m, key("o"))
				if cmd != nil || !reflect.DeepEqual(m.proxyFrame().VisibleGroups(), []int{5}) || len(m.proxies.History) != 2 {
					t.Fatalf("o did not browse only the second reference: groups=%v history=%d", m.proxyFrame().VisibleGroups(), len(m.proxies.History))
				}
				for _, want := range []proxies.Location{middle, parent} {
					m, cmd = update(m, special(tea.KeyEscape))
					if cmd != nil || !reflect.DeepEqual(m.proxyFrame().Location(), want) || backend.selections != 0 {
						t.Fatalf("Escape did not restore focus and exact scroll without selecting: got=%+v want=%+v", m.proxyFrame().Location(), want)
					}
				}
			})
		}
	}
}

func TestProxiesEscapeRevealsFocusAfterLayoutChanges(t *testing.T) {
	longParent := func(t *testing.T) Model {
		t.Helper()
		m, _ := proxiesModel(t, 160, 15)
		parent := &m.snapshot.Groups[0]
		parent.All = nil
		for i := range 60 {
			parent.All = append(parent.All, fmt.Sprintf("leaf %02d", i))
		}
		parent.Now = parent.All[0]
		parent.All = append(parent.All, "AUTO")
		return m
	}

	t.Run("nested return after resize", func(t *testing.T) {
		m := longParent(t)
		const reference = "node.0.60"
		m.focus = reference
		m.rememberPageView()
		m.revealContentFocus()
		m.layout()
		m, _ = update(m, key("o"))
		if m.proxies.ActiveGroup != "AUTO" || len(m.proxies.History) != 1 {
			t.Fatal("fixture did not enter the referenced group")
		}
		m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 15})
		m, _ = update(m, special(tea.KeyEscape))
		if m.focus != reference || !hasAction(m.targets, reference) {
			t.Fatalf("return did not reveal the reference in the narrower grid: focus=%s scroll=%d", m.focus, m.scroll)
		}
	})

	t.Run("root collapse after opening preceding group", func(t *testing.T) {
		m := longParent(t)
		setProxyTestGroup(&m, "")
		m.layout()
		m, _ = update(m, special(tea.KeyDown), key("o"), special(tea.KeyUp), key("o"))
		if !m.proxyFrame().ExpandedGroup("PROXY") || !m.proxyFrame().ExpandedGroup("AUTO") {
			t.Fatal("fixture did not open both root groups")
		}
		const heading = "group.1"
		for i := 0; i < len(m.snapshot.Groups[0].All) && m.focus != heading; i++ {
			m, _ = update(m, special(tea.KeyDown))
		}
		if m.focus != heading || m.scroll == 0 {
			t.Fatalf("fixture did not reach the shifted heading: focus=%s scroll=%d", m.focus, m.scroll)
		}
		m, _ = update(m, special(tea.KeyEscape))
		if m.focus != heading || !hasAction(m.targets, heading) || m.proxyFrame().ExpandedGroup("AUTO") {
			t.Fatalf("closing the group did not leave its heading visible: focus=%s scroll=%d", m.focus, m.scroll)
		}
	})
}

func TestProxiesEscapeRestoresSearchResultBeforeEndingSearch(t *testing.T) {
	m, backend := proxiesModel(t, 160, 28)
	directory := m.proxyFrame().Location()
	m, _ = update(m, key("/"), paste("AUTO"), special(tea.KeyEnter))
	result := m.proxyFrame().Location()
	if result.Focus != "node.0.0" || m.proxies.SearchReturn == nil {
		t.Fatalf("fixture did not focus the matching reference: focus=%s", result.Focus)
	}
	m, _ = update(m, key("o"))
	if !reflect.DeepEqual(m.proxyFrame().VisibleGroups(), []int{1}) || len(m.proxies.History) != 1 || m.proxies.SearchReturn != nil {
		t.Fatal("search result did not open the referenced group")
	}
	child := m.proxyFrame().Location()
	m, _ = update(m, key("/"), paste("HK 02"), special(tea.KeyEnter))
	if m.proxies.Search.Value() != "HK 02" || m.proxies.SearchReturn == nil {
		t.Fatal("the child did not start its own search")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.proxies.SearchReturn != nil || !reflect.DeepEqual(m.proxyFrame().Location(), child) || len(m.proxies.History) != 1 {
		t.Fatalf("closing the child search changed the reference location: location=%+v history=%+v", m.proxyFrame().Location(), m.proxies.History)
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.proxies.Search.Value() != "AUTO" || !reflect.DeepEqual(m.proxyFrame().Location(), result) || len(m.proxies.History) != 0 {
		t.Fatalf("Escape skipped the search result: location=%+v query=%q", m.proxyFrame().Location(), m.proxyFrame().Query())
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.proxies.SearchReturn != nil || !reflect.DeepEqual(m.proxyFrame().Location(), directory) || backend.selections != 0 {
		t.Fatalf("second Escape did not restore the original directory: location=%+v", m.proxyFrame().Location())
	}
}

func TestProxiesSearchKeepsFocusedMemberWhenInventoryReorders(t *testing.T) {
	m, backend := proxiesModel(t, 160, 28)
	m, _ = update(m, key("/"), paste("HK"), special(tea.KeyEnter))
	m.focus = "node.0.1"
	m.layout()

	members := slices.Clone(backend.snapshot.Groups[0].All)
	members[1], members[2] = members[2], members[1]
	backend.snapshot.Groups[0].All = members
	m, _ = update(m, m.snapshotCmd(m.id, t.Context(), false)())
	assertFocus(t, m, "node.0.2")
	_, cmd := update(m, special(tea.KeyEnter))
	if cmd == nil {
		t.Fatal("reordered node could not be selected")
	}
	actionCmd(t, cmd)()
	if backend.snapshot.Groups[0].Now != "HK 01" {
		t.Fatalf("Enter selected a different member after reorder: %s", backend.snapshot.Groups[0].Now)
	}
}

func TestProxiesRemovedNestedGroupReturnsToAnAvailableAncestor(t *testing.T) {
	for _, test := range []struct {
		name            string
		removed         []string
		group, focus    string
		nestedViewDepth int
	}{
		{name: "target removed", removed: []string{"Japan"}, group: "AUTO", focus: "node.1.4", nestedViewDepth: 1},
		{name: "target and parent removed", removed: []string{"Japan", "AUTO"}, group: "PROXY", focus: "node.0.0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			m, backend := proxiesModel(t, 160, 32)
			backend.snapshot.Groups[1].All = append(backend.snapshot.Groups[1].All, "Japan")
			m.snapshot.Groups[1].All = append(m.snapshot.Groups[1].All, "Japan")
			m.focus = "node.0.0"
			m.rememberPageView()
			m, _ = update(m, key("o"))
			m.focus = "node.1.4"
			m.rememberPageView()
			m, _ = update(m, key("o"))
			if m.proxies.ActiveGroup != "Japan" || len(m.proxies.History) != 2 {
				t.Fatal("fixture did not enter the second reference")
			}
			backend.snapshot.Groups = slices.DeleteFunc(backend.snapshot.Groups, func(group controller.Group) bool {
				return slices.Contains(test.removed, group.Name)
			})
			for _, group := range test.removed {
				delete(backend.snapshot.Proxies, group)
			}
			m, _ = update(m, m.snapshotCmd(m.id, t.Context(), false)())
			if m.proxies.ActiveGroup != test.group || m.focus != test.focus || len(m.proxies.History) != test.nestedViewDepth || backend.selections != 0 {
				t.Fatalf("inventory refresh failed to return to the available source: group=%s focus=%s history=%d", m.proxies.ActiveGroup, m.focus, len(m.proxies.History))
			}
		})
	}
}

type proxyUnconfirmedSelectionBackend struct {
	*proxiesPTYBackend
	refreshErr error
}

func (*proxyUnconfirmedSelectionBackend) SelectObserved(context.Context, app.ProxySelection) error {
	return nil
}

func (b *proxyUnconfirmedSelectionBackend) Snapshot(ctx context.Context) (app.Snapshot, error) {
	if b.refreshErr != nil {
		return app.Snapshot{}, b.refreshErr
	}
	return b.proxiesPTYBackend.Snapshot(ctx)
}

func TestProxiesNestedSelectionNeedsBackendConfirmation(t *testing.T) {
	for _, test := range []struct {
		name, now     string
		reject, stale bool
		refreshErr    error
	}{
		{name: "API rejected a stale member", reject: true, stale: true},
		{name: "API accepted without observing the selection"},
		{name: "observed selection is no longer a member", now: "JP 02", stale: true},
		{name: "observation failed after API accepted", refreshErr: errors.New("fixture readback failed")},
	} {
		t.Run(test.name, func(t *testing.T) {
			m, backend := proxiesModel(t, 160, 32)
			setProxyTestGroup(&m, "ChatGPT")
			m.focus = "node.2.1"
			m.rememberPageView()
			m.revealContentFocus()
			m.layout()
			m, _ = update(m, key("o"))
			if m.focus != "node.5.0" || len(m.proxies.History) != 1 {
				t.Fatal("fixture did not open the nested Selector")
			}
			if test.stale {
				backend.snapshot.Groups[5].All = []string{"JP 01", "DIRECT"}
			}
			if !test.reject {
				m.backend = &proxyUnconfirmedSelectionBackend{proxiesPTYBackend: backend, refreshErr: test.refreshErr}
			}
			if test.now != "" {
				backend.snapshot.Groups[5].Now = test.now
			}
			m.focus = "node.5.1"
			m.rememberPageView()
			m, cmd := update(m, special(tea.KeyEnter))
			if cmd == nil || m.proxies.PendingGroup != "Japan" || m.proxies.PendingNode != "JP 02" || m.snapshot.Groups[5].Now != "JP 01" {
				t.Fatal("fixture did not submit a pending selection through the normal command")
			}
			m, _ = update(m, actionCmd(t, cmd)())
			if m.busy || m.proxies.PendingNode != "" || m.message == m.tr("model.node_selected") ||
				m.failure == "" && !m.notification.warning || backend.selections != 0 {
				t.Fatalf("unconfirmed selection reported success: message=%q failure=%q warning=%t", m.message, m.failure, m.notification.warning)
			}
			if test.refreshErr != nil {
				if len(m.snapshot.Groups) != 0 {
					t.Fatal("unreadable selection still presented proxy inventory as known")
				}
			} else if _, child, ok := m.proxyFrame().Group("Japan"); !ok || child.Now != backend.snapshot.Groups[5].Now || len(m.proxies.History) != 1 {
				t.Fatalf("refresh lost the nested context or synthesized a selection: got=%q want=%q history=%d", child.Now, backend.snapshot.Groups[5].Now, len(m.proxies.History))
			}
		})
	}
}
