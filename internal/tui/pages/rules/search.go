package rules

import (
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/internal/configsearch"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type ruleSearch struct {
	query string
	widget.MatchOptions
}

// Only accepted data and the matching options change the ordered list. Each
// result is read-only so copies of Model can safely share it.
type List struct {
	first       *controller.Rule
	count       int
	ready       bool
	search      ruleSearch
	Rows        []controller.Rule
	Positions   map[string]int
	NumberWidth int
	MatchErr    error
}

func (m *Model) ready(idle bool) bool {
	return m.Received && m.Snapshot.State == "ready" && !idle
}

func (m *Model) List(idle bool) *List {
	source := m.Snapshot.Rules
	var first *controller.Rule
	if len(source) > 0 {
		first = &source[0]
	}
	search := ruleSearch{strings.TrimSpace(m.Search.Value()), m.MatchOptions}
	ready := m.ready(idle)
	if list := m.list; list != nil && list.first == first && list.count == len(source) && list.ready == ready && list.search == search {
		return list
	}

	list := &List{first: first, count: len(source), ready: ready, search: search, NumberWidth: 1}
	match, err := search.Matcher(search.query)
	list.MatchErr = err
	if ready && err == nil {
		if search.query == "" {
			list.Rows = source
		}
		for _, rule := range source {
			list.NumberWidth = max(list.NumberWidth, len(strconv.Itoa(rule.Index+1)))
			row := configsearch.Row{Kind: rule.Type, Value: rule.Payload, Target: rule.Proxy, Index: rule.Index}
			if search.query != "" && row.Matches(match) {
				list.Rows = append(list.Rows, rule)
			}
		}
		list.Positions = make(map[string]int, len(list.Rows))
		for index, rule := range list.Rows {
			list.Positions[ID(rule)] = index
		}
	}
	m.compact = compactRuleRows{}
	m.list = list
	return list
}

func ID(rule controller.Rule) string {
	return "rule." + strconv.Itoa(rule.Index)
}

func (list *List) Position(identity string) (int, bool) {
	if identity == "" {
		return 0, false
	}
	index, _, _ := strings.Cut(identity, "\x00")
	position, found := list.Positions["rule."+index]
	if !found || Identity(list.Rows[position]) != identity {
		return 0, false
	}
	return position, true
}
