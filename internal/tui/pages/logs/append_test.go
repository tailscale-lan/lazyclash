package logs

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func BenchmarkLogAppendAndView(b *testing.B) {
	v := ViewOptions{
		Controls: Controls{Locale: i18n.New(i18n.Chinese)},
		Width:    120, Height: 32, ToolbarPinned: true, StreamAvailable: true,
	}
	entries := make([]controller.LogEntry, RetainedLimit)
	for i := range entries {
		entries[i] = controller.LogEntry{
			Time: time.Unix(1000+int64(i), 0), Level: "info",
			Message: fmt.Sprintf("event-%03d ", i) + strings.Repeat("service.example.invalid 连接阶段 proxy ", 12),
		}
	}
	for _, batch := range []int{1, 16} {
		b.Run(fmt.Sprintf("batch-%d", batch), func(b *testing.B) {
			m := New(v.Locale)
			m.Connected(time.Now())
			m.search.SetValue("service.example")
			m.Append(entries...)
			m.View(v)
			height := m.ToolbarRows(v.Width, v.Controls)
			b.ReportAllocs()
			for b.Loop() {
				m.Append(entries[:batch]...)
				m.View(v)
				m.Toolbar(v.Width, height, v.Controls)
			}
		})
	}
}

func TestLogDocumentIncrementalMatchesFreshRender(t *testing.T) {
	locale := i18n.New(i18n.English)
	m := New(locale)
	mixed := []controller.LogEntry{
		{Time: time.Unix(1000, 0), Level: "warning", Message: strings.Repeat("中文🚀 example ", 18)},
		{Level: "info", Message: "event alpha"},
		{Level: "error", Message: "event ALPHA"},
		{Level: "fatal", Message: "event alpha"},
	}
	m.Append(mixed...)
	check := func(width int) {
		t.Helper()
		fresh := m
		fresh.document = nil
		count := fresh.Count(locale)
		if m.Count(locale) != count {
			t.Fatal("toolbar before rendering used stale search results")
		}
		want := fresh.documentAtWidth(width)
		got := m.documentAtWidth(width)
		if !slices.Equal(got.lines, want.lines) || !slices.Equal(got.positions, want.positions) ||
			(got.matchErr != nil) != (want.matchErr != nil) || m.Count(locale) != count {
			t.Fatalf("incremental output diverged from fresh rendering at width %d with filters %+v", width, m.Filters())
		}
	}
	check(80)
	for _, query := range []string{"WARN", "alpha", "^warning ", "[", ""} {
		m.search.SetValue(query)
		m.regex = query == "^warning " || query == "["
		for _, width := range []int{80, 20} {
			check(width)
			m.Append(mixed...)
			check(width)
			m.singleLine = !m.singleLine
			check(width)
		}
	}
	m.search.SetValue("alpha")
	m.level = 3
	check(80)
	m.caseSensitive = true
	check(80)
	m.wholeWord = true
	check(80)
	m.SetLocale(i18n.New(i18n.Chinese))
	if m.document != nil {
		t.Fatal("changing locale kept an old document")
	}
	check(80)
}

func TestLogDocumentReusesOnlyRetainedEvents(t *testing.T) {
	m := New(i18n.New(i18n.English))
	entries := make([]controller.LogEntry, RetainedLimit)
	for i := range entries {
		entries[i] = controller.LogEntry{Level: "warning", Message: fmt.Sprintf("original-%03d ", i) + strings.Repeat("event ", 12)}
	}
	m.Append(entries...)
	m.search.SetValue("original")
	first := m.documentAtWidth(40)
	m.Append(controller.LogEntry{Level: "info", Message: "latest"})
	if m.matchedCount() != RetainedLimit-1 {
		t.Fatal("evicted matching event was still counted")
	}
	if m.document == nil || len(m.document.lines) != 0 || m.document.content.TotalLineCount() != 0 {
		t.Fatal("eviction retained the old flattened document")
	}
	next := m.documentAtWidth(40)
	if &next.rows[0][0] != &first.rows[1][0] || next.positions[0].entry != 1 || strings.Contains(strings.Join(next.lines, ""), "original-000") {
		t.Fatal("the retained rows shifted incorrectly or were rendered again")
	}
	m.Connected(time.Now())
	v := ViewOptions{Width: 40, Height: 16, StreamAvailable: true}
	m.Activate("logs.follow", v)
	batch := make([]controller.LogEntry, 2*RetainedLimit+3)
	for i := range batch {
		batch[i] = controller.LogEntry{Level: "info", Message: fmt.Sprintf("\x1b[31mbatch-%03d\x1b[0m", i)}
	}
	m.Append(batch...)
	if m.documentAtWidth(40) != next || len(m.entries) != RetainedLimit || m.first != 1+uint64(len(batch)) || m.entries[0].Message != "batch-203" {
		t.Fatal("oversized batch affected the frozen view or retained the wrong live events")
	}
	m.Activate("logs.latest", v)
	if m.document != nil || m.frozen != nil {
		t.Fatal("resume retained a fully evicted snapshot")
	}
	m.search.Reset()
	live := m.documentAtWidth(40)
	if len(live.rows) != RetainedLimit || live.positions[0].entry != m.first || strings.Contains(strings.Join(live.lines, ""), "original-") {
		t.Fatal("resuming mixed frozen and live events")
	}
	m.Activate("logs.clear", v)
	if m.document != nil || m.entries != nil || m.frozen != nil {
		t.Fatal("clear retained rendered or source log entries")
	}
}
