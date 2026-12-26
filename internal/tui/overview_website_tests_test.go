package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestOverviewWebsiteSpinnerPausesOffPageAndStopsAtResult(t *testing.T) {
	fixture := newOverviewPTYBackend("running")
	backend := &fakeBackend{snapshot: fixture.snapshot, testWebsite: func(context.Context, prefs.Website) (netprobe.WebsiteResult, error) {
		return netprobe.WebsiteResult{StatusCode: 200, Duration: 73 * time.Millisecond}, nil
	}}
	m := newTestModel(t.Context(), backend, "en")
	m.busy = false
	m.adoptSnapshot(fixture.snapshot)
	m.overview.AcceptIP(m.syncIPInfo(false)().(overview.IPResult))
	m.width, m.height = 160, 48
	site := m.overview.Sites()[0]
	m.focus = overview.WebsiteActionID(site)
	m.layout()

	initialID := m.probeSpinner.ID()
	m, cmd := update(m, special(tea.KeyEnter))
	defer func() { m.overview.Stop() }()
	if cmd == nil || !m.probeSpinnerVisible() || m.probeSpinner.ID() == initialID {
		t.Fatal("starting a website request did not start the visible spinner")
	}
	if got := strings.TrimSpace(visibleLatencyLabel(t, m, "website.all")); got != widget.IconTest {
		t.Fatalf("single-site test changed the test-all icon to %q", got)
	}
	resultMsg := cmd()
	for {
		batch, ok := resultMsg.(tea.BatchMsg)
		if !ok {
			break
		}
		resultMsg = batch[0]()
	}
	probe, ok := resultMsg.(overview.WebsiteTestResult)
	if !ok {
		t.Fatalf("website test issued %T", resultMsg)
	}
	hit := findTarget(t, m, overview.WebsiteActionID(site))
	initialFrame := visibleLatencyLabel(t, m, hit.ID)
	m, cmd = update(m, m.probeSpinner.Tick())
	if cmd == nil || visibleLatencyLabel(t, m, hit.ID) == initialFrame || findTarget(t, m, hit.ID) != hit {
		t.Fatal("website spinner did not advance in its original cell")
	}

	pausedID := m.probeSpinner.ID()
	staleTick := m.probeSpinner.Tick()
	m, _ = update(m, key("2"))
	m, cmd = update(m, staleTick)
	if cmd != nil || m.probeSpinnerVisible() || !m.overview.WebsiteTestsPending() {
		t.Fatal("leaving the overview should stop rendering ticks while the request continues")
	}
	m, _ = update(m, key("1"))
	if !m.probeSpinnerVisible() || m.probeSpinner.ID() == pausedID {
		t.Fatal("returning to a pending website should resume the visible spinner")
	}
	frame := m.probeSpinner.View()
	m, _ = update(m, staleTick)
	if m.probeSpinner.View() != frame {
		t.Fatal("an old tick advanced the restarted website spinner")
	}

	m, _ = update(m, probe)
	result := findTarget(t, m, hit.ID)
	if m.probeSpinnerVisible() || visibleLatencyLabel(t, m, hit.ID) != "73 ms" ||
		result.Y != hit.Y || result.X+result.W/2 != hit.X+hit.W/2 {
		t.Fatal("website result did not stay centered under its site name")
	}
	m, cmd = update(m, m.probeSpinner.Tick())
	if cmd != nil || visibleLatencyLabel(t, m, hit.ID) != "73 ms" {
		t.Fatal("spinner kept scheduling frames after the final result")
	}
}

