package logs

import (
	"slices"
	"sort"
	"strings"

	"charm.land/bubbles/v2/viewport"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type logPosition struct {
	entry uint64
	row   int
}

type logDocumentKey struct {
	first      uint64
	width      int
	singleLine bool
	filters    Filters
}

type logDocument struct {
	key      logDocumentKey
	match    func(controller.LogEntry) bool
	matchErr error
	// One slot per retained entry. A nil slot is a cached non-match.
	rows      [][]string
	matched   int
	lines     []string
	positions []logPosition
	content   viewport.Model
}

func logLevel(level string) (string, string) {
	switch strings.ToLower(level) {
	case "error", "fatal", "panic":
		return strings.ToUpper(level), theme.Error
	case "warn", "warning":
		return "WARN", theme.Warning
	case "info":
		return "INFO", theme.Info
	default:
		return strings.ToUpper(level), theme.Muted
	}
}

func (s *Model) displayFilters() Filters {
	f := s.Filters()
	f.Query = strings.TrimSpace(f.Query)
	return f
}

func (s *Model) matcher() (func(controller.LogEntry) bool, error) {
	f := s.displayFilters()
	if doc := s.document; doc != nil && doc.key.filters == f {
		return doc.match, doc.matchErr
	}
	match, err := f.MatchOptions.Matcher(f.Query)
	if err != nil {
		return nil, err
	}
	filterLevel, literal, empty := f.Level, !f.Regex, f.Query == ""
	return func(entry controller.LogEntry) bool {
		level, _ := logLevel(entry.Level)
		if filterLevel != 0 && level != []string{"", "INFO", "WARN", "ERROR"}[filterLevel] {
			// Fatal events belong to the error filter as well.
			if filterLevel != 3 || level != "FATAL" && level != "PANIC" {
				return false
			}
		}
		// Keep the raw record intact for anchored regular expressions.
		return empty || match(entry.Level+" "+entry.Message) ||
			literal && level != entry.Level && match(level+" "+entry.Message)
	}, nil
}

// Drop references to evicted text immediately, including the viewport's copy.
// Rebuild the flattened lines only if the page is actually viewed again.
func (s *Model) discardExpiredRows() {
	doc := s.document
	if doc == nil || s.paused || s.first <= doc.key.first {
		return
	}
	dropped := s.first - doc.key.first
	if dropped >= uint64(len(doc.rows)) {
		s.document = nil
		return
	}
	matched := doc.matched
	for _, rows := range doc.rows[:dropped] {
		if len(rows) > 0 {
			matched--
		}
	}
	key := doc.key
	key.first = s.first
	s.document = &logDocument{
		key: key, match: doc.match, matchErr: doc.matchErr,
		rows: slices.Clone(doc.rows[dropped:]), matched: matched,
	}
}

// Help and the toolbar may be requested before painting. Only check events
// that did not already contribute to the retained count.
func (s *Model) matchedCount() int {
	entries, first := s.displayEntries()
	if !s.filterActive() {
		return len(entries)
	}
	matched := 0
	if doc := s.document; doc != nil && doc.key.first == first && doc.key.filters == s.displayFilters() {
		matched = doc.matched
		entries = entries[len(doc.rows):]
	}
	if len(entries) == 0 {
		return matched
	}
	if match, err := s.matcher(); err == nil {
		for _, entry := range entries {
			if match(entry) {
				matched++
			}
		}
	}
	return matched
}

func (s *Model) documentAtWidth(width int) *logDocument {
	width = max(1, width)
	entries, first := s.displayEntries()
	key := logDocumentKey{first: first, width: width, singleLine: s.singleLine, filters: s.displayFilters()}
	var retained [][]string
	if doc := s.document; doc != nil && doc.key == key {
		if len(doc.rows) == len(entries) {
			return doc
		}
		retained = doc.rows
	}

	match, err := s.matcher()
	doc := &logDocument{key: key, match: match, matchErr: err, rows: make([][]string, len(entries))}
	n := copy(doc.rows, retained)
	if err == nil {
		for i := n; i < len(entries); i++ {
			if match(entries[i]) {
				doc.rows[i] = s.renderEntry(entries[i], width)
			}
		}
	}
	total := 0
	for _, rows := range doc.rows {
		total += len(rows)
	}
	doc.lines = make([]string, 0, total)
	doc.positions = make([]logPosition, 0, total)
	for index, rows := range doc.rows {
		if len(rows) > 0 {
			doc.matched++
		}
		doc.lines = append(doc.lines, rows...)
		for row := range rows {
			doc.positions = append(doc.positions, logPosition{entry: first + uint64(index), row: row})
		}
	}
	doc.content = logViewportContent(doc.lines, width)
	s.document = doc
	return doc
}

func (s *Model) renderEntry(entry controller.LogEntry, width int) []string {
	stamp := "--:--:--"
	if !entry.Time.IsZero() {
		stamp = entry.Time.Local().Format("15:04:05")
	}
	level, color := logLevel(entry.Level)
	message := entry.Message
	var rows []string
	prefix := theme.Render(stamp+"  ", theme.Muted, theme.Background, false) + theme.Render(layout.Pad(level, 5)+"  ", color, theme.Background, false)
	if s.singleLine {
		message = strings.ReplaceAll(strings.ReplaceAll(message, "\r", " "), "\n", " ")
		rows = []string{layout.Crop(prefix+theme.Render(message, theme.Foreground, theme.Background, false), width)}
	} else {
		prefixWidth := ansi.StringWidth(prefix)
		if width >= prefixWidth+12 && width < 44 {
			// On small screens a full metadata gutter would consume half
			// of every continuation. Keep the timestamp on the first line.
			rows = strings.Split(layout.Wrap(prefix+theme.Render(message, theme.Foreground, theme.Background, false), width-2), "\n")
			for i := 1; i < len(rows); i++ {
				rows[i] = "  " + rows[i]
			}
		} else if width >= prefixWidth+12 {
			gutter := prefix
			for index, line := range strings.Split(layout.Wrap(theme.Render(message, theme.Foreground, theme.Background, false), width-prefixWidth), "\n") {
				if index == 1 {
					gutter = theme.Render(strings.Repeat(" ", prefixWidth), theme.Muted, theme.Background, false)
				}
				rows = append(rows, gutter+line)
			}
		} else {
			rows = append(rows, layout.Crop(prefix, width))
			rows = append(rows, strings.Split(layout.Wrap(theme.Render(message, theme.Foreground, theme.Background, false), width), "\n")...)
		}
	}
	return rows
}

func logViewportContent(lines []string, width int) viewport.Model {
	v := viewport.New(viewport.WithWidth(max(1, width)))
	// SetContentLines may normalize line endings in its input slice.
	v.SetContentLines(slices.Clone(lines))
	return v
}

func (s *Model) viewportFor(doc *logDocument, width, height int) viewport.Model {
	// The viewport copies its visible lines before painting them. Share the
	// loaded content and keep offset/size updates local to this view.
	v := doc.content
	v.SetWidth(max(1, width))
	v.SetHeight(max(1, height))
	if s.holding {
		index := sort.Search(len(doc.positions), func(i int) bool {
			return doc.positions[i].entry >= s.anchor.entry
		})
		if index < len(doc.positions) {
			// Reflow or switching to one line may shorten the anchored entry. Keep the
			// same entry and clamp its row instead of skipping to the next one.
			for index+1 < len(doc.positions) && doc.positions[index+1].entry == s.anchor.entry && doc.positions[index+1].row <= s.anchor.row {
				index++
			}
			v.SetYOffset(index)
			return v
		}
	}
	v.SetYOffset(v.TotalLineCount())
	return v
}

func (s *Model) filterActive() bool {
	return strings.TrimSpace(s.search.Value()) != "" || s.level != 0
}
