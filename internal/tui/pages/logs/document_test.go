package logs

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func TestLogsReuseDocumentWhileReadingFrozenEntries(t *testing.T) {
	m := New(i18n.Localizer{})
	for range RetainedLimit {
		m.Append(controller.LogEntry{Level: "info", Message: "original event"})
	}
	width := 120
	v := ViewOptions{Width: width, Height: 32, StreamAvailable: true}
	m.Connected(time.Now())
	m.Activate("logs.follow", v)
	frozen := m.documentAtWidth(width)
	m.Scroll(-5, v)
	m.Append([]controller.LogEntry{{Level: "warning", Message: "newest event"}}...)
	if m.documentAtWidth(width) != frozen {
		t.Fatal("browsing or live ring eviction rebuilt the paused log document")
	}
	m.Activate("logs.latest", v)
	live := m.documentAtWidth(width)
	if live == frozen || !strings.Contains(live.lines[len(live.lines)-1], "newest event") {
		t.Fatal("resuming did not render the new live tail")
	}
	m.search.SetValue("missing")
	if filtered := m.documentAtWidth(width); filtered == live || len(filtered.positions) != 0 {
		t.Fatal("search retained stale cached rows")
	}
}

func TestLogsPinnedEntrySurvivesResizeAndWrapToggle(t *testing.T) {
	m := New(i18n.Localizer{})
	for n := 0; n < 40; n++ {
		m.Append([]controller.LogEntry{{Level: "info", Message: fmt.Sprintf("event-%03d ", n) + strings.Repeat("中文🚀 segment ", 16)}}...)
	}
	m.holding, m.anchor = true, logPosition{entry: 8, row: 4}
	for _, size := range [][2]int{{160, 45}, {40, 16}, {120, 32}, {5, 2}, {80, 24}} {
		width := size[0]
		geometry := ViewOptions{Width: width, Height: size[1]}
		m.View(geometry)
		if m.anchor.entry != 8 || !m.holding {
			t.Fatal("resize replaced the pinned event")
		}
		doc := m.documentAtWidth(width)
		view := m.viewportFor(doc, width, m.capacity(geometry))
		if got := doc.positions[view.YOffset()].entry; got != 8 {
			t.Fatalf("%v reflow skipped the anchored event: got entry %d", size, got)
		}
	}
	m.Key(tea.KeyPressMsg{Code: 'v', Text: "v"}, ViewOptions{})
	doc := m.documentAtWidth(76)
	view := m.viewportFor(doc, 76, 15)
	if !m.singleLine || !strings.HasPrefix(ansi.Strip(view.View()), "--:--:--  INFO   event-008") {
		t.Fatalf("single-line layout skipped or hid the pinned event:\n%s", ansi.Strip(view.View()))
	}
	m.Key(tea.KeyPressMsg{Code: 'v', Text: "v"}, ViewOptions{})
	if m.singleLine || m.anchor.entry != 8 {
		t.Fatal("restoring wrapping discarded the pinned event or restarted capture")
	}
}

func TestLogsLevelAndTextFiltersKeepOnlyMatchingCoreEvents(t *testing.T) {
	m := New(i18n.Localizer{})
	for _, entry := range []controller.LogEntry{
		{Level: "info", Message: "Alpha message"}, {Level: "warning", Message: "Alpha warning"},
		{Level: "warn", Message: "Alpha alias"}, {Level: "error", Message: "Alpha error"},
		{Level: "fatal", Message: "Alpha fatal"}, {Level: "debug", Message: "Alpha debug"},
	} {
		m.Append([]controller.LogEntry{entry}...)
	}
	for _, tc := range []struct {
		level int
		query string
		want  []string
	}{
		{0, "aLpHa", []string{"info", "warning", "warn", "error", "fatal", "debug"}},
		{1, "", []string{"info"}},
		{2, "", []string{"warning", "warn"}},
		{3, "alpha", []string{"error", "fatal"}},
		{3, "nonexistent", nil},
	} {
		m.level = tc.level
		m.search.SetValue(tc.query)
		match, err := m.matcher()
		testutil.NoError(t, err)
		var got []string
		for _, entry := range m.entries {
			if match(entry) {
				got = append(got, entry.Level)
			}
		}
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Fatalf("level=%d query=%q: got %v; want %v", tc.level, tc.query, got, tc.want)
		}
	}

}
