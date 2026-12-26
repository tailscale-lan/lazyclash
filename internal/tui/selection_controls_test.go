package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestOverviewModeSegmentsStayCenteredWhenWrapped(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, plain := range []bool{false, true} {
			for _, width := range []int{20, 40, 60, 160} {
				t.Run(fmt.Sprintf("%s/plain=%t/width=%d", language, plain, width), func(t *testing.T) {
					o := dashboardOptions{Locale: i18n.New(language), Snapshot: settingsTestSnapshot(), Height: 32, Monochrome: plain, Focus: "mode.global"}
					modeIDs := []string{"mode.rule", "mode.global", "mode.direct"}
					check := func(block layout.Block) {
						t.Helper()
						body := strings.Join(block.Lines, "\n")
						assertRegions(t, block.Targets, width, len(block.Lines))
						var previous layout.Region
						var rowStart int
						checkMargin := func(end int) {
							t.Helper()
							if right := width - end; max(rowStart-right, right-rowStart) > 1 {
								t.Fatalf("mode row has uneven left/right margins: %d/%d", rowStart, right)
							}
						}
						for i, id := range modeIDs {
							var current layout.Region
							for _, hit := range block.Targets {
								if hit.ID == id {
									current = hit
									break
								}
							}
							if current.ID == "" {
								t.Fatalf("choice %s has no hit region", id)
							}
							painted := settingsPaintedTarget(t, body, block.Targets, id)
							label := o.Locale.T("dashboard." + id)
							selected := id == "mode.rule"
							marker := " "
							if id == o.Focus {
								marker = "›"
							} else if plain && selected {
								marker = "*"
							}
							if ansi.Cut(painted, 0, 1) != marker || strings.TrimSpace(ansi.Cut(painted, 1, current.W)) != label || current.H != 1 {
								t.Fatalf("segment face does not match its hit region: %q / %+v", painted, current)
							}
							if previous.ID != "" && (current.W != previous.W || current.Y == previous.Y && current.X != previous.X+previous.W) {
								t.Fatalf("segments should be equal and contiguous: %+v / %+v", previous, current)
							}
							if i == 0 || current.Y != previous.Y {
								if i > 0 {
									checkMargin(previous.X + previous.W)
								}
								rowStart = current.X
							}
							previous = current
						}
						checkMargin(previous.X + previous.W)
						assertCanvas(t, body, width, len(block.Lines))
					}
					check(overviewFrame(o).Card("overview.card.dashboard.control.routingMode", width))
				})
			}
		}
	}
}

func TestOverviewModeSegmentsDistinguishRunningModeFromFocus(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New(i18n.English), Snapshot: settingsTestSnapshot(), Monochrome: true, Focus: "mode.direct"}
	o.Snapshot.Mode.Desired, o.Snapshot.Mode.Actual = "rule", "global"
	for _, tc := range []struct {
		active bool
		want   string
	}{{true, "mode.global"}, {false, "mode.rule"}} {
		o.Snapshot.Service.Active = tc.active
		card := overviewFrame(o).Card("overview.card.dashboard.control.routingMode", 80)
		body := strings.Join(card.Lines, "\n")
		for _, id := range []string{"mode.rule", "mode.global", "mode.direct"} {
			face := strings.TrimSpace(settingsPaintedTarget(t, body, card.Targets, id))
			if strings.HasPrefix(face, "*") != (id == tc.want) || strings.HasPrefix(face, "›") != (id == o.Focus) {
				t.Fatalf("service active=%t: incorrect mode selection or focus on %s: %q", tc.active, id, face)
			}
		}
	}
}

