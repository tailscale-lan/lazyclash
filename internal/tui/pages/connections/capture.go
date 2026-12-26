package connections

import (
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

// Capture owns observations and the optional paused display. Close operations
// use the shell's separately verified live connection sample.
type Capture struct {
	history History
	rates   Rates
	paused  *pausedDisplay
}

type lifetime struct {
	id    string
	start time.Time
}

type pausedDisplay struct {
	closed   map[lifetime]bool
	snapshot controller.ConnectionSnapshot
	archive  Rows
	rates    Rates
	at       time.Time
}

// Observe reports whether the history generation changed.
func (c *Capture) Observe(s app.RuntimeSnapshot, at time.Time, installation string) bool {
	generation := c.history.Generation()
	c.rates = c.history.Observe(s, at, installation)
	changed := generation != c.history.Generation()
	if changed || s.State != "ready" || s.Connections == nil {
		c.Resume()
	}
	return changed
}

func (c *Capture) Pause(s app.RuntimeSnapshot, at time.Time) {
	if s.State != "ready" || s.Connections == nil || c.paused != nil {
		return
	}
	// A snapshot can be displayed before the first stream observation.
	if !c.history.observed {
		c.Observe(s, at, "")
	}
	p := pausedDisplay{
		snapshot: *s.Connections, archive: c.history.Snapshot(), rates: c.rates,
		at: at,
	}
	if len(p.archive) > 0 {
		p.closed = make(map[lifetime]bool, len(p.archive))
		for _, entry := range p.archive {
			p.closed[lifetime{entry.Connection.ID, entry.Connection.Start.UTC()}] = true
		}
	}
	p.snapshot.Connections = append([]controller.Connection(nil), s.Connections.Connections...)
	for i, item := range p.snapshot.Connections {
		p.snapshot.Connections[i] = cloneConnection(item)
	}
	c.paused = &p
}

func (c *Capture) Paused() bool { return c.paused != nil }

func (c *Capture) Resume() { c.paused = nil }

func (c *Capture) Snapshot(live *controller.ConnectionSnapshot) *controller.ConnectionSnapshot {
	if live != nil && c.paused != nil {
		return &c.paused.snapshot
	}
	return live
}

func (c *Capture) DisplayTime(live time.Time) time.Time {
	if c.paused != nil {
		return c.paused.at
	}
	return live
}

func (c *Capture) DisplayRates() Rates {
	if c.paused != nil {
		return c.paused.rates
	}
	return c.rates
}

func (c *Capture) LiveRate(id string) Rate { return c.rates.For(id) }

func (c *Capture) Generation() uint64 { return c.history.Generation() }

func (c *Capture) LiveArchive() Rows { return c.history.Rows() }

func (c *Capture) Archive() Rows {
	if c.paused != nil {
		return c.paused.archive
	}
	return c.history.Rows()
}

func (c *Capture) CanClearArchive() bool {
	return len(c.history.Rows()) != 0 || len(c.Archive()) != 0
}

// ArchiveCount counts the distinct lifetimes cleared, including rows evicted
// from the live history while the displayed archive remained frozen.
func (c *Capture) ArchiveCount() int {
	live := c.LiveArchive()
	if c.paused == nil || len(live) < historyLimit || len(c.paused.closed) == 0 {
		return len(live)
	}
	count := len(c.paused.closed)
	for _, entry := range live {
		if !c.paused.closed[lifetime{entry.Connection.ID, entry.Connection.Start.UTC()}] {
			count++
		}
	}
	return count
}

func (c *Capture) ClearArchive() {
	c.history.Clear()
	if c.paused != nil {
		c.paused.archive = nil
		c.paused.closed = nil
	}
}
