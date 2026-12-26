package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/traffic"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/rules"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func sidebarRowContaining(t *testing.T, screen, value string) int {
	t.Helper()
	for y, row := range strings.Split(screen, "\n") {
		if strings.Contains(ansi.Strip(ansi.Cut(row, 0, frame.SidebarWidth)), value) {
			return y
		}
	}
	t.Fatalf("sidebar does not contain %q:\n%s", value, sidebarText(screen))
	return -1
}

func TestSidebarRatesFollowTheGlobalTrafficStreamOnEveryPage(t *testing.T) {
	now := time.Now()
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, plain := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/plain=%t", language, plain), func(t *testing.T) {
				m := headerModel("logs", 160, 45)
				m.locale, m.noColor = i18n.New(language), plain
				m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeStatus, Instance: 1, ObservedAt: now.Add(-time.Second),
					Snapshot: app.RuntimeSnapshot{State: "ready", Service: service.Status{Active: true, State: "active", PID: 42}}})
				m.acceptRuntimeEvent(app.RuntimeEvent{Source: app.RuntimeTraffic, Instance: 1, ObservedAt: now,
					Traffic: &controller.Traffic{Up: 128 << 10, Down: 4096}})
				m.layout()
				if head := headerText(m); strings.Contains(head, "●") || strings.Contains(head, m.tr("header.paused")) ||
					!strings.Contains(ansi.Strip(m.screen), m.tr("logs.display_paused")) {
					t.Fatalf("log header repeated a sidebar or footer status, or lost the paused state: %q", head)
				}
				o := m.navigationOptions()
				o.Now = now
				status := "● " + m.tr("dashboard.status.running")
				for _, page := range prefs.StartPages() {
					o.Page = page
					screen, targets, _ := renderDashboard(o)
					rows := strings.Split(screen, "\n")
					y := sidebarRowContaining(t, screen, status)
					wantX := (frame.SidebarWidth - ansi.StringWidth(status) + 1) / 2
					if x := strings.Index(ansi.Strip(rows[y]), status); x != wantX {
						t.Fatalf("%s: sidebar status at x=%d, want %d", page, x, wantX)
					}
					for i, want := range []string{"  ↑   128.0  KiB/s  ", "  ↓     4.0  KiB/s  "} {
						row := ansi.Strip(ansi.Cut(rows[y-3+i], 0, frame.SidebarWidth))
						if row != want {
							t.Fatalf("%s: sidebar rate %q, want %q", page, row, want)
						}
					}
					for _, hit := range targets {
						if layout.Overlap(hit, layout.Region{Y: y - 3, W: frame.SidebarWidth, H: 4}) {
							t.Fatalf("read-only footer acquired an interaction target: %+v", hit)
						}
					}
				}
			})
		}
	}
}

func TestSidebarRatesDistinguishIdleFromMissingAndStaleTraffic(t *testing.T) {
	now := time.Now()
	s := service.Status{Active: true, State: "active", PID: 42, StartTimestampMonotonic: 123}
	o := dashboardOptions{Width: 120, Height: 32, Page: "settings", Now: now, Snapshot: app.Snapshot{Installed: true, Service: s},
		RuntimeReceived: true, Runtime: app.RuntimeSnapshot{State: "ready", Service: s, Traffic: &controller.Traffic{}},
		TrafficHistory: []traffic.Point{{At: now, Valid: true}}}
	for _, tc := range []struct {
		name, want string
		change     func(*dashboardOptions)
	}{
		{"measured idle", "0 B/s", func(*dashboardOptions) {}},
		{"rounded unit boundary", "1024.0 KiB/s", func(o *dashboardOptions) {
			const rate = (1 << 20) - 1
			o.TrafficHistory = []traffic.Point{{At: now, Up: rate, Down: rate, Valid: true}}
		}},
		{"next unit", "1.0 MiB/s", func(o *dashboardOptions) {
			const rate = 1 << 20
			o.TrafficHistory = []traffic.Point{{At: now, Up: rate, Down: rate, Valid: true}}
		}},
		{"no sample", "—", func(o *dashboardOptions) { o.TrafficHistory = nil }},
		{"stale sample", "—", func(o *dashboardOptions) { o.Now = now.Add(traffic.MaxGap + time.Second) }},
		{"new process", "—", func(o *dashboardOptions) { o.Snapshot.Service.PID++ }},
		{"reused pid", "—", func(o *dashboardOptions) { o.Snapshot.Service.StartTimestampMonotonic++ }},
		{"traffic stream failure", "—", func(o *dashboardOptions) { o.Runtime.TrafficError = "stream closed" }},
		{"monitor unavailable", "—", func(o *dashboardOptions) { o.Runtime.State = "unavailable" }},
		{"other endpoint failure", "0 B/s", func(o *dashboardOptions) { o.Runtime.MemoryError = "unavailable" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opt := o
			tc.change(&opt)
			screen, _, _ := renderDashboard(opt)
			rows := strings.Split(screen, "\n")
			y := sidebarRowContaining(t, screen, "● Running")
			view := uv.NewScreenBuffer(opt.Width, opt.Height)
			uv.NewStyledString(screen).Draw(view, view.Bounds())
			for i, arrow := range []string{"↑", "↓"} {
				r := y - 3 + i
				row := ansi.Strip(ansi.Cut(rows[r], 0, frame.SidebarWidth))
				number, unit, _ := strings.Cut(tc.want, " ")
				want := fmt.Sprintf("  %s  %6s  %-5s  ", arrow, number, unit)
				if row != want {
					t.Fatalf("rate row %q, want %q", row, want)
				}
				numberX := 11 - ansi.StringWidth(number)
				color := theme.Foreground
				if tc.want == "0 B/s" {
					color = theme.Muted
				}
				expectThemeColor(t, "rate number", view.CellAt(numberX, r).Style.Fg, color)
				if unit != "" {
					expectThemeColor(t, "rate unit", view.CellAt(13, r).Style.Fg, color)
				}
			}
		})
	}
}

