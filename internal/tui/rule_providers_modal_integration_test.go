package tui

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/nelvko/lazyclash/internal/tui/panels/providers"

	"github.com/nelvko/lazyclash/internal/tui/pages/rules"
)

func TestRulesProviderModalOwnsInputAndRestoresUnderlyingList(t *testing.T) {
	m := rulesMouseModel(t, 60, 160, 45)
	_, backend := ruleProvidersModel(t, 35)
	m.backend = backend
	m.rules.Search.SetValue("中文")
	m.rules.CaseSensitive = true
	m.rules.Selected = rules.Identity(m.rules.Snapshot.Rules[40])
	m.rules.Expanded = m.rules.Selected
	m.focus = "rule.40"
	m.revealRule()
	m.layout()
	scroll, selected, expanded := m.scroll, m.rules.Selected, m.rules.Expanded
	backgroundNavigation := findTarget(t, m, "nav.logs")
	view := m.pageViews["rules"]
	command := m.openProviders(providers.Rules)
	if command == nil {
		t.Fatal("opening providers did not request a current observation")
	}
	m.updateProviders(command())
	m.layout()
	if !m.providersOpen || !m.dashboardOptions().Dim || m.scroll != scroll {
		t.Fatal("opening modal moved or failed to dim its underlying list")
	}
	for _, input := range []tea.KeyPressMsg{key("1"), key("2"), key("r"), ctrlT(), key("?"), key("？"), special(tea.KeyLeft)} {
		m, _ = update(m, input)
	}
	m, _ = click(m, backgroundNavigation)
	m, _ = update(m, tea.MouseWheelMsg{X: 0, Y: 0, Button: tea.MouseWheelDown})
	if !m.providersOpen || m.page != "rules" || m.keyHints.generation != 0 || m.sidebarOpen || m.scroll != scroll {
		t.Fatal("modal let navigation, keyboard shortcuts or background wheel events escape")
	}
	if !reflect.DeepEqual(m.pageViews["rules"], view) {
		t.Fatal("modal controls overwrote the remembered rule page focus")
	}
	row := findTarget(t, m, "provider.row."+backend.providers[0].Name)
	m, _ = update(m, tea.MouseWheelMsg{X: row.X + row.W/2, Y: row.Y, Button: tea.MouseWheelDown})
	if hasAction(m.targets, row.ID) || m.scroll != scroll {
		t.Fatal("provider wheel did not scroll independently from the main rules")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.providersOpen || m.focus != "rules.providers" || m.scroll != scroll || m.rules.Selected != selected || m.rules.Expanded != expanded || m.rules.Search.Value() != "中文" || !m.rules.CaseSensitive {
		t.Fatal("closing provider modal lost the underlying rules query, cursor, expansion or scroll")
	}
	if len(m.providers.Controls()) != 0 {
		t.Fatal("closed provider modal retained its controls")
	}
}
