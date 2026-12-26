package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func hiddenLogModel(t testing.TB) Model {
	t.Helper()
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	m.width, m.height = 120, 32
	m.navigate("settings")
	m.syncRuntime()
	t.Cleanup(m.stopRuntime)
	primeLogRuntime(&m)
	m.layout()
	return m
}

func TestHiddenLogBatchesKeepThePaintedFrameAndResumeReading(t *testing.T) {
	m := hiddenLogModel(t)
	start := time.Now().Add(-time.Minute)
	stream := make(chan app.RuntimeEvent, 1)
	m.runtime.updates = stream
	stream <- logSessionEvent("next")
	batch := runtimeResultMsg{generation: m.runtime.generation}
	for i := range 32 {
		event := logSessionEvent("event")
		event.ObservedAt = start.Add(time.Duration(i) * time.Second)
		batch.events = append(batch.events, event)
	}
	before := &m.targets[0]
	next, cmd := update(m, batch)
	if &next.targets[0] != before || next.screen != m.screen || next.focus != m.focus || next.scroll != m.scroll {
		t.Fatal("a pure log append repainted or moved the settings page")
	}
	if next.logs.Reading().Retained != 32 || next.runtime.observed[app.RuntimeLogs] != batch.events[31].ObservedAt {
		t.Fatal("lost events or observation ordering while the log page was hidden")
	}
	if cmd == nil {
		t.Fatal("did not schedule the next receive")
	}
	next, _ = update(next, cmd())
	next, _ = update(next, batch) // A late batch cannot replay the original events.
	if next.logs.Reading().Retained != 33 {
		t.Fatal("late or duplicate entries were retained")
	}
	next, _ = update(next, key("6"))
	if !strings.Contains(next.screen, "next") {
		t.Fatal("opening the log page did not display the latest background entry")
	}
}

func TestOnlyHealthyHiddenLogAppendsCanSkipLayout(t *testing.T) {
	m := hiddenLogModel(t)
	log := logSessionEvent("entry")
	cases := []struct {
		name   string
		change func(*Model, *runtimeResultMsg)
	}{
		{"visible", func(m *Model, _ *runtimeResultMsg) { m.page = "logs" }},
		{"reconnecting", func(m *Model, _ *runtimeResultMsg) { m.logs.StartReconnect(errors.New("offline")) }},
		{"first observation", func(m *Model, _ *runtimeResultMsg) { m.runtime.pending = true }},
		{"refresh due", func(m *Model, _ *runtimeResultMsg) { m.runtime.refreshNeeded = true }},
		{"shutdown", func(m *Model, _ *runtimeResultMsg) { m.quitting = true }},
		{"stale listener", func(_ *Model, msg *runtimeResultMsg) { msg.generation++ }},
		{"old process", func(_ *Model, msg *runtimeResultMsg) { msg.events[0].Instance++ }},
		{"handshake", func(_ *Model, msg *runtimeResultMsg) { msg.events[0].Connected = true }},
		{"disconnect", func(_ *Model, msg *runtimeResultMsg) { msg.events[0].Err = errors.New("lost") }},
		{"mixed", func(_ *Model, msg *runtimeResultMsg) {
			msg.events = append(msg.events, app.RuntimeEvent{Source: app.RuntimeTraffic})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg := runtimeResultMsg{generation: m.runtime.generation, events: []app.RuntimeEvent{log}}
			model := m
			tc.change(&model, &msg)
			if model.backgroundLogBatch(msg) {
				t.Fatal("non-append update took the background-only path")
			}
		})
	}
}

func BenchmarkHiddenRuntimeLog(b *testing.B) {
	m := hiddenLogModel(b)
	entry := controller.LogEntry{Level: "info", Message: strings.Repeat("a", 80)}
	for range 200 {
		m.logs.Append(entry)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		m, _ = update(m, runtimeResultMsg{generation: m.runtime.generation, events: []app.RuntimeEvent{
			{Source: app.RuntimeLogs, Instance: m.runtime.instance, Log: &entry, ObservedAt: time.Now()},
		}})
	}
}
