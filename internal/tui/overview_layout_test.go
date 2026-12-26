package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestOverviewRouteAndIPFocusIndependently(t *testing.T) {
	m := themeSample("overview-running")
	m.width, m.height, m.snapshot.MixedPort = 160, 45, 7890
	for _, tc := range []struct{ card, action string }{
		{"overview.card.dashboard.control.routingMode", "card.proxies"},
		{"overview.card.dashboard.overview.ipInfo", "ip.refresh"},
	} {
		m.focus = tc.card
		m.revealContentFocus()
		m.layout()
		assertOverviewCardPerimeters(t, m, tc.card)
		g := dashboardGeometry(m.navigationOptions())
		screen := themeViewCells(m)
		for _, card := range m.overviewCards() {
			if card.ID == "overview.card.dashboard.overview.ipInfo" {
				y := g.Y + card.Y - m.scroll - 1
				for x := g.X; x < g.X+g.Width; x++ {
					expectThemeColor(t, "route/IP row gap", screen.CellAt(x, y).Style.Bg, theme.Background)
				}
			}
		}
		if !m.contentNavigationKey(special(tea.KeyEnter)) || m.focus != tc.action {
			t.Fatalf("entering %s focused %s, want %s", tc.card, m.focus, tc.action)
		}
	}
}

func TestOverviewOutlineFollowsCardFocusWithoutMovingContents(t *testing.T) {
	for _, size := range []struct{ width, height, scroll int }{{160, 45, 0}, {80, 24, 0}, {40, 16, 0}, {80, 12, 1}} {
		t.Run(fmt.Sprintf("%dx%d/scroll%d", size.width, size.height, size.scroll), func(t *testing.T) {
			m := themeSample("overview-running")
			m.width, m.height, m.scroll = size.width, size.height, size.scroll
			m.focus = "nav.overview"
			m.layout()
			o := m.navigationOptions()
			baseline := overviewFrame(o).Page(dashboardBodyWidth(o))
			assertOverviewCardPerimeters(t, m, "")
			if size.scroll > 0 && m.scroll != size.scroll {
				t.Fatal("fixture did not leave the core card partially scrolled")
			}
			assertGeometry := func() {
				t.Helper()
				o := m.navigationOptions()
				current := overviewFrame(o).Page(dashboardBodyWidth(o))
				if !slices.Equal(baseline.Cards, current.Cards) || !slices.Equal(baseline.Targets, current.Targets) {
					t.Fatal("card focus changed semantic card or action geometry")
				}
			}
			m.focus = "overview.card.dashboard.control.core"
			m.layout()
			assertOverviewCardPerimeters(t, m, m.focus)
			assertGeometry()
			m, _ = update(m, special(tea.KeyEnter))
			if m.focus != "core.manage" || m.wizard.Open || m.busy {
				t.Fatal("entering the core controls did not safely focus Manage")
			}
			assertOverviewCardPerimeters(t, m, "")
			assertGeometry()
			m.returnToNavigation()
			m.layout()
			assertOverviewCardPerimeters(t, m, "")
			assertGeometry()
		})
	}
}

func assertOverviewCardPerimeters(t *testing.T, m Model, focused string) {
	t.Helper()
	g := dashboardGeometry(m.navigationOptions())
	rows := strings.Split(m.screen, "\n")
	checked := 0
	for _, card := range m.overviewCards() {
		for row := 0; row < card.H; row++ {
			y := g.Y + card.Y + row - m.scroll
			if y < g.Y || y >= g.Y+g.Height {
				continue
			}
			x := g.X + card.X
			check := func(x, width int, expected string) {
				t.Helper()
				actual := ansi.Strip(ansi.Cut(rows[y], x, x+width))
				if actual != expected {
					t.Fatalf("card %s perimeter (%d,%d): got %q, want %q", card.ID, x, y, actual, expected)
				}
				checked++
			}
			if row == 0 || row == card.H-1 {
				border := strings.Repeat(" ", card.W)
				if card.ID == focused {
					left, right := "┌", "┐"
					if row == card.H-1 {
						left, right = "└", "┘"
					}
					border = left + strings.Repeat("─", card.W-2) + right
				}
				check(x, card.W, border)
			} else {
				border := " "
				if card.ID == focused {
					border = "│"
				}
				check(x, 1, border)
				check(x+card.W-1, 1, border)
			}
		}
	}
	if checked == 0 {
		t.Fatal("fixture did not expose any card perimeter")
	}
}

