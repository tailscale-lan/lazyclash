package logs

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type Request uint8

const (
	OpenLevels Request = iota + 1
	RetryStream
)

// Result describes the page's requests to the shell after a local interaction.
type Result struct {
	Cmd         tea.Cmd
	Focus       string
	MoveFocus   int
	ResetScroll bool
	Request     Request
}

type Filters struct {
	Query string
	Level int
	widget.MatchOptions
}

func (s *Model) matchOptions() widget.MatchOptions {
	return widget.MatchOptions{CaseSensitive: s.caseSensitive, WholeWord: s.wholeWord, Regex: s.regex}
}

func (s *Model) Filters() Filters {
	return Filters{Query: s.search.Value(), Level: s.level, MatchOptions: s.matchOptions()}
}

// SetFilters updates the editor and display options together. It reports
// whether the page needs to move its viewport back to the live edge.
func (s *Model) SetFilters(f Filters, focus string) Result {
	if f.Level < 0 || f.Level >= len(logLevelKeys) || f == s.Filters() {
		return Result{}
	}
	if f.Query != s.search.Value() {
		if f.Query == "" {
			s.search.Reset()
		} else {
			s.search.SetValue(f.Query)
		}
	}
	s.level = f.Level
	s.caseSensitive, s.wholeWord, s.regex = f.CaseSensitive, f.WholeWord, f.Regex
	return s.resetView(focus)
}

func (s *Model) Activate(id string, v ViewOptions) Result {
	if id != "logs.search" && id != "logs.reset-search" {
		s.Blur()
	}
	switch id {
	case "logs.follow":
		if s.CanPause(v.StreamAvailable) {
			if !s.paused {
				s.frozen = slices.Clone(s.entries)
				s.frozenFirst = s.first
				s.paused = true
				return s.Scroll(0, v)
			}
			return s.resume(v.Focus)
		}
	case "logs.search", "logs.reset-search":
		if id == "logs.reset-search" {
			s.search.Reset()
			s.resetView(v.Focus)
		}
		s.editing = true
		return Result{Cmd: s.search.Focus(), Focus: "logs.search", ResetScroll: true}
	case LevelID:
		return Result{Request: OpenLevels}
	case "logs.case", "logs.word", "logs.regex":
		f := s.Filters()
		f.Toggle("logs", id)
		return s.SetFilters(f, v.Focus)
	case "logs.clear":
		if s.CanClear() {
			s.first += uint64(len(s.entries))
			s.entries, s.frozen, s.document = nil, nil, nil
			s.frozenFirst = s.first
			s.unread = 0
			s.recoveryUntil = time.Time{}
			return s.resetView(v.Focus)
		}
	case "logs.reset-filters":
		s.search.Reset()
		s.level = 0
		s.caseSensitive, s.wholeWord, s.regex = false, false, false
		result := s.resetView(v.Focus)
		result.Focus = "logs.list"
		return result
	case "logs.latest":
		return s.resume(v.Focus)
	}
	return Result{}
}

func (s *Model) canJumpToLatest() bool { return s.holding || s.paused }

func (s *Model) resume(focus string) Result {
	s.paused, s.frozen = false, nil
	s.discardExpiredRows()
	return s.resetView(focus)
}

func (s *Model) resetView(focus string) Result {
	// Filtering moves to the end of the displayed snapshot. While paused,
	// events received after the snapshot are still unseen.
	s.holding = false
	result := Result{ResetScroll: true}
	if !s.paused {
		s.unread = 0
		if focus == "logs.latest" {
			result.Focus = "logs.list"
		}
	}
	return result
}

func (s *Model) UpdateInput(msg tea.Msg, focus string) Result {
	before := s.search.Value()
	var cmd tea.Cmd
	s.search, cmd = s.search.Update(msg)
	_, pasted := msg.(tea.PasteMsg)
	if pasted || before != s.search.Value() {
		result := s.resetView(focus)
		result.Cmd = cmd
		return result
	}
	return Result{Cmd: cmd}
}

func (s *Model) SearchKey(k tea.KeyPressMsg, focus string) Result {
	if step, done := widget.InputExit(k); done {
		s.Blur()
		if step != 0 {
			return Result{Focus: "logs.search", MoveFocus: step}
		}
		return Result{Focus: "logs.list"}
	}
	return s.UpdateInput(k, focus)
}

func (s *Model) Key(k tea.KeyPressMsg, v ViewOptions) (bool, Result) {
	switch {
	case shortcuts.Search.Matches(k):
		return true, s.Activate("logs.search", v)
	case shortcuts.Reconnect.Matches(k):
		if !v.CoreIdle {
			s.StartReconnect(nil)
			return true, Result{Request: RetryStream}
		}
		return true, Result{}
	case shortcuts.PauseLogs.Matches(k):
		return true, s.Activate("logs.follow", v)
	case shortcuts.LogLevel.Matches(k):
		return true, s.Activate(LevelID, v)
	case shortcuts.WrapLogs.Matches(k):
		s.singleLine = !s.singleLine
		return true, Result{}
	case shortcuts.Latest.Matches(k):
		return true, s.Activate("logs.latest", v)
	}
	switch k.String() {
	case "ctrl+l":
		return true, s.Activate("logs.clear", v)
	case "space", " ":
		if v.Focus == "logs.list" {
			return true, s.Activate("logs.follow", v)
		}
	case "up", "k", "pgup", "home", "down", "j", "pgdown":
		delta := 1
		if k.String() == "pgup" || k.String() == "pgdown" {
			delta = max(1, s.capacity(v)-1)
		}
		if k.String() == "home" {
			delta = maxLogScrollRows
		}
		if k.String() == "up" || k.String() == "k" || k.String() == "pgup" || k.String() == "home" {
			delta = -delta
		}
		return true, s.Scroll(delta, v)
	}
	return false, Result{}
}

// Scroll pins a retained entry and its wrapped row while capture continues.
func (s *Model) Scroll(delta int, v ViewOptions) Result {
	doc := s.documentAtWidth(v.Width)
	view := s.viewportFor(doc, v.Width, s.capacity(v))
	view.ScrollDown(max(0, min(maxLogScrollRows, delta)))
	view.ScrollUp(max(0, min(maxLogScrollRows, -delta)))
	if !s.paused && view.AtBottom() {
		return s.resetView(v.Focus)
	}
	s.holding = true
	if len(doc.positions) > 0 {
		s.anchor = doc.positions[min(view.YOffset(), len(doc.positions)-1)]
	}
	return Result{ResetScroll: true}
}