func TestSidebarCoreStatusKeepsCompleteStateLabels(t *testing.T) {
	for _, tc := range []struct {
		name, state, action, symbol, label string
		installed, active, unavailable     bool
		err                                string
	}{
		{name: "running", state: "active", installed: true, active: true, symbol: "●", label: "Running"},
		{name: "stopped", state: "inactive", installed: true, symbol: "○", label: "Stopped"},
		{name: "starting", state: "activating", installed: true, symbol: "◌", label: "Starting"},
		{name: "stopping", state: "active", installed: true, active: true, action: "stop", symbol: "◌", label: "Stopping"},
		{name: "failed", state: "failed", installed: true, symbol: "!", label: "Failed"},
		{name: "unknown", state: "unknown", installed: true, symbol: "?", label: "Unknown"},
		{name: "unavailable", state: "unknown", installed: true, err: "fixture unavailable", symbol: "!", label: "Unknown"},
		{name: "unsupported", state: "unsupported", installed: true, symbol: "!", label: "Unavailable"},
		{name: "not installed", symbol: "−", label: "Not installed"},
		{name: "initial observation", unavailable: true, symbol: "?", label: "Unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := dashboardOptions{Width: 120, Height: 32, Page: "profiles", Locale: i18n.New(i18n.English),
				Snapshot:   app.Snapshot{Installed: tc.installed, ServiceError: tc.err, Service: service.Status{State: tc.state, Active: tc.active}},
				CoreAction: tc.action, StateUnavailable: tc.unavailable}
			screen, targets, _ := renderDashboard(o)
			y := sidebarRowContaining(t, screen, tc.label)
			row := strings.TrimSpace(ansi.Strip(ansi.Cut(strings.Split(screen, "\n")[y], 0, frame.SidebarWidth)))
			if y != o.Height-3 || row != tc.symbol+" "+tc.label || (tc.name == "running") != strings.Contains(sidebarText(screen), "↓") {
				t.Fatalf("unexpected state or traffic visibility: row=%d %q", y, row)
			}
			assertCanvas(t, screen, o.Width, o.Height)
			assertRegions(t, targets, o.Width, o.Height)
		})
	}
}