func TestRoutingModeSelectionUsesTheSameObservationOnBothPages(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, tc := range []struct {
			name, actual, modeError, apiError, serviceError, selected string
			active                                                    bool
		}{
			{name: "running", active: true, actual: "global", selected: "global"},
			{name: "stopped", actual: "global", selected: "rule"},
			{name: "unobserved", active: true, selected: "rule"},
			{name: "invalid", active: true, actual: "unknown-mode", selected: "rule"},
			{name: "mode error", active: true, actual: "global", modeError: "read failed", selected: "rule"},
			{name: "API error", active: true, actual: "global", apiError: "read failed", selected: "rule"},
			{name: "status error", active: true, actual: "global", serviceError: "read failed", selected: "rule"},
		} {
			t.Run(language+"/"+tc.name, func(t *testing.T) {
				m, _ := proxiesModel(t, 160, 40)
				m.locale, m.noColor, m.focus = i18n.New(language), true, "mode.direct"
				s := &m.snapshot
				s.Mode.Desired, s.Mode.Actual, s.Service.Active = "rule", tc.actual, tc.active
				s.Mode.Error, s.APIError, s.ServiceError = tc.modeError, tc.apiError, tc.serviceError
				overview := overviewFrame(m.navigationOptions()).Card("overview.card.dashboard.control.routingMode", 80)
				proxy := m.proxyFrame().ModeControl().Layout(80)
				label := m.tr("dashboard.mode." + tc.selected)
				widest := 0
				for _, mode := range []string{"rule", "global", "direct"} {
					widest = max(widest, ansi.StringWidth(m.tr("dashboard.mode."+mode)))
				}
				want := "* " + strings.Repeat(" ", (widest-ansi.StringWidth(label))/2) + label
				for _, block := range []layout.Block{overview, proxy} {
					if !strings.Contains(ansi.Strip(strings.Join(block.Lines, "\n")), want) {
						t.Fatalf("missing selected mode %q in %v", want, block.Lines)
					}
				}
				route := ansi.Strip(strings.Join(overview.Lines, "\n"))
				for _, label := range []string{m.tr("dashboard.control.savedMode", ""), m.tr("dashboard.control.runningMode", ""), m.tr("diagnostic.snapshot.modeDrift")} {
					if strings.Contains(route, strings.TrimSpace(label)) {
						t.Fatalf("overview repeated mode information %q:\n%s", label, route)
					}
				}
				if tc.name == "running" {
					body, _ := bodyText(m.proxyBlock(120))
					for _, want := range []string{m.tr("dashboard.control.savedMode", m.tr("dashboard.mode.rule")), m.tr("dashboard.control.runningMode", m.tr("dashboard.mode.global"))} {
						if !strings.Contains(ansi.Strip(body), want) {
							t.Fatalf("mode mismatch omitted %q", want)
						}
					}
				}
			})
		}
	}
}

func TestProxySegmentsReserveTitleAndKeepActionGap(t *testing.T) {
	m, _ := proxyDirectModel(t, 80)
	m.height = 24
	directionCleanup(t, &m)
	m.switchGlyphs = switchGlyphs{left: true, right: true}
	m.locale = i18n.New(i18n.Chinese)
	for _, width := range []int{80, 120, 160} {
		m.width = width
		m.layout()
		first := findTarget(t, m, "mode.rule")
		last := findTarget(t, m, "mode.direct")
		action := findTarget(t, m, "proxies.providers")
		row := strings.Split(ansi.Strip(m.screen), "\n")[first.Y]
		if width == 80 && !strings.Contains(row, "lazyClash ▎ 代理") {
			t.Fatalf("extra padding displaced the compact page title: %q", row)
		}
		if width >= 120 && first.W != 8 || first.W != last.W || last.Y != action.Y || action.X-last.X-last.W != 4 {
			t.Fatalf("unexpected proxy header at %d: %q", width, row)
		}
	}
}

func TestOverviewSegmentsHoverAndFocusStayIndependent(t *testing.T) {
	m := ready(newOverviewPTYBackend("running").fakeBackend)
	directionCleanup(t, &m)
	m.locale, m.colorProfile, m.noColor = i18n.New(i18n.Chinese), colorprofile.TrueColor, false
	m.switchGlyphs = switchGlyphs{left: true, right: true}
	m.width, m.height, m.page, m.focus = 120, 32, "overview", "mode.direct"
	m.layout()
	selected, other := findTarget(t, m, "mode.rule"), findTarget(t, m, "mode.global")
	if selected.W != 8 || other.X != selected.X+8 {
		t.Fatal("overview should use the 24-cell rail")
	}
	m, _ = update(m, tea.MouseMotionMsg{X: other.X + 1, Y: other.Y})
	cells := themeViewCells(m)
	expectThemeColor(t, "running mode", cells.CellAt(selected.X+2, selected.Y).Style.Bg, theme.PrimaryButtonBackground)
	expectThemeColor(t, "hovered mode", cells.CellAt(other.X+2, other.Y).Style.Bg, theme.ButtonHoverBackground)
	expectThemeColor(t, "hovered label", cells.CellAt(other.X+2, other.Y).Style.Fg, theme.Foreground)
	if m.focus != "mode.direct" || findTarget(t, m, other.ID) != other || m.snapshot.Mode.Actual != "rule" {
		t.Fatal("hover changed the focus, hit region or routing mode")
	}
}

