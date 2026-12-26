package overrides

import (
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/configsearch"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// matches maps visible positions to draft rows. An unfiltered list is the
// identity mapping, so a single keypress never allocates every row index.
type matches struct {
	total, count int
	rows         []int
	err          error
}

func (r matches) at(pos int) int {
	if r.rows == nil {
		return pos
	}
	return r.rows[pos]
}

func (r matches) index(row int) int {
	if row < 0 || row >= r.total || r.count == 0 {
		return -1
	}
	if r.rows == nil {
		return row
	}
	pos, ok := slices.BinarySearch(r.rows, row)
	if !ok {
		return -1
	}
	return pos
}

func (w *Workspace) RowCount() int {
	if w.Page.Name == "rules" {
		return len(w.Rules())
	}
	return len(w.Outbounds())
}

func (w *Workspace) matches() matches {
	r := matches{total: w.RowCount()}
	query := strings.TrimSpace(w.Editor.filter.Value())
	if query == "" {
		r.count = r.total
		return r
	}
	match, err := w.Editor.ruleSearch.Matcher(query)
	if err != nil {
		r.err = err
		return r
	}
	rules, outbounds := w.Rules(), w.Outbounds()
	for i := range r.total {
		row := configsearch.Row{Index: i}
		if w.Page.Name == "rules" {
			row.Kind, row.Value, row.Target = mihomo.RuleFields(layout.Clean(rules[i].Text))
		} else {
			node := outbounds[i]
			kind, _ := node.Fields["type"].(string)
			row.Kind, row.Value = layout.Clean(kind), layout.Clean(node.Name)
		}
		if row.Matches(match) {
			r.rows = append(r.rows, i)
		}
	}
	r.count = len(r.rows)
	return r
}

func (w *Workspace) filterEdited() {
	w.Page.Top = 0
	if rows := w.matches(); rows.count > 0 {
		w.Page.Selected = rows.at(0)
	}
}

func (w *Workspace) FilterAction(id string) string {
	e := &w.Editor
	if id == FilterClearID {
		e.filter.Reset()
		id = FilterID
	} else if !e.ruleSearch.Toggle(FilterID, id) {
		return ""
	}
	w.filterEdited()
	return id
}

func (w *Workspace) MoveSelection(key string, delta int) {
	e := &w.Editor
	if key == "pgup" || key == "pgdown" {
		delta *= 5
	}
	move := func(index, count int) int {
		switch key {
		case "home":
			return 0
		case "end":
			return count - 1
		}
		return min(max(0, index+delta), count-1)
	}
	if w.Page.Focus == MemberRowsID {
		if count := len(w.Candidates()); count > 0 {
			e.memberIndex = move(e.memberIndex, count)
		}
	} else if rows := w.matches(); rows.count > 0 {
		w.Page.Selected = rows.at(move(rows.index(w.Page.Selected), rows.count))
	}
	e.FollowFocus = true
}