func TestSidebarRatesYieldToNavigation(t *testing.T) {
	for _, hideHints := range []bool{false, true} {
		for height := 9; height <= 45; height++ {
			o := dashboardOptions{Width: 120, Height: height, HideKeyHints: hideHints, Page: "profiles", Snapshot: app.Snapshot{Installed: true,
				Service: service.Status{State: "active", Active: true, PID: 42}}}
			screen, targets, _ := renderDashboard(o)
			y := sidebarRowContaining(t, screen, "● Running")
			visible := visibleSidebarTargets(targets)
			last := visible[len(visible)-1]
			bottom := dashboardContentBottom(o)
			if bottom >= 9 && len(visible) != len(prefs.StartPages()) || last.Y+last.H > y {
				t.Fatalf("height %d: footer displaced navigation", height)
			}
			wantRates := bottom >= 11
			if (strings.Count(sidebarText(screen), "—") == 2) != wantRates {
				t.Fatalf("height %d: unexpected footer rows:\n%s", height, sidebarText(screen))
			}
			if wantRates {
				up := sidebarRowContaining(t, screen, "↑")
				down := sidebarRowContaining(t, screen, "↓")
				if up < last.Y+last.H || down != up+1 || down >= y {
					t.Fatalf("height %d: rates overlap navigation or status:\n%s", height, sidebarText(screen))
				}
			}
			o.Snapshot.Service = service.Status{State: "inactive"}
			stopped, _, _ := renderDashboard(o)
			if sidebarRowContaining(t, stopped, "○ Stopped") != y || strings.Contains(sidebarText(stopped), "—") {
				t.Fatalf("height %d: stopping moved the status or retained rates:\n%s", height, sidebarText(stopped))
			}
			assertCanvas(t, screen, o.Width, o.Height)
			assertRegions(t, targets, o.Width, o.Height)
		}
	}
}

func TestSidebarUptimeFollowsTheProcessWithoutTakingFocus(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m, _ := coreToggleTestModel(t, true)
			m.locale = i18n.New(language)
			m.snapshot.Service.StartedAt = time.Now().Add(-time.Hour)
			m.layout()
			hit := findTarget(t, m, layout.TooltipPrefix+"sidebar.uptime")
			if hit.Y != sidebarRowContaining(t, m.screen, "● ") || hit.W != ansi.StringWidth("● "+m.tr("dashboard.status.running")) ||
				hasAction(m.focusTargets(), hit.ID) || strings.Contains(sidebarText(m.screen), "01:") {
				t.Fatalf("unexpected uptime target: %+v", hit)
			}
			focus := m.focus
			m, _ = update(m, tea.MouseMotionMsg{X: hit.X, Y: hit.Y})
			if m.tooltip.open != "" || m.tooltip.pointer.ID != hit.ID {
				t.Fatal("a brief hover must only arm the uptime tooltip")
			}
			delay := m.tooltip.generation
			for i := 2; i <= 3; i++ {
				// Refresh once before the delay expires, then with the tooltip open.
				m.snapshot.Service.StartedAt = time.Now().Add(-time.Duration(i) * time.Hour)
				m.layout()
				if i == 2 {
					m, _ = update(m, delay)
				}
				prefix := m.tr("dashboard.core.uptime", fmt.Sprintf("%02d:", i))
				if m.tooltip.open != hit.ID || m.focus != focus || layout.Overlap(hit, m.tooltip.bounds) ||
					!strings.Contains(sidebarText(m.screen), prefix) {
					t.Fatalf("stationary pointer lost the live clock or focus:\n%s", sidebarText(m.screen))
				}
			}
			m, _ = update(m, tea.MouseClickMsg{X: hit.X, Y: hit.Y, Button: tea.MouseLeft})
			if m.tooltip.open != "" || m.focus != focus || m.busy || m.form != "" {
				t.Fatal("the read-only status accepted a service action or changed focus")
			}
			m, _ = update(m, tea.MouseMotionMsg{X: hit.X, Y: hit.Y})
			m, _ = update(m, m.tooltip.generation)
			m.snapshot.Service = service.Status{State: "inactive"}
			m.layout()
			if m.tooltip.open != "" || hasAction(m.targets, hit.ID) || m.tooltip.bounds.W != 0 {
				t.Fatal("stopping left a live uptime tooltip")
			}
		})
	}
}

func TestSidebarUptimeDoesNotCoverRates(t *testing.T) {
	for _, height := range []int{12, 27, 28, 29, 45} {
		for _, plain := range []bool{false, true} {
			m, _ := coreToggleTestModel(t, true)
			m.height, m.noColor = height, plain
			m.snapshot.Service.StartedAt = time.Now().Add(-time.Hour)
			m.layout()
			hit := findTarget(t, m, layout.TooltipPrefix+"sidebar.uptime")
			up := sidebarRowContaining(t, m.screen, "↑")
			m, _ = update(m, tea.MouseMotionMsg{X: hit.X, Y: hit.Y})
			m, _ = update(m, m.tooltip.generation)
			if m.tooltip.bounds.W == 0 || layout.Overlap(m.tooltip.bounds, layout.Region{Y: up, W: frame.SidebarWidth, H: 2}) {
				t.Fatalf("height %d, plain %t: uptime should leave both rates visible:\n%s", height, plain, sidebarText(m.screen))
			}
		}
	}
}