func TestConnectionSegmentsPreserveFieldAndSortSpace(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{})
	m.colorProfile, m.noColor = colorprofile.TrueColor, false
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		m.locale = i18n.New(lang)
		for width := 20; width <= 140; width++ {
			m.switchGlyphs = switchGlyphs{}
			square, _ := m.connectionView().SearchBar(width)
			m.switchGlyphs = switchGlyphs{left: true, right: true}
			after, _ := m.connectionView().SearchBar(width)
			before := after
			control := m.connectionView().Tabs()
			control.Size = widget.SegmentedCompact
			before.Scope = control.Layout(width)
			beforeWidth, beforeOffset := before.SearchGeometry(width)
			field, offset := after.SearchGeometry(width)
			if w, x := square.SearchGeometry(width); field != w || offset != x {
				t.Fatalf("glyph detection moved the field at %s/%d", lang, width)
			}
			if field != beforeWidth || (offset == 0) != (beforeOffset == 0) || before.Rows(width) != after.Rows(width) {
				t.Fatalf("padding displaced the field or sorting action at %s/%d", lang, width)
			}
			if width == 140 && widget.SearchControlWidth(after.Scope) != widget.SearchControlWidth(before.Scope)+4 {
				t.Fatal("the two segments should use spare space on wide screens")
			}
		}
	}
}

func TestProxyAndConnectionSegmentsBrowseBeforeApplying(t *testing.T) {
	m, backend := proxiesModel(t, 80, 24)
	m.focus = "mode.rule"
	m, _ = update(m, special(tea.KeyRight))
	if m.focus != "mode.global" || m.snapshot.Mode.Actual != "rule" || backend.modes != 0 || m.busy {
		t.Fatal("browsing mode segments changed the running mode")
	}
	m, cmd := update(m, special(tea.KeyEnter))
	if cmd == nil || !m.busy {
		t.Fatal("Enter did not request the focused routing mode")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if m.snapshot.Mode.Actual != "global" || backend.modes != 1 {
		t.Fatal("the focused mode was not applied exactly once")
	}

	m, _ = archiveFixture(t, &fakeBackend{})
	m.focus = "conn.active"
	m.connections.Search.SetValue("example")
	m, _ = update(m, special(tea.KeyLeft))
	if m.focus != "conn.closed" || m.connections.ClosedView {
		t.Fatal("browsing connection segments changed the view before activation")
	}
	m, _ = update(m, special(tea.KeySpace))
	if !m.connections.ClosedView {
		t.Fatal("Space did not open the focused connection view")
	}
	m, _ = update(m, key("v"))
	if m.connections.ClosedView || m.focus != "conn.active" || m.connections.Search.Value() != "example" {
		t.Fatal("v did not return to the filtered active view")
	}
}

func TestBusyModeControlsKeepSelectionWithoutHitRegions(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New(i18n.English), Snapshot: settingsTestSnapshot(), Busy: true, Monochrome: true}
	overview := overviewFrame(o).Card("overview.card.dashboard.control.routingMode", 80)
	if len(overview.Targets) != 0 || strings.Count(ansi.Strip(strings.Join(overview.Lines, "\n")), "*") != 1 {
		t.Fatal("busy overview mode controls lost their saved selection or retained actionable targets")
	}
	m, _ := proxiesModel(t, 160, 40)
	m.noColor, m.busy = true, true
	block := m.proxyFrame().ModeControl().Layout(80)
	if len(block.Targets) != 0 || strings.Count(ansi.Strip(strings.Join(block.Lines, "\n")), "*") != 1 {
		t.Fatal("busy proxy mode controls lost their saved selection or retained actionable targets")
	}
}

func TestNarrowRulesFiltersKeepEveryLabelAndStableHitRegions(t *testing.T) {
	filters := []struct{ id, label string }{
		{"rules.case", "Aa"}, {"rules.word", "ab"}, {"rules.regex", ".*"},
	}
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{34, 40} {
			for _, plain := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/width=%d/plain=%t", language, width, plain), func(t *testing.T) {
					m := longRedesignedRules(t, width, 32)
					m.locale, m.noColor = i18n.New(language), plain
					m.layout()
					baseline := make(map[string]layout.Region)
					for _, filter := range filters {
						baseline[filter.id] = findTarget(t, m, filter.id)
					}
					for _, selected := range []bool{false, true} {
						m.rules.CaseSensitive, m.rules.WholeWord, m.rules.Regex = selected, selected, selected
						for _, focused := range filters {
							m.focus, m.hover = focused.id, focused.id
							m.layout()
							for _, filter := range filters {
								hit := findTarget(t, m, filter.id)
								if hit != baseline[filter.id] {
									t.Fatalf("selection or focus moved %s: %+v to %+v", filter.id, baseline[filter.id], hit)
								}
								painted := settingsPaintedTarget(t, m.screen, m.targets, filter.id)
								if !strings.Contains(painted, filter.label) {
									t.Fatalf("visible filter %s lost label %q: %q", filter.id, filter.label, painted)
								}
							}
							assertScreen(t, m, width, 32)
						}
					}
				})
			}
		}
	}
}
