package logs

import (
	"slices"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	RetainedLimit       = 200
	maxLogScrollRows    = 1 << 20
	logRecoveryDuration = 3 * time.Second
)

type RecoveryExpired struct{ Until time.Time }

type Model struct {
	entries                         []controller.LogEntry
	document                        *logDocument
	search                          textinput.Model
	editing, paused                 bool
	live                            bool // The current log stream has completed its handshake.
	err                             error
	reconnecting                    bool
	recoveryUntil                   time.Time
	frozen                          []controller.LogEntry
	frozenFirst                     uint64
	caseSensitive, wholeWord, regex bool
	level                           int // local display filter: all, info, warning, error
	singleLine, holding             bool
	first                           uint64 // identity of the oldest retained entry
	anchor                          logPosition
	unread                          int
}

func New(locale i18n.Localizer) Model {
	return Model{search: widget.NewSearchInput(locale.T("logs.placeholder"), 256, theme.Background)}
}

func (s *Model) SetLocale(locale i18n.Localizer) {
	s.search.Placeholder = locale.T("logs.placeholder")
	s.document = nil
}

func (s *Model) Append(entries ...controller.LogEntry) {
	if s.canJumpToLatest() {
		s.unread = min(RetainedLimit, s.unread+len(entries))
	}
	if len(entries) > RetainedLimit {
		s.first += uint64(len(entries) - RetainedLimit)
		entries = entries[len(entries)-RetainedLimit:]
	}
	for _, entry := range entries {
		// The application owns secret redaction; sanitize terminal controls again
		// at the display boundary. A faulty backend cannot grow the UI unbounded.
		entry.Level = layout.Crop(layout.Clean(entry.Level), 16)
		message := layout.Clean(entry.Message)
		if len(message) > 4096 {
			message = string([]rune(message)[:min(1024, len([]rune(message)))]) + "…"
		}
		entry.Message = message
		s.entries = append(s.entries, entry)
	}
	if len(s.entries) > RetainedLimit {
		s.first += uint64(len(s.entries) - RetainedLimit)
		s.entries = slices.Delete(s.entries, 0, len(s.entries)-RetainedLimit)
	}
	s.discardExpiredRows()
}

type FeedStatus struct {
	Live, Reconnecting bool
	Error              error
	RecoveryUntil      time.Time
}

func (s *Model) Feed() FeedStatus {
	return FeedStatus{Live: s.live, Reconnecting: s.reconnecting, Error: s.err, RecoveryUntil: s.recoveryUntil}
}

func (s *Model) CanPause(available bool) bool { return s.paused || available && s.live }
func (s *Model) CanClear() bool               { return len(s.entries) > 0 || len(s.frozen) > 0 }
func (s *Model) Editing() bool                { return s.editing }
func (s *Model) Input() textinput.Model       { return s.search }

// Entries returns a snapshot for readers independent of future ring eviction.
func (s *Model) Entries() []controller.LogEntry { return slices.Clone(s.entries) }
func (s *Model) Displayed() []controller.LogEntry {
	entries, _ := s.displayEntries()
	return slices.Clone(entries)
}

type Reading struct {
	Paused, Browsing, SingleLine bool
	Unread, Retained, Frozen     int
}

func (s *Model) Reading() Reading {
	return Reading{Paused: s.paused, Browsing: s.holding, SingleLine: s.singleLine,
		Unread: s.unread, Retained: len(s.entries), Frozen: len(s.frozen)}
}

func (s *Model) Blur() {
	s.editing = false
	s.search.Blur()
}

func (s *Model) StartReconnect(err error) {
	s.live, s.reconnecting, s.err = false, true, err
	s.recoveryUntil = time.Time{}
}

func (s *Model) resetConnection() {
	s.live, s.reconnecting, s.err = false, false, nil
	s.recoveryUntil = time.Time{}
}

func (s *Model) Connected(now time.Time) {
	if s.reconnecting {
		s.recoveryUntil = now.Add(logRecoveryDuration)
	}
	s.live, s.reconnecting, s.err = true, false, nil
}

func (s *Model) displayEntries() ([]controller.LogEntry, uint64) {
	if s.paused {
		return s.frozen, s.frozenFirst
	}
	return s.entries, s.first
}

func (s *Model) StopFeed() {
	s.live = false
	s.recoveryUntil = time.Time{}
}

func (s *Model) ObserveCore(changed, idle, ready bool) {
	if changed || idle {
		s.resetConnection()
	}
	if idle {
		if s.paused {
			s.resume("")
		}
	} else if !ready {
		s.StartReconnect(nil)
	}
}

func (s *Model) Observe(entry *controller.LogEntry, err error, now time.Time) {
	if err != nil {
		s.StartReconnect(err)
	} else if entry != nil {
		s.Append(*entry)
		s.Connected(now)
	}
}

func (s *Model) RecoveryExpiry(previous time.Time) tea.Cmd {
	until := s.recoveryUntil
	if until.IsZero() || until == previous {
		return nil
	}
	return tea.Tick(time.Until(until), func(time.Time) tea.Msg { return RecoveryExpired{Until: until} })
}

func (s *Model) ExpireRecovery(msg RecoveryExpired) {
	if s.recoveryUntil == msg.Until {
		s.recoveryUntil = time.Time{}
	}
}