func TestOverviewSubscriptionShowsAppliedCardMetadata(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m := profilesPreview(false)
			m.locale = i18n.New(language)
			m.snapshot.Applied, m.snapshot.ProfilePending = "Travel", false
			info := &m.snapshot.ProfileDetails[3]
			info.Kind, info.Origin, info.Description = "remote", "travel.example", "Business trips"
			now := time.Now()
			info.UpdatedAt = now.Add(-40 * 24 * time.Hour)
			expiry := now.AddDate(0, 1, 0)
			info.Quota = &profile.Quota{TotalBytes: 100, UsedBytes: 25, ExpiresAt: expiry.Unix()}
			for _, width := range []int{25, 32, 56} {
				block := overviewFrame(m.navigationOptions()).Card("overview.card.dashboard.profile.title", width)
				card := ansi.Strip(strings.Join(block.Lines, "\n"))
				profile := ansi.Strip(strings.Join(m.profileView().Card(2, width).Lines, "\n"))
				want := []string{info.Name, m.tr("profiles.updated_days", 40), "25 B / 100 B", "━", "─"}
				if width >= 32 {
					want = append(want, info.Description, expiry.Format(time.DateOnly))
					label := m.tr("profiles.expires_short", expiry.Format(time.DateOnly))
					if strings.Contains(card, label) || strings.Contains(profile, label) ||
						strings.Contains(profile, "%") {
						t.Errorf("unexpected expiry label or usage percentage:\noverview:\n%s\nprofiles:\n%s", card, profile)
					}
				} else if strings.Contains(card, expiry.Format(time.DateOnly)) {
					t.Errorf("width %d: date displaced the usage and quota:\n%s", width, card)
				}
				for _, field := range want {
					if !strings.Contains(card, field) || !strings.Contains(profile, field) {
						t.Errorf("width %d: missing shared field %q:\noverview:\n%s\nprofiles:\n%s", width, field, card, profile)
					}
				}
				if strings.Contains(card, "25 B / 100 B (25.0%)") != (width == 56) {
					t.Errorf("width %d: should reserve space for the date before adding the percentage:\n%s", width, card)
				}
				if !strings.HasPrefix(ansi.Strip(block.Lines[1]), "  "+m.tr("dashboard.profile.active")) ||
					!strings.HasPrefix(ansi.Strip(block.Lines[3]), "  "+info.Name) || strings.Count(card, info.Name) != 1 ||
					len(block.Targets) != 2 || block.Targets[0].ID != "card.profiles" {
					t.Fatalf("width %d: incorrect overview heading or navigation: %s\n%+v", width, card, block.Targets)
				}
				hit := block.Targets[1]
				line := ansi.Strip(block.Lines[hit.Y])
				if hit.Y != 3 || hit.ID != overview.ProfileRefreshID || hit.Tooltip.MessageKey != "profiles.update" || hit.X+hit.W != width-2 ||
					!strings.HasSuffix(strings.TrimSpace(line), m.tr("profiles.updated_days", 40)+"  ↻") ||
					strings.TrimSpace(ansi.Cut(line, hit.X, hit.X+hit.W)) != "↻" {
					t.Errorf("width %d: incorrect subscription refresh control: %q %+v", width, line, hit)
				}
				for _, hidden := range []string{info.Origin, "Everyday", "⋯", "▌", "已用", "更新", "到期"} {
					if strings.Contains(card, hidden) {
						t.Errorf("width %d: overview unexpectedly shows %q:\n%s", width, hidden, card)
					}
				}
				for _, row := range block.Lines {
					if ansi.StringWidth(row) != width {
						t.Errorf("row does not fit width %d: %q", width, row)
					}
				}
			}

			card := func() string {
				return ansi.Strip(strings.Join(overviewFrame(m.navigationOptions()).Card("overview.card.dashboard.profile.title", 56).Lines, "\n"))
			}
			info.UpdatedAt = now
			info.Quota.TotalBytes = 0
			if view := card(); !strings.Contains(view, m.tr("profiles.just_updated")+"  ↻") ||
				!strings.Contains(view, expiry.Format(time.DateOnly)) || strings.ContainsAny(view, "%━") || strings.Contains(view, m.tr("profiles.expires_short", expiry.Format(time.DateOnly))) {
				t.Errorf("unexpected time or date-only row: %s", view)
			}
			info.Quota.ExpiresAt = now.Add(-time.Hour).Unix()
			if view := card(); !strings.Contains(view, m.tr("profiles.expired")) {
				t.Errorf("past expiry missing: %s", view)
			}
			info.Quota, info.Description = nil, ""
			for _, source := range []struct{ kind, origin, want string }{
				{"remote", "travel.example", "travel.example"},
				{"local", "/private/profile-source.yaml", m.tr("profiles.create_local")},
			} {
				info.Kind, info.Origin = source.kind, source.origin
				view := card()
				if !strings.Contains(view, source.want) || strings.Contains(view, "/private/") || strings.Contains(view, "━") || strings.Contains(view, " B / ") {
					t.Errorf("%s has incorrect source or allowance: %s", source.kind, view)
				}
			}
			m.snapshot.Applied = ""
			if view := card(); !strings.Contains(view, m.tr("dashboard.profile.unselected")) || !strings.Contains(view, m.tr("dashboard.profile.choose")) || strings.Contains(view, info.Name) {
				t.Errorf("empty selection displayed a saved subscription: %s", view)
			}
		})
	}
}

