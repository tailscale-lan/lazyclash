package connections

import (
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

type Source struct {
	Live       *controller.ConnectionSnapshot
	Archive    Rows
	Closed     bool
	Rates      Rates
	ObservedAt time.Time
}

func RowKey(c controller.Connection, closed bool) string {
	if closed {
		return "closed." + c.ID + "." + c.Start.UTC().Format(time.RFC3339Nano)
	}
	return c.ID
}

func (s Source) Time(c controller.Connection) time.Time {
	if s.Closed {
		if entry, ok := s.Archive.Find(c); ok {
			return entry.ClosedAt
		}
	}
	return s.ObservedAt
}

func (s Source) Rate(c controller.Connection) Rate {
	if s.Closed {
		return Rate{Upload: -1, Download: -1}
	}
	return s.Rates.For(c.ID)
}

// Matches is a sorted view of one frame's live or frozen sample. Keep
// references private and return values when opening a detail or acting on it.
type Matches []connectionSortRow

func (rows Matches) At(index int) controller.Connection {
	return *rows[index].connection
}

// Index first checks the previous position. Sorting, filtering or a new
// sample can move a row without changing its identity.
func (rows Matches) Index(key string, hint int, closed bool) int {
	if key == "" {
		return -1
	}
	if hint >= 0 && hint < len(rows) && RowKey(rows.At(hint), closed) == key {
		return hint
	}
	for i := range rows {
		if RowKey(rows.At(i), closed) == key {
			return i
		}
	}
	return -1
}

func (s Source) Filter(filter Filter, order Sort, reversed bool) (Matches, error) {
	match, err := filter.Matcher()
	if err != nil {
		return nil, err
	}
	now := s.ObservedAt
	rates := s.Rates
	total := len(s.Archive)
	if !s.Closed && s.Live != nil {
		total = len(s.Live.Connections)
	}
	var rows Matches
	add := func(c *controller.Connection, closedAt time.Time) {
		if match(*c) {
			if rows == nil {
				rows = make(Matches, 0, total)
			}
			rows = append(rows, order.row(c, now, closedAt, rates))
		}
	}
	if s.Closed {
		// A live rate for a reused ID does not belong to a historical row.
		rates = Rates{}
		entries := s.Archive
		for i := range entries {
			add(&entries[i].Connection, entries[i].ClosedAt)
		}
	} else if snapshot := s.Live; snapshot != nil {
		for i := range snapshot.Connections {
			add(&snapshot.Connections[i], time.Time{})
		}
	}
	order.sortRows(rows, reversed)
	return rows, nil
}