func TestSidebarUptimeRequiresConfirmedProcess(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name   string
		change func(*dashboardOptions)
	}{
		{"missing pid", func(o *dashboardOptions) { o.Snapshot.Service.PID = 0 }},
		{"missing timestamp", func(o *dashboardOptions) { o.Snapshot.Service.StartedAt = time.Time{} }},
		{"future timestamp", func(o *dashboardOptions) { o.Snapshot.Service.StartedAt = now.Add(time.Second) }},
		{"service error", func(o *dashboardOptions) { o.Snapshot.ServiceError = "unavailable" }},
		{"pending", func(o *dashboardOptions) { o.CoreAction = "restart" }},
		{"stale", func(o *dashboardOptions) { o.StateUnavailable = true }},
		{"editing", func(o *dashboardOptions) { o.EditingInput = true }},
		{"overlay", func(o *dashboardOptions) { o.OverlayOwnsKeys = true }},
		{"compact", func(o *dashboardOptions) { o.Width = 114 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := dashboardOptions{Width: 120, Height: 27, Page: "logs", Now: now, Snapshot: app.Snapshot{Installed: true,
				Service: service.Status{State: "active", Active: true, PID: 42, StartedAt: now.Add(-time.Hour)}}}
			tc.change(&o)
			_, targets, _ := renderDashboard(o)
			if hasAction(targets, layout.TooltipPrefix+"sidebar.uptime") {
				t.Fatal("unexpected sidebar uptime hover")
			}
		})
	}
}

func TestPopupNavigationDoesNotDuplicateCompactHeaderCoreStatus(t *testing.T) {
	now := time.Now()
	for _, height := range []int{9, 24, 45} {
		o := dashboardOptions{Width: 80, Height: height, Page: "profiles", SidebarOpen: true, Now: now,
			Snapshot: app.Snapshot{Installed: true, Service: service.Status{State: "active", Active: true, PID: 42, StartedAt: now.Add(-time.Hour)}}}
		screen, targets, _ := renderDashboard(o)
		if count := strings.Count(ansi.Strip(screen), "● Running"); count != 1 {
			t.Fatalf("80x%d rendered %d compact header badges", height, count)
		}
		if strings.Contains(ansi.Strip(screen), "01:00:00") {
			t.Fatal("compact header or popup showed fixed-sidebar uptime")
		}
		assertCanvas(t, screen, o.Width, o.Height)
		assertRegions(t, targets, o.Width, o.Height)
	}
}

func TestCoreStatusMovesAcrossSidebarBreakpointWithoutResettingBody(t *testing.T) {
	m := headerModel("rules", 120, 24)
	m.rules.Active = true
	m.rules.Source = rules.SourceOf(m.snapshot)
	m.rules.Snapshot.Rules = nil
	for index := range 60 {
		m.rules.Snapshot.Rules = append(m.rules.Snapshot.Rules, controller.Rule{Index: index, Type: "Domain", Payload: fmt.Sprintf("r%d.invalid", index), Proxy: "DIRECT", Size: -1})
	}
	m.rules.SelectedIndex = 20
	m.rules.Selected = rules.Identity(m.rules.Snapshot.Rules[20])
	m.focus, m.scroll = "rule.20", 15
	m.layout()
	before := m.scroll
	if before == 0 || !hasAction(m.targets, m.focus) {
		t.Fatal("fixture did not start in a scrolled body with a visible focus")
	}
	for _, width := range []int{114, 115, 160, 114, 120} {
		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 24})
		if m.focus != "rule.20" || m.scroll != before || m.sidebarOpen {
			t.Fatalf("width %d moved body state: focus=%s scroll=%d open=%v", width, m.focus, m.scroll, m.sidebarOpen)
		}
		if frame.SidebarVisible(width, m.height) {
			sidebarRowContaining(t, m.screen, "● Running")
			if strings.Contains(headerText(m), "● Running") {
				t.Fatal("expanding sidebar retained the title badge")
			}
		} else if !strings.Contains(headerText(m), "● Running") {
			t.Fatal("folding sidebar hid the global core state")
		}
		assertScreen(t, m, width, 24)
	}
}