func TestOverviewCompactSubscriptionRefresh(t *testing.T) {
	m := ready(newOverviewPTYBackend("running").fakeBackend)
	defer m.stopRuntime()
	m.page, m.width, m.height = "overview", 80, 24
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.locale = i18n.New(i18n.Chinese)
	m.layout()
	nav := findTarget(t, m, "card.profiles")
	hit := findTarget(t, m, overview.ProfileRefreshID)
	row := strings.Split(ansi.Strip(m.screen), "\n")[hit.Y]
	const age = "2 小时前"
	if hit.Y != nav.Y || hit.X+hit.W != nav.X || strings.TrimSpace(ansi.Cut(row, hit.X, hit.X+hit.W)) != "↻" ||
		!strings.Contains(row, age+"  ↻") || !strings.Contains(row, m.tr("dashboard.profile.active")+"  "+m.snapshot.AppliedName) {
		t.Fatalf("compact refresh should fit beside the library link: %q, %+v, %+v", row, hit, nav)
	}
	before, _, _ := strings.Cut(row, m.snapshot.AppliedName)
	name := ansi.StringWidth(before)
	for _, x := range []int{name, hit.X - 1, hit.X, hit.X + hit.W - 1, nav.X, nav.X + nav.W - 1, nav.X + nav.W} {
		want := ""
		switch {
		case x >= hit.X && x < hit.X+hit.W:
			want = hit.ID
		case x >= nav.X && x < nav.X+nav.W:
			want = nav.ID
		}
		m, _ = update(m, tea.MouseMotionMsg{X: x, Y: hit.Y})
		if m.hover != want {
			t.Fatalf("column %d hovered %q, want %q", x, m.hover, want)
		}
		if want == "" {
			m, _ = update(m, tea.MouseClickMsg{X: x, Y: hit.Y, Button: tea.MouseLeft})
			if m.page != "overview" || m.busy {
				t.Fatalf("column %d triggered navigation or refresh", x)
			}
		}
		cells := themeViewCells(m)
		for col := name; col < nav.X+nav.W; col++ {
			cell := cells.CellAt(col, nav.Y)
			if cell.Content == "↻" {
				ink := theme.Muted
				if want == hit.ID {
					ink = theme.Accent
				}
				expectThemeColor(t, "refresh foreground", cell.Style.Fg, ink)
			}
			if cell.Width != 0 {
				expectThemeColor(t, fmt.Sprintf("hover %d, title column %d", x, col), cell.Style.Bg, theme.Panel)
			}
		}
	}
	m.focus = nav.ID
	m, _ = update(m, special(tea.KeyTab))
	if m.focus != hit.ID {
		t.Fatalf("Tab from the navigation arrow should reach refresh, got %q", m.focus)
	}
}

