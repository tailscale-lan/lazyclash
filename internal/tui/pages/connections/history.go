// Package connections tracks observations for the terminal connections page.
package connections

import (
	"sort"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

const historyLimit = 500

type Entry struct {
	Connection controller.Connection
	ClosedAt   time.Time
}

// History retains the last live sample and connections observed ending in this
// TUI session. The core does not return closed connections or their final counters.
type History struct {
	active                     map[string]controller.Connection
	closed                     []Entry
	at                         time.Time
	observed                   bool
	installation               string
	pid                        int
	started                    uint64
	version                    string
	generation                 uint64
	hasTotals                  bool
	uploadTotal, downloadTotal int64
}

// Observe derives rates and closures from the same pair of accepted samples.
func (s *History) Observe(snapshot app.RuntimeSnapshot, receivedAt time.Time, installation string) Rates {
	at := snapshot.ObservedAt
	if at.IsZero() {
		at = receivedAt
	}
	// Version and process metadata can arrive separately. Only conflicting
	// known values establish a replacement. A hot reload keeps the process.
	started := snapshot.Service.StartTimestampMonotonic
	identityChanged := (installation != "" && s.installation != "" && installation != s.installation) ||
		(snapshot.Service.PID > 0 && s.pid > 0 && snapshot.Service.PID != s.pid) ||
		(started != 0 && s.started != 0 && started != s.started) ||
		(snapshot.RunningVersion != "" && s.version != "" && snapshot.RunningVersion != s.version)
	available := snapshot.State == "ready" && snapshot.Connections != nil
	if available && !identityChanged && s.observed && !at.After(s.at) {
		return Rates{}
	}
	totalsReset := available && s.hasTotals && (snapshot.Connections.UploadTotal < s.uploadTotal || snapshot.Connections.DownloadTotal < s.downloadTotal)
	if identityChanged || totalsReset {
		s.reset()
	}
	if installation != "" {
		s.installation = installation
	}
	if snapshot.Service.PID > 0 {
		s.pid = snapshot.Service.PID
	}
	if started != 0 {
		s.started = started
	}
	if snapshot.RunningVersion != "" {
		s.version = snapshot.RunningVersion
	}
	if !available {
		// A failed observation cannot establish that any connection ended.
		s.active = nil
		if !s.observed || at.After(s.at) {
			s.at, s.observed = at, true
		}
		return Rates{}
	}
	next := make(map[string]controller.Connection, len(snapshot.Connections.Connections))
	for _, c := range snapshot.Connections.Connections {
		next[c.ID] = cloneConnection(c)
	}
	rates := Rates{values: make(map[string]Rate, min(len(s.active), len(next)))}
	elapsed := at.Sub(s.at)
	var ended []Entry
	for id, c := range s.active {
		if current, present := next[id]; !present || !current.Start.Equal(c.Start) {
			ended = append(ended, Entry{Connection: c, ClosedAt: at})
		} else if !s.at.IsZero() {
			rates.record(&c, &current, elapsed)
		}
	}
	s.active, s.at, s.observed = next, at, true
	s.uploadTotal, s.downloadTotal, s.hasTotals = snapshot.Connections.UploadTotal, snapshot.Connections.DownloadTotal, true
	if len(ended) > 0 {
		s.archive(ended)
	}
	return rates
}

func (s *History) archive(ended []Entry) {
	// Connections ending in one observation share a timestamp. Give them a
	// deterministic order independent of map iteration.
	sort.Slice(ended, func(i, j int) bool { return ended[i].Connection.ID < ended[j].Connection.ID })
	endedStarts := make(map[string]time.Time, len(ended))
	for _, entry := range ended {
		endedStarts[entry.Connection.ID] = entry.Connection.Start
	}
	retained := make([]Entry, 0, min(historyLimit, len(ended)+len(s.closed)))
	retained = append(retained, ended[:min(historyLimit, len(ended))]...)
	for _, entry := range s.closed {
		if len(retained) == historyLimit {
			break
		}
		// A lifetime that reappears updates its existing history entry.
		if start, repeated := endedStarts[entry.Connection.ID]; repeated && start.Equal(entry.Connection.Start) {
			continue
		}
		retained = append(retained, entry)
	}
	s.closed = retained
}

func (s *History) reset() {
	*s = History{generation: s.generation + 1}
}

// Snapshot gives a paused view an independent copy of the archive.
func (s History) Snapshot() Rows {
	out := make([]Entry, len(s.closed))
	for i, entry := range s.closed {
		out[i] = Entry{Connection: cloneConnection(entry.Connection), ClosedAt: entry.ClosedAt}
	}
	return out
}

// Rows is a read-only view of the archive, ordered by observed close time.
type Rows []Entry

func (s History) Rows() Rows { return s.closed }

func (s History) Generation() uint64 { return s.generation }

// Clear removes completed connections while preserving live observations.
func (s *History) Clear() { s.closed = nil }

func (rows Rows) Find(c controller.Connection) (Entry, bool) {
	for _, entry := range rows {
		if entry.Connection.ID == c.ID && entry.Connection.Start.Equal(c.Start) {
			return entry, true
		}
	}
	return Entry{}, false
}

func cloneConnection(c controller.Connection) controller.Connection {
	c.Chains = append([]string(nil), c.Chains...)
	return c
}