func TestOverviewWebsiteBatchRevealsResults(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height int
	}{{"header at bottom", 80, 24}, {"shorter than card", 40, 10}, {"already visible", 160, 48}} {
		t.Run(tc.name, func(t *testing.T) {
			backend := newOverviewPTYBackend("running")
			m := newTestModel(t.Context(), backend, "zh-Hans")
			m.busy = false
			m.adoptSnapshot(backend.snapshot)
			m.overview.AcceptIP(m.syncIPInfo(false)().(overview.IPResult))
			m.width, m.height, m.focus = tc.width, tc.height, "website.all"
			m.layout()
			var card layout.Region
			for _, region := range m.overviewCards() {
				if region.ID == "overview.card.dashboard.website.title" {
					card = region
				}
			}
			if card.H == 0 {
				t.Fatal("missing website card")
			}
			height := dashboardGeometry(m.dashboardOptions()).Height
			// Put only the header's button at the bottom of the viewport.
			if tc.width < 160 {
				for _, target := range m.contentTargets() {
					if target.ID == "website.all" {
						m.scroll = target.Y - height + 1
					}
				}
			}
			before := m.scroll
			m, cmd := update(m, special(tea.KeyEnter))
			defer m.overview.Stop()
			if cmd == nil || !m.overview.WebsiteTestsPending() || m.focus != "website.all" {
				t.Fatalf("batch did not start with stable focus: %q", m.focus)
			}
			if m.tooltip.focused("website.all").ID != "" || m.tooltip.open != "" {
				t.Fatal("the running test-all action still offers its startup tooltip")
			}
			if m.scroll > card.Y || m.scroll+height < card.Y+min(card.H, height) {
				t.Fatalf("scroll %d, viewport height %d, card at %d with height %d", m.scroll, height, card.Y, card.H)
			}
			if tc.width == 160 && before != m.scroll {
				t.Fatalf("visible card moved scroll from %d to %d", before, m.scroll)
			}
			if got := strings.TrimSpace(visibleLatencyLabel(t, m, "website.all")); got != widget.IconFocus+" "+m.probeSpinner.View() {
				t.Fatalf("batch action did not show a focused spinner: %q", got)
			}
		})
	}
}

func TestOverviewProbeButtonsAnimateAndRejectRepeatedActivation(t *testing.T) {
	m, backend := overviewWebsiteDragModel(t, 1)
	defer func() { m.overview.Stop() }()
	ip := "203.0.113.17"
	backend.lookupIPInfo = func(context.Context) (netprobe.IPInfo, error) {
		return netprobe.IPInfo{IP: ip}, nil
	}
	backend.testWebsite = func(context.Context, prefs.Website) (netprobe.WebsiteResult, error) {
		return netprobe.WebsiteResult{StatusCode: 200, Duration: 73 * time.Millisecond}, nil
	}
	m.overview.AcceptIP(m.syncIPInfo(false)().(overview.IPResult))
	m.layout()
	for _, button := range []struct{ id, icon string }{{"ip.refresh", "↻"}, {"website.all", widget.IconTest}} {
		id := button.id
		idle := findTarget(t, m, id)
		next, cmd := click(m, idle)
		m = next
		waiting := findTarget(t, m, id)
		idle.Tooltip = layout.Tooltip{}
		if cmd == nil || m.focus != id || waiting != idle || !m.probeSpinnerVisible() {
			t.Fatalf("%s lost its position or focus while starting", id)
		}
		startFrame := m.probeSpinner.View()
		wantLabel := widget.IconFocus + " " + startFrame
		restored := widget.IconFocus + " " + button.icon
		if got := strings.TrimSpace(visibleLatencyLabel(t, m, id)); got != startFrame {
			t.Fatalf("%s should show just the spinner after a click, got %q", id, got)
		}
		var duplicate tea.Cmd
		m, duplicate = click(m, waiting)
		if duplicate != nil || m.focus != id {
			t.Fatalf("%s accepted a repeated click or moved focus", id)
		}
		m, duplicate = update(m, special(tea.KeyEnter))
		if duplicate != nil || m.focus != id {
			t.Fatalf("%s accepted a repeated Enter or moved focus", id)
		}
		m, _ = update(m, m.probeSpinner.Tick())
		got := strings.TrimSpace(visibleLatencyLabel(t, m, id))
		if got == wantLabel || got != strings.Replace(wantLabel, startFrame, m.probeSpinner.View(), 1) || findTarget(t, m, id) != waiting {
			t.Fatalf("%s failed to animate in place: %q", id, got)
		}
		if id == "ip.refresh" {
			if !strings.Contains(ansi.Strip(m.screen), ip) {
				t.Fatal("refresh removed the previous IP")
			}
			ip = "203.0.113.18"
		}
		result := cmd()
		for batch, ok := result.(tea.BatchMsg); ok; batch, ok = result.(tea.BatchMsg) {
			result = batch[0]()
		}
		m, _ = update(m, result)
		if m.probeSpinnerVisible() || m.focus != id ||
			strings.TrimSpace(visibleLatencyLabel(t, m, id)) != restored {
			t.Fatalf("%s failed to restore its focused icon after completion", id)
		}
		if id == "ip.refresh" && !strings.Contains(ansi.Strip(m.screen), ip) {
			t.Fatal("refresh did not apply the new IP")
		}
	}
}