func TestOverviewRefreshesOnlyAppliedSubscription(t *testing.T) {
	for _, keyboard := range []bool{false, true} {
		m := profilesPreview(false)
		m.page, m.focus, m.width, m.height = "overview", "card.profiles", 160, 45
		b := m.backend.(*fakeBackend)
		var refreshed []string
		b.refresh = func(_ context.Context, name string) error {
			refreshed = append(refreshed, name)
			return nil
		}
		m.layout()
		var cmd tea.Cmd
		if keyboard {
			m, _ = update(m, special(tea.KeyTab))
			if m.focus != overview.ProfileRefreshID || !strings.Contains(m.contextHelp(), m.tr("profiles.update")) {
				t.Fatalf("Tab missed refresh: %s, %s", m.focus, m.contextHelp())
			}
			m, cmd = update(m, special(tea.KeyEnter))
		} else {
			m, cmd = clickTarget(t, m, overview.ProfileRefreshID)
		}
		if cmd == nil || !m.busy || m.activate(overview.ProfileRefreshID) != nil {
			t.Fatal("refresh should start once and ignore a second activation")
		}
		m = finishProfileJob(t, m, cmd)
		if !slices.Equal(refreshed, []string{"Everyday"}) || m.page != "overview" || m.snapshot.Applied != "Everyday" || m.busy {
			t.Fatalf("unexpected refresh result: %v, %s, %s", refreshed, m.page, m.snapshot.Applied)
		}
		m.snapshotStale = true
		if m.activate(overview.ProfileRefreshID) != nil || hasAction(m.contentTargets(), overview.ProfileRefreshID) {
			t.Fatal("stale snapshot still offers refresh")
		}
	}
}

func TestOverviewSubscriptionShowsApplicationState(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m := profilesPreview(false)
			m.locale = i18n.New(language)
			info := &m.snapshot.ProfileDetails[1]
			check := func(key string) {
				t.Helper()
				view := ansi.Strip(strings.Join(overviewFrame(m.navigationOptions()).Card("overview.card.dashboard.profile.title", 56).Lines, "\n"))
				if !strings.Contains(view, m.tr(key)) {
					t.Errorf("missing status %q: %s", m.tr(key), view)
				}
			}
			for _, fromSnapshot := range []bool{true, false} {
				m.snapshot.ProfilePending, info.Pending = fromSnapshot, !fromSnapshot
				check("profiles.refresh_failed")
			}
			m.snapshot.ProfilePending, info.Pending, info.Validated = false, false, false
			check("profiles.validation_pending")
			info.Validated, m.snapshot.ServiceError = true, "unavailable"
			check("profiles.selected_unavailable")
			m.snapshot.ServiceError, m.snapshot.ConfigReady = "", false
			check("dashboard.profile.notApplied")
		})
	}
}

