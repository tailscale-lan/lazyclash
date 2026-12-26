package connections

import (
	"time"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type closeRequest struct {
	start        time.Time
	job          uint64
	acknowledged time.Time
}

// Model owns selection, paused captures and close requests for one page.
// The program verifies the live core before passing a sample to the page.
type Model struct {
	Search  textinput.Model
	Editing bool
	widget.MatchOptions

	Selected         string
	SelectedIndex    int
	DetailViewport   *viewport.Model
	DetailBounds     layout.Region
	Detail           *controller.Connection
	Confirming       bool
	Pending          map[string]closeRequest
	ClosedView       bool
	Capture          Capture
	Frame            *Frame
	DetailHistorical bool
	DetailClosedAt   time.Time
	DetailGeneration uint64
	Order            Sort
	Reversed         bool
}

func New(locale i18n.Localizer) Model {
	return Model{Search: widget.NewSearchInput(locale.T("model.connection_search"), 256, theme.Background)}
}

// A fresh observation after DELETE can rearm a still-active connection.
func (s *Model) AllowCloseRetry(at time.Time) {
	for id, request := range s.Pending {
		if !request.acknowledged.IsZero() && at.After(request.acknowledged) {
			delete(s.Pending, id)
		}
	}
}

func (s *Model) FinishClose(job uint64, succeeded bool) {
	for id, request := range s.Pending {
		if request.job != job {
			continue
		}
		if succeeded {
			request.acknowledged = time.Now()
			s.Pending[id] = request
		} else {
			delete(s.Pending, id)
		}
	}
}

// Observe reports whether a visible confirmation must be dismissed.
func (s *Model) Observe(snapshot app.RuntimeSnapshot, at time.Time, installation string) bool {
	if !s.Capture.Observe(snapshot, at, installation) {
		return false
	}
	clear(s.Pending)
	dismiss := s.Confirming
	s.Confirming = false
	return dismiss
}

func (s *Model) StartClose(id string, start time.Time, job uint64) {
	if s.Pending == nil {
		s.Pending = make(map[string]closeRequest)
	}
	s.Pending[id] = closeRequest{start: start, job: job}
}

func (s *Model) Closing(c controller.Connection) bool {
	request, ok := s.Pending[c.ID]
	return ok && request.start.Equal(c.Start)
}

func (s *Model) Filter() Filter {
	return Filter{Query: s.Search.Value(), MatchOptions: s.MatchOptions}
}

func (s *Model) Source(live *controller.ConnectionSnapshot, observed time.Time) Source {
	return Source{Live: s.Capture.Snapshot(live), Archive: s.Capture.Archive(), Closed: s.ClosedView, Rates: s.Capture.DisplayRates(), ObservedAt: s.Capture.DisplayTime(observed)}
}

func (s *Model) Rows(source Source) Matches {
	if s.Frame != nil {
		return s.Frame.Rows
	}
	rows, _ := source.Filter(s.Filter(), s.Order, s.Reversed)
	return rows
}

func (s *Model) FilterInvalid() bool {
	if s.Frame != nil {
		return s.Frame.InvalidFilter
	}
	_, err := s.Filter().Matcher()
	return err != nil
}

func (s *Model) SelectedRow(list Matches) int {
	return list.Index(s.Selected, s.SelectedIndex, s.ClosedView)
}
func (s *Model) RowKey(c controller.Connection) string { return RowKey(c, s.ClosedView) }

// Reconcile restores selection by identity first, then by the old visible index.
func (s *Model) Reconcile(list Matches, live *controller.ConnectionSnapshot) {
	if index := s.SelectedRow(list); index >= 0 {
		s.SelectedIndex = index
	} else {
		s.Selected = ""
		if len(list) > 0 {
			s.SelectedIndex = min(s.SelectedIndex, len(list)-1)
			s.Selected = s.RowKey(list.At(s.SelectedIndex))
		}
	}
	s.refreshDetail(live)
}

func (s *Model) Inspect(list Matches, live *controller.ConnectionSnapshot) bool {
	index := s.SelectedRow(list)
	if index < 0 {
		return false
	}
	c := list.At(index)
	s.SelectedIndex = index
	s.DetailViewport = nil
	s.Detail = &c
	s.DetailHistorical = s.ClosedView
	s.DetailGeneration = s.Capture.Generation()
	s.DetailClosedAt = time.Time{}
	if s.ClosedView {
		entry, _ := s.Capture.Archive().Find(c)
		s.DetailClosedAt = entry.ClosedAt
	} else {
		s.refreshDetail(live)
	}
	return true
}

// A paused row identifies the lifetime to inspect, but only live samples can
// provide current counters or mark that lifetime as closed.
func (state *Model) refreshDetail(snapshot *controller.ConnectionSnapshot) {
	if state.Detail == nil || state.DetailHistorical || state.DetailGeneration != state.Capture.Generation() {
		return
	}
	if snapshot == nil {
		return
	}
	if current := findConnectionLifetime(snapshot, *state.Detail); current != nil {
		copy := *current
		state.Detail = &copy
		return
	}
	if entry, ok := state.Capture.LiveArchive().Find(*state.Detail); ok {
		state.DetailHistorical = true
		state.Detail = &entry.Connection
		state.DetailClosedAt = entry.ClosedAt
	}
}

// The same ID can be reused. Only a matching start time and generation are live.
func (s *Model) DetailActive(live *controller.ConnectionSnapshot) bool {
	return s.Detail != nil && !s.DetailHistorical && s.DetailGeneration == s.Capture.Generation() && Active(live, *s.Detail)
}

func Active(snapshot *controller.ConnectionSnapshot, c controller.Connection) bool {
	return snapshot != nil && findConnectionLifetime(snapshot, c) != nil
}

func findConnectionLifetime(snapshot *controller.ConnectionSnapshot, target controller.Connection) *controller.Connection {
	for i := range snapshot.Connections {
		row := &snapshot.Connections[i]
		if row.ID == target.ID && row.Start.Equal(target.Start) {
			return row
		}
	}
	return nil
}

func (s *Model) SelectView(closed bool) {
	s.ClosedView = closed
	if !s.Order.Allowed(closed) {
		s.Order, s.Reversed = ByNewest, false
	}
	s.Detail = nil
	s.Selected, s.SelectedIndex = "", 0
}

// The frame spans focus repair, help, toolbar and painting. Never carry rows
// into the next message, even if a source reuses its slice and timestamp.
type Frame struct {
	Rows          Matches
	InvalidFilter bool
}

func (s *Model) CanCloseAll(live *controller.ConnectionSnapshot) bool {
	return !s.ClosedView && s.Detail == nil && live != nil && len(live.Connections) > 0
}

func (s *Model) CanClearHistory() bool {
	return s.ClosedView && !s.Confirming && s.Detail == nil && s.Capture.CanClearArchive()
}

func (s *Model) CanCloseDetail(live *controller.ConnectionSnapshot) bool {
	return s.DetailActive(live) && !s.Closing(*s.Detail)
}