func TestWebsiteListMovesByVisibleRows(t *testing.T) {
	for _, tc := range []struct{ width, columns int }{{40, 1}, {53, 1}, {54, 2}, {80, 2}} {
		m, _ := overviewWebsiteDragModel(t, 24)
		m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: 16})
		m.activate("website.viewAll")
		m.layout()
		page := max(1, m.websiteList.viewport.Height()/2) * tc.columns
		for _, step := range []struct {
			key   rune
			index int
		}{
			{tea.KeyDown, 0}, {tea.KeyDown, tc.columns},
			{tea.KeyPgDown, tc.columns + page}, {tea.KeyPgUp, tc.columns},
			{tea.KeyUp, 0}, {tea.KeyEnd, 23}, {tea.KeyHome, 0},
		} {
			m, _ = update(m, special(step.key))
			want := overview.WebsiteActionID(m.overview.Sites()[step.index])
			if m.focus != want || !hasAction(m.targets, want) {
				t.Fatalf("width %d, %s: want visible site %d, got %q", tc.width, special(step.key), step.index, m.focus)
			}
		}
	}
}

func TestWebsiteListKeepsFocusedResultVisibleAcrossResize(t *testing.T) {
	m, _ := overviewWebsiteDragModel(t, 8)
	m.activate("website.viewAll")
	m.focusWebsiteAt(7)
	for _, size := range [][2]int{{40, 16}, {120, 32}, {160, 45}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		if m.form != "website-list" || m.focus != overview.WebsiteActionID(m.overview.Sites()[7]) || !hasAction(m.targets, m.focus) {
			t.Fatalf("resize to %v lost visible result %q", size, m.focus)
		}
	}
	m.overview.SetSites(m.overview.Sites()[:2])
	m.websiteListAction("website.back")
	m.layout()
	if m.form != "" || m.focus != "website.add" || hasAction(m.contentTargets(), "website.viewAll") {
		t.Fatal("return left an unreachable overflow action")
	}
}

func TestWebsiteHistorySharedByOverviewAndList(t *testing.T) {
	m, backend := overviewWebsiteDragModel(t, 9)
	defer func() { m.overview.Stop() }()
	m.colorProfile, m.noColor = colorprofile.TrueColor, false
	id := overview.WebsiteActionID(m.overview.Sites()[0])
	probe := func(ms int, err error) {
		backend.testWebsite = func(context.Context, prefs.Website) (netprobe.WebsiteResult, error) {
			if err != nil {
				return netprobe.WebsiteResult{}, err
			}
			return netprobe.WebsiteResult{StatusCode: 200, Duration: time.Duration(ms) * time.Millisecond}, nil
		}
		m, _ = update(m, m.testWebsites(id)())
		m.layout()
	}
	probe(499, nil)
	if findTarget(t, m, id).Tooltip.Text != "" {
		t.Fatal("a single reading should not open a history tooltip")
	}
	probe(500, nil)
	probe(0, context.DeadlineExceeded)
	probe(0, errors.New("connection failed"))
	for _, list := range []bool{false, true} {
		if list {
			m.openWebsiteList()
			m.layout()
		}
		hit := findTarget(t, m, id)
		focus := m.focus
		m, _ = update(m, tea.MouseMotionMsg{X: hit.X, Y: hit.Y})
		m, _ = update(m, m.tooltip.generation)
		screen := ansi.Strip(m.screen)
		if m.tooltip.open != id || m.focus != focus || !strings.Contains(screen, "Latency history (ms)") ||
			!strings.Contains(screen, "499  500  Timed out  Failed") || !strings.Contains(screen, "GitHub") {
			t.Fatalf("website history or site name missing (list=%t): %s", list, screen)
		}
		cells := themeViewCells(m)
		x, y := m.tooltip.bounds.X+1, m.tooltip.bounds.Y+1
		for offset, color := range map[int]string{0: theme.Success, 5: theme.WebsiteSlowLatency, 10: theme.Error, 21: theme.Error} {
			expectThemeColor(t, "website history", cells.CellAt(x+offset, y).Style.Fg, color)
		}
		if list {
			m, _ = update(m, tea.MouseClickMsg{X: hit.X, Y: hit.Y, Button: tea.MouseLeft})
			if m.tooltip.open != "" || !m.overview.WebsiteTestsPending() || findTarget(t, m, id).Tooltip.Text != "" {
				t.Fatal("clicking a reading should start a new probe and hide its history")
			}
		} else {
			m, _ = update(m, tea.MouseMotionMsg{X: 0, Y: 0})
		}
	}
}