func TestOverviewHeadingLinks(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, tc := range []struct{ id, title, label, page string }{
			{"core.manage", "dashboard.overview.service", "navigation.controls.manageCore", "settings"},
			{"card.profiles", "dashboard.profile.active", "navigation.controls.openProfiles", "profiles"},
			{"network.configure", "dashboard.overview.network", "dashboard.network.configure", "settings"},
			{"card.proxies", "dashboard.overview.route", "navigation.controls.openProxies", "proxies"},
		} {
			t.Run(language+"/"+tc.id, func(t *testing.T) {
				m := ready(newOverviewPTYBackend("running").fakeBackend)
				defer m.stopRuntime()
				m.locale, m.width, m.height, m.focus = i18n.New(language), 160, 45, "nav.overview"
				m.noColor, m.colorProfile = false, colorprofile.TrueColor
				m.layout()
				hit := findTarget(t, m, tc.id)
				title := m.tr(tc.title)
				row := strings.Split(ansi.Strip(m.screen), "\n")[hit.Y]
				before, _, found := strings.Cut(row, title)
				left := ansi.StringWidth(before)
				if !found || left+ansi.StringWidth(title) >= hit.X || ansi.Cut(row, hit.X, hit.X+hit.W) != " › " {
					t.Fatalf("expected a standalone arrow beside %q, got %q, %+v", title, row, hit)
				}
				checkHeading := func(arrowColor string, focused bool) {
					t.Helper()
					cells := themeViewCells(m)
					label := cells.CellAt(left, hit.Y)
					arrow := cells.CellAt(hit.X+1, hit.Y)
					expectThemeColor(t, "heading text", label.Style.Fg, theme.Foreground)
					expectThemeColor(t, "heading chevron", arrow.Style.Fg, arrowColor)
					if label.Style.Underline != uv.UnderlineNone || (arrow.Style.Underline == uv.UnderlineSingle) != focused {
						t.Fatalf("unexpected underline on label %v or arrow %v", label.Style.Underline, arrow.Style.Underline)
					}
					for _, x := range []int{left, hit.X - 1, hit.X, hit.X + 1, hit.X + hit.W - 1, hit.X + hit.W} {
						expectThemeColor(t, "heading background", cells.CellAt(x, hit.Y).Style.Bg, theme.Panel)
						for _, y := range []int{hit.Y - 1, hit.Y + 1} {
							cell := cells.CellAt(x, y)
							if cell.Content != " " {
								t.Fatalf("heading changed spacing at %d,%d: %q", x, y, cell.Content)
							}
							expectThemeColor(t, "heading spacing", cell.Style.Bg, theme.Panel)
						}
					}
				}
				for _, x := range []int{left, (left + hit.X) / 2, hit.X - 1, hit.X + hit.W} {
					m, _ = update(m, tea.MouseMotionMsg{X: x, Y: hit.Y})
					m, _ = update(m, tea.MouseClickMsg{X: x, Y: hit.Y, Button: tea.MouseLeft})
					if m.hover != "" || m.focus == tc.id || m.page != "overview" {
						t.Fatalf("column %d should be inert, hover=%q focus=%q page=%q", x, m.hover, m.focus, m.page)
					}
				}
				checkHeading(theme.Accent, false)
				for x := hit.X; x < hit.X+hit.W; x++ {
					m, _ = update(m, tea.MouseMotionMsg{X: x, Y: hit.Y})
					if m.hover != tc.id || !strings.Contains(m.contextHelp(), m.tr(tc.label)) {
						t.Fatalf("column %d: hover=%q, help=%q", x, m.hover, m.contextHelp())
					}
				}
				checkHeading(theme.ButtonAccentHoverForeground, false)
				m.hover, m.focus = "", tc.id
				m.layout()
				checkHeading(theme.Focus, true)
				if findTarget(t, m, tc.id) != hit || m.contextHelp() != m.controlActionHelp(m.tr(tc.label)) {
					t.Fatalf("focus changed geometry or lost the action hint: %s", m.contextHelp())
				}
				m, _ = update(m, tea.MouseClickMsg{X: hit.X + 1, Y: hit.Y, Button: tea.MouseLeft})
				if m.page != tc.page {
					t.Fatalf("click on the arrow opened %s, want %s", m.page, tc.page)
				}
			})
		}
	}
}

func TestOverviewSwitchHoverPreservesHeadingFocusAndBackground(t *testing.T) {
	m := ready(newOverviewPTYBackend("desktop").fakeBackend)
	defer m.stopRuntime()
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.focus, m.width, m.height = "network.configure", 124, 34
	m.layout()
	header, first := findTarget(t, m, m.focus), findTarget(t, m, "terminal.toggle")
	m, _ = update(m, tea.MouseMotionMsg{X: first.X + first.W/2, Y: first.Y})
	cells := themeViewCells(m)
	edge := cells.CellAt(header.X, header.Y+1)
	if first.Y != header.Y+2 || edge.Content != " " || m.focus != header.ID {
		t.Fatal("hovering the first switch changed the spacer or displaced the heading focus")
	}
	expectThemeColor(t, "focused arrow", cells.CellAt(header.X+1, header.Y).Style.Fg, theme.Focus)
	expectThemeColor(t, "heading gap", edge.Style.Bg, theme.Panel)
	expectThemeColor(t, "switch row", cells.CellAt(first.X-1, first.Y).Style.Bg, theme.Panel)
}
