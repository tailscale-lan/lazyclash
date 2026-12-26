package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func TestIncrementalRuleSearchControlsFilterAndKeepOriginalNumbers(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	backend.saved.ProfileOverride = []byte(`rules:
  - DOMAIN,Cased.example.invalid,DIRECT
  - DOMAIN-SUFFIX,uncased.example.invalid,REJECT
  - PROCESS-NAME,Alpha,DIRECT
  - AND,((DOMAIN,compound.example.invalid),(NETWORK,tcp)),REJECT
  - MATCH,DIRECT
`)
	backend.saved.HasProfileOverride, backend.saved.ProfileOverrideEnabled = true, true
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m.loadIncremental(t, backend.snapshot.Applied, "rules")
	check := func(want ...int) {
		t.Helper()
		if got := filteredEditorRows(m); !slices.Equal(got, want) {
			t.Fatalf("search %q matched %v, want %v", m.profileDialogs.customization.Editor.Input(overrides.FilterID).Value(), got, want)
		}
	}
	clickControl := func(id string) {
		t.Helper()
		m, _ = clickTarget(t, m, id)
	}
	replaceQuery := func(query string) {
		t.Helper()
		if m.profileDialogs.customization.Editor.Input(overrides.FilterID).Value() != "" {
			clickControl(overrides.FilterClearID)
		} else {
			clickControl(overrides.FilterID)
		}
		m, _ = update(m, tea.PasteMsg{Content: query})
	}
	check(0, 1, 2, 3, 4)
	replaceQuery("cased")
	check(0, 1) // The default is a case-insensitive substring.
	for _, id := range []string{overrides.FilterClearID, overrides.FilterCaseID} {
		m, _ = update(m, special(tea.KeyTab))
		if got := m.profileDialogs.customization.Page.Focus; got != id {
			t.Fatalf("Tab focused %q, want %q", got, id)
		}
	}
	m, _ = update(m, special(tea.KeyEnter))
	check(1)
	m, _ = update(m, special(tea.KeyTab))
	if got := m.profileDialogs.customization.Page.Focus; got != overrides.FilterWordID {
		t.Fatalf("word matching should follow the case toggle, got %q", got)
	}
	m, _ = update(m, special(tea.KeySpace))
	check() // 'cased' is not a whole word within 'uncased'.
	clickControl(overrides.FilterCaseID)
	check(0)
	clickControl(overrides.FilterWordID)
	check(0, 1)
	clickControl(overrides.FilterRegexID)
	replaceQuery("[")
	check()
	if !strings.Contains(ansi.Strip(m.View().Content), m.tr("rules.invalid_regex")) {
		t.Fatal("bad regex should explain why the results are empty")
	}
	for _, tc := range []struct {
		query string
		want  []int
	}{
		{"^#2$", []int{1}},
		{"^index:0$", []int{0}},
		{"^DOMAIN$", []int{0}},
		{"^Alpha$", []int{2}},
		{"^REJECT$", []int{1, 3}},
		{`^\(\(DOMAIN,compound`, []int{3}},
		{"^DOMAIN,Cased", nil}, // Regex never spills from type to payload.
	} {
		replaceQuery(tc.query)
		check(tc.want...)
	}
	clickControl(overrides.FilterRegexID)
	replaceQuery("domain,cased.example.invalid,direct")
	check() // Literal matching, like regex, does not join independent fields.

	clickControl(overrides.FilterRegexID)
	replaceQuery("^#2$")
	m, _ = update(m, special(tea.KeyEnter))
	if c := &m.profileDialogs.customization; c.Page.Focus != overrides.ListID || c.Page.Selected != 1 {
		t.Fatal("Enter should focus the matched rule without renumbering")
	}
	row := findTarget(t, m, overrides.RowID(1))
	screen := themeViewCells(m)
	if screen.CellAt(row.X+2, row.Y).Content != "2" || hasAction(m.targets, overrides.RowID(0)) {
		t.Fatal("search hid the original row number or rendered nonmatching rows")
	}
	count := findTarget(t, m, overrides.ListID)
	line := strings.Split(ansi.Strip(m.View().Content), "\n")[count.Y]
	if got := layout.Slice(line, count.X, count.X+count.W); got != "› 1 / 5" {
		t.Fatalf("filtered count got %q", got)
	}
}

func TestIncrementalRuleSearchStacksControlsAndCountInNarrowPane(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	m.loadIncremental(t, backend.snapshot.Applied, "rules")
	const width = 24
	block := m.overrideView().List(width, 0, false)
	var field, count layout.Region
	var toggles []layout.Region
	for _, target := range block.Targets {
		switch target.ID {
		case overrides.FilterID:
			field = target
		case overrides.ListID:
			count = target
		case overrides.FilterCaseID, overrides.FilterWordID, overrides.FilterRegexID:
			toggles = append(toggles, target)
		}
	}
	if field.H != 3 || field.W != width || len(toggles) != 3 || count.Y != field.Y+field.H+1 || count.X != 0 {
		t.Fatalf("narrow layout should stack frame, toggles, then count: %+v", block.Targets)
	}
	for i, toggle := range toggles {
		line := layout.Slice(ansi.Strip(block.Lines[toggle.Y]), toggle.X, toggle.X+toggle.W)
		if toggle.Y != field.Y+field.H || toggle.X+toggle.W > width || strings.TrimSpace(line) != []string{"Aa", "ab", ".*"}[i] {
			t.Fatalf("matching control has a missing hit or glyph: %+v %q", toggle, line)
		}
	}
}
