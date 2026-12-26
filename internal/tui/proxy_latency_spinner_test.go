package tui

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func visibleLatencyLabel(t *testing.T, m Model, id string) string {
	t.Helper()
	hit := findTarget(t, m, id)
	line := strings.Split(m.screen, "\n")[hit.Y]
	return ansi.Strip(ansi.Cut(line, hit.X, hit.X+hit.W))
}

func visibleProxyReading(t *testing.T, m Model, id string) string {
	t.Helper()
	hit := findTarget(t, m, id)
	line := strings.Split(m.screen, "\n")[hit.Anchor().Y]
	return strings.TrimSpace(ansi.Strip(ansi.Cut(line, hit.X, hit.X+hit.W)))
}

func TestProxyLatencySpinnerStopsWithIndividualRequestAndIgnoresOldRun(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	defer func() { m.proxies.StopTests() }()
	const delay = "proxies.delay.0.1"
	proxy := m.snapshot.Proxies["HK 01"]
	proxy.DelayByURL = nil
	m.snapshot.Proxies["HK 01"] = proxy

	idleID := m.probeSpinner.ID()
	m, cmd := clickTarget(t, m, delay)
	if cmd == nil || m.probeSpinner.ID() == idleID || !m.probeSpinnerVisible() {
		t.Fatal("clicking a node delay did not start a new spinner run")
	}
	initial := visibleProxyReading(t, m, delay)
	m, cmd = update(m, m.probeSpinner.Tick())
	advanced := visibleProxyReading(t, m, delay)
	if cmd == nil || advanced == initial || advanced != m.probeSpinner.View() {
		t.Fatalf("live test did not repaint and schedule another frame: %q -> %q", initial, advanced)
	}
	stale, ok := cmd().(spinner.TickMsg)
	if !ok || stale.ID != m.probeSpinner.ID() {
		t.Fatalf("next frame command did not belong to the active proxy spinner: %+v", stale)
	}

	spinnerHit := findTarget(t, m, delay)
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd {
		return frame.ApplyDelayUpdates([]app.ProxyDelayRunUpdate{proxyNodeTestResult(t, &m, "PROXY", "HK 01", 57)})
	})
	m.layout()
	if m.probeSpinnerVisible() || visibleProxyReading(t, m, delay) != "57" {
		t.Fatal("completion did not replace the spinner with the measured delay")
	}
	firstResultHit := findTarget(t, m, delay)
	if m.focus != delay || firstResultHit.X+firstResultHit.W != spinnerHit.X+spinnerHit.W {
		t.Fatalf("completion changed focus or displaced the delay label: focus=%s spinner=%+v result=%+v", m.focus, spinnerHit, firstResultHit)
	}
	m, cmd = update(m, stale)
	if cmd != nil || visibleProxyReading(t, m, delay) != "57" {
		t.Fatal("a tick after completion resumed the animation")
	}

	m, cmd = clickTarget(t, m, delay)
	if cmd == nil || m.probeSpinner.ID() == stale.ID || !m.probeSpinnerVisible() {
		t.Fatal("retest did not start an independent spinner run")
	}
	initial = visibleProxyReading(t, m, delay)
	m, _ = update(m, stale)
	if got := visibleProxyReading(t, m, delay); got != initial || got != m.probeSpinner.View()+" 57" {
		t.Fatalf("tick from the previous run advanced the new spinner: %q -> %q", initial, got)
	}
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd {
		return frame.ApplyDelayUpdates([]app.ProxyDelayRunUpdate{proxyNodeTestResult(t, &m, "PROXY", "HK 01", 2746)})
	})
	m.layout()
	secondResultHit := findTarget(t, m, delay)
	if visibleProxyReading(t, m, delay) != "2746" || m.focus != delay || secondResultHit.X >= firstResultHit.X ||
		secondResultHit.X+secondResultHit.W != spinnerHit.X+spinnerHit.W {
		t.Fatalf("a longer result did not extend left from the spinner: focus=%s spinner=%+v first=%+v second=%+v", m.focus, spinnerHit, firstResultHit, secondResultHit)
	}
}

func TestProxyLatencyGroupDistinguishesWaitingAndStopsOnCancel(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	defer func() { m.proxies.StopTests() }()

	proxy := m.snapshot.Proxies["HK 01"]
	proxy.DelayByURL = nil
	m.snapshot.Proxies["HK 01"] = proxy
	m, cmd := update(m, key("T"))
	if cmd == nil || !m.proxyFrame().GroupTesting("PROXY") || !m.probeSpinnerVisible() {
		t.Fatal("group test did not start")
	}
	id := m.proxies.Latency.Groups["PROXY"].ID
	const queuedID = "proxies.delay.0.6" // DIRECT has no history in the fixture.
	queued := proxyTestTarget(t, &m, "PROXY", "DIRECT")
	moveProxyFrame(&m, func(frame *proxies.Frame) {
		frame.ApplyDelayTarget(id, app.ProxyDelayTargetUpdate{Target: queued, State: app.ProxyDelayQueued})
	})
	moveProxyFrame(&m, func(frame *proxies.Frame) {
		frame.ApplyDelayTarget(id, app.ProxyDelayTargetUpdate{
			Target: proxyTestTarget(t, &m, "PROXY", "AUTO"), State: app.ProxyDelayRunning,
		})
	})
	m.layout()
	initial := visibleProxyReading(t, m, "proxies.delay.0.0")
	m, cmd = update(m, m.probeSpinner.Tick())
	first := visibleProxyReading(t, m, "proxies.delay.0.0")
	second := visibleProxyReading(t, m, "proxies.delay.0.1")
	queuedFrame := visibleProxyReading(t, m, queuedID)
	if cmd == nil || first == initial || first != second || queuedFrame != proxies.IconDelayQueued || first != m.probeSpinner.View() {
		t.Fatalf("testing or queued nodes showed the wrong marker: initial=%q first=%q second=%q queued=%q", initial, first, second, queuedFrame)
	}
	queuedHit := findTarget(t, m, queuedID)
	activeHit := findTarget(t, m, "proxies.delay.0.0")
	before := themeViewCells(m)
	expectThemeColor(t, "queued spinner", before.CellAt(queuedHit.X+queuedHit.W-3, queuedHit.Anchor().Y).Style.Fg, theme.Muted)
	expectThemeColor(t, "active spinner", before.CellAt(activeHit.X+activeHit.W-3, activeHit.Anchor().Y).Style.Fg, theme.ProxyNodeEmphasizedBlue)
	moveProxyFrame(&m, func(frame *proxies.Frame) {
		frame.ApplyDelayTarget(id, app.ProxyDelayTargetUpdate{Target: queued, State: app.ProxyDelayRunning})
	})
	m.layout()
	if visibleProxyReading(t, m, queuedID) != first || findTarget(t, m, queuedID) != queuedHit {
		t.Fatal("queued node did not start animating in the same cell")
	}
	after := themeViewCells(m)
	expectThemeColor(t, "spinner for newly active node", after.CellAt(queuedHit.X+queuedHit.W-3, queuedHit.Anchor().Y).Style.Fg, theme.ProxyNodeEmphasizedBlue)

	oldTick := m.probeSpinner.Tick()
	m, _ = update(m, key("T"))
	if m.proxyFrame().GroupTesting("PROXY") || m.probeSpinnerVisible() {
		t.Fatal("cancel did not stop group measurements")
	}
	m, cmd = update(m, oldTick)
	if cmd != nil || visibleProxyReading(t, m, queuedID) != widget.IconTest {
		t.Fatal("formerly active nodes still animated after group cancellation")
	}
}
