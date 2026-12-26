package overview

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func ipCardView(lang string) View {
	return View{Locale: i18n.New(lang), Snapshot: app.Snapshot{
		Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"},
	}}
}

func TestOverviewIPCardCentersFourFields(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		o := ipCardView(language)
		o.ipInfo.info = netprobe.IPInfo{IP: "203.0.113.17", Country: "Japan", Region: "Tokyo", City: "Tokyo",
			RiskScore: 25, RiskScoreKnown: true, Residential: true, ResidentialKnown: true, BroadcastKnown: true}
		typeValue := o.Locale.T("dashboard.ip.residential") + " · " + o.Locale.T("dashboard.ip.native")
		riskValue := "25% " + o.Locale.T("dashboard.ip.risk.neutral")
		for _, width := range []int{36, 44, 46, 67, 82} {
			card := overviewIPCard(o, width)
			assertCanvas(t, strings.Join(card.Lines, "\n"), width, 9)
			if !hasAction(card.Targets, "ip.refresh") || !strings.Contains(ansi.Strip(card.Lines[1]), o.Locale.T("dashboard.overview.ipInfo")) {
				t.Fatalf("title or refresh missing at %d", width)
			}
			inner := width - 4
			left := (inner - 1) / 2
			right := inner - 2 - left
			displayedType := layout.Crop(typeValue, right)
			displayedRisk := riskValue
			if ansi.StringWidth(riskValue) > left {
				displayedRisk = "25%"
			}
			for y, want := range map[int][2]string{
				3: {"IPv4", o.Locale.T("dashboard.ip.location")},
				4: {"203.0.113.17", "Japan · Tokyo"},
				5: {"", ""},
				6: {o.Locale.T("dashboard.ip.riskScore"), o.Locale.T("dashboard.ip.type")},
				7: {displayedRisk, displayedType},
			} {
				line := ansi.Strip(card.Lines[y])
				if ansi.Cut(line, 2+left, 4+left) != "  " {
					t.Fatalf("gutter lost at %d: %q", width, line)
				}
				for i, w := range []int{left, right} {
					x := 2 + i*(left+2)
					cell := ansi.Cut(line, x, x+w)
					if strings.TrimSpace(cell) != want[i] || want[i] != "" && strings.Index(cell, want[i]) != (w-ansi.StringWidth(want[i]))/2 {
						t.Fatalf("%s width %d, row %d column %d: %q, want centered %q", language, width, y, i, cell, want[i])
					}
				}
			}
		}
	}
}

func TestOverviewIPCardPreservesAddressAndRiskAtSmallWidths(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		o := ipCardView(language)
		for _, ip := range []string{"203.0.113.117", "2001:db8::a", "2001:db8:1020:3040:5060:7080:90ab:cdef", "ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"} {
			o.ipInfo.info = netprobe.IPInfo{IP: ip, RiskScore: 45, RiskScoreKnown: true}
			for width := 16; width <= 88; width++ {
				card := overviewIPCard(o, width)
				view := strings.Join(card.Lines, "\n")
				assertCanvas(t, view, width, len(card.Lines))
				// Read only the address column so the country beside it
				// cannot hide a lost group or a repeated character.
				inner := width - 4
				left := inner
				if inner >= 18 {
					left = (inner - 1) / 2
				}
				var address string
				for _, raw := range card.Lines {
					line := ansi.Strip(raw)
					address += strings.TrimSpace(ansi.Cut(line, 2, 2+left))
				}
				if !strings.Contains(address, ip) || !strings.Contains(ansi.Strip(view), "45") {
					t.Fatalf("width %d lost IP or risk score:\n%s", width, ansi.Strip(view))
				}
				if len(ip) <= left && !strings.Contains(ansi.Strip(view), ip) {
					t.Fatalf("width %d needlessly split %s", width, ip)
				}
			}
		}
	}
}

func TestOverviewIPCardWrapsWithinTopPair(t *testing.T) {
	o := ipCardView(i18n.Chinese)
	o.overviewCardHeight = overviewSummaryHeight
	o.ipInfo.info = netprobe.IPInfo{IP: "ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff", Country: "United States", Region: "California", City: "San Francisco", ISP: "Example ISP", ASN: "AS4294967295"}
	o.ipInfo.info.RiskScore, o.ipInfo.info.RiskScoreKnown = 45, true
	o.ipInfo.info.Residential, o.ipInfo.info.ResidentialKnown = true, true
	o.ipInfo.info.BroadcastKnown = true
	for _, width := range []int{44, 46, 66} {
		card := overviewIPCard(o, width)
		assertCanvas(t, strings.Join(card.Lines, "\n"), width, 9)
		for i, part := range []string{"ffff:ffff:ffff:ffff:", "ffff:ffff:ffff:ffff"} {
			y := 4 + i
			row := ansi.Strip(card.Lines[y])
			start := strings.Index(row, part)
			if start < 0 || !strings.Contains(row, []string{"United States", "San Francisco"}[i]) {
				t.Fatalf("width %d, row %d: misplaced IP or city %q", width, y, row)
			}
			screen := uv.NewScreenBuffer(width, 1)
			uv.NewStyledString(card.Lines[y]).Draw(screen, screen.Bounds())
			for x := start; x < start+len(part); x++ {
				style := screen.CellAt(x, 0).Style
				expectThemeColor(t, "address", style.Fg, theme.OverviewAddressColor)
				if style.Attrs&uv.AttrBold == 0 {
					t.Fatalf("address lost emphasis at %d,%d", x, y)
				}
			}
		}
		for _, v := range []string{"45", o.Locale.T("dashboard.ip.residential")} {
			if !strings.Contains(ansi.Strip(card.Lines[7]), v) {
				t.Fatalf("bottom row moved or lost %s: %q", v, card.Lines[7])
			}
		}
	}
}

func TestOverviewIPCardPartialResults(t *testing.T) {
	o := ipCardView(i18n.English)
	o.overviewCardHeight = overviewSummaryHeight
	for _, tc := range []struct {
		city                                                                string
		risk                                                                int
		riskKnown, residential, residentialKnown, broadcast, broadcastKnown bool
	}{
		{"", 0, false, false, false, false, false},
		{"Seattle", 15, true, true, true, false, true},
		{"", 0, false, false, true, true, true},
		{"東京", 80, true, false, true, true, true},
	} {
		o.ipInfo.info = netprobe.IPInfo{IP: "192.0.2.7", City: tc.city, RiskScore: tc.risk, RiskScoreKnown: tc.riskKnown,
			Residential: tc.residential, ResidentialKnown: tc.residentialKnown, Broadcast: tc.broadcast, BroadcastKnown: tc.broadcastKnown}
		body := overviewIPDetails(o, 42)
		risk := "—"
		if tc.riskKnown {
			level, _ := ipRiskLevel(o, tc.risk)
			risk = fmt.Sprintf("%d%% %s", tc.risk, level)
		}
		for _, field := range []struct {
			y, x int
			want string
		}{{1, 0, "192.0.2.7"}, {1, 22, tc.city}, {4, 0, risk}, {4, 22, layout.Crop(ipType(o, o.ipInfo.info), 20)}} {
			if field.want == "" {
				field.want = "—"
			}
			if got := strings.TrimSpace(ansi.Strip(ansi.Cut(body.Lines[field.y], field.x, field.x+20))); got != field.want {
				t.Errorf("field at %d,%d = %q, want %q", field.x, field.y, got, field.want)
			}
		}
	}
}

func TestOverviewIPCardRevealsAbbreviatedDetailsWithoutAddingControls(t *testing.T) {
	o := ipCardView(i18n.Chinese)
	o.Tooltips, o.overviewCardHeight, o.Focus = true, overviewSummaryHeight, "overview.card.dashboard.overview.ipInfo"
	info := netprobe.IPInfo{IP: "203.0.113.17", Country: "United States", Region: "California", City: "San Francisco",
		RiskScore: 25, RiskScoreKnown: true, Residential: true, ResidentialKnown: true, BroadcastKnown: true}
	o.ipInfo.info = info
	card := overviewIPCard(o, 44)
	for _, tc := range []struct {
		id, full string
		y, h     int
	}{
		{"ip.location", "United States · California · San Francisco", 4, 2},
	} {
		hit := findTarget(t, card.Targets, layout.TooltipPrefix+tc.id)
		if hit.Tooltip.Text != tc.full || hit.Y != tc.y || hit.H != tc.h || hit.Y-hit.Tooltip.AvoidAbove != 3 {
			t.Fatalf("incorrect hover for %s: %+v", tc.id, hit)
		}
	}
	if row := ansi.Strip(card.Lines[7]); !strings.Contains(row, "25") || !strings.Contains(row, o.Locale.T("dashboard.ip.residential")) {
		t.Fatalf("risk or IP type missing: %s", row)
	}
	if stops := overviewFocusRegions(nil, card.Targets); len(stops) != 1 || stops[0].ID != "ip.refresh" {
		t.Fatalf("read-only details gained focus: %+v", stops)
	}
	if targets := overviewIPCard(o, 100).Targets; len(targets) != 1 || targets[0].ID != "ip.refresh" {
		t.Fatalf("full details should need no hover: %+v", targets)
	}
	o.Busy = true
	if o.HasControls(90) {
		t.Fatal("card advertises controls while only read-only details remain")
	}
}

func TestOverviewIPRiskShowsIPPureLevel(t *testing.T) {
	o := ipCardView(i18n.Chinese)
	for _, tc := range []struct {
		score        int
		level, color string
	}{
		{0, "极度纯净", theme.Success},
		{14, "极度纯净", theme.Success},
		{15, "纯净", theme.Success},
		{25, "中性", theme.WebsiteSlowLatency},
		{40, "轻度风险", theme.Warning},
		{50, "高风险", theme.Error},
		{70, "极度风险", theme.Error},
		{100, "极度风险", theme.Error},
	} {
		level, color := ipRiskLevel(o, tc.score)
		if level != tc.level || color != tc.color {
			t.Errorf("score %d = %s %s, want %s %s", tc.score, level, color, tc.level, tc.color)
		}
	}

	o.Tooltips = true
	info := netprobe.IPInfo{RiskScore: 2, RiskScoreKnown: true}
	field := ipRisk(o, 20, info)
	if got := strings.TrimSpace(ansi.Strip(field.Lines[1])); got != "2% 极度纯净" || len(field.Targets) != 0 {
		t.Fatalf("wide risk = %q, targets %+v", got, field.Targets)
	}
	screen := uv.NewScreenBuffer(20, 1)
	uv.NewStyledString(field.Lines[1]).Draw(screen, screen.Bounds())
	expectThemeColor(t, "risk", screen.CellAt(strings.Index(ansi.Strip(field.Lines[1]), "2"), 0).Style.Fg, theme.Success)

	field = ipRisk(o, 8, info)
	if got := strings.TrimSpace(ansi.Strip(field.Lines[1])); got != "2%" {
		t.Fatalf("narrow risk = %q", got)
	}
	hit := findTarget(t, field.Targets, layout.TooltipPrefix+"ip.risk")
	if hit.Tooltip.Text != "2% 极度纯净" {
		t.Fatalf("narrow risk tooltip = %+v", hit.Tooltip)
	}
}

func TestOverviewIPHeaderShowsSuccessfulAgeOutsideRefreshTarget(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		o := View{Locale: i18n.New(lang), Now: time.Now(), Snapshot: app.Snapshot{
			Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"},
		}}
		o.ipInfo = ipState{info: netprobe.IPInfo{IP: "198.51.100.1"}, checkedAt: o.Now.Add(-3 * time.Minute)}
		updated := o.Locale.T("profiles.updated_minutes", 3)
		for _, width := range []int{66, 44, 30, 18} {
			card := overviewIPCard(o, width)
			view := strings.Join(card.Lines, "\n")
			assertCanvas(t, view, width, len(card.Lines))
			if !strings.Contains(ansi.Strip(view), updated) || len(card.Targets) != 1 {
				t.Fatalf("%s, width %d: missing time or refresh target in %s", lang, width, ansi.Strip(view))
			}
			hit := card.Targets[0]
			if hit.Tooltip.MessageKey != "header.refresh" || hit.Tooltip.Owner != hit.ID || !hit.Tooltip.OnFocus {
				t.Fatalf("missing refresh tooltip: %+v", hit.Tooltip)
			}
			action := strings.TrimSpace(ansi.Strip(ansi.Cut(card.Lines[hit.Y], hit.X, hit.X+hit.W)))
			if hit.ID != "ip.refresh" || action != "↻" || hit.X+hit.W != width-2 {
				t.Fatalf("%s, width %d: incorrect refresh hit area %q at %+v", lang, width, action, hit)
			}
			line := ansi.Strip(card.Lines[hit.Y])
			title := o.Locale.T("dashboard.overview.ipInfo")
			if width >= 44 && (hit.Y != 1 || !strings.HasPrefix(strings.TrimSpace(line), title)) {
				t.Fatalf("expected the time and icon beside the title at width %d: %q", width, line)
			}
			if group := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), title)); group != updated+"  ↻" {
				t.Fatalf("%s, width %d: unexpected time and refresh icon %q", lang, width, group)
			}
			waiting := o
			waiting.ipInfo.loading, waiting.Focus = true, hit.ID
			waiting.probeSpinnerFrame = spinner.MiniDot.Frames[1]
			card = overviewIPCard(waiting, width)
			loadingHit := findTarget(t, card.Targets, hit.ID)
			loadingView := ansi.Strip(strings.Join(card.Lines, "\n"))
			if loadingHit.X != hit.X || loadingHit.Y != hit.Y || loadingHit.W != hit.W ||
				!strings.Contains(loadingView, updated+"› "+waiting.probeSpinnerFrame) ||
				!strings.Contains(loadingView, o.ipInfo.info.IP) {
				t.Fatalf("%s, width %d: refresh displaced the button or lost the previous result in %s", lang, width, loadingView)
			}
		}
		o.ipInfo.checkedAt, o.ipInfo.failed = o.Now, true
		failure := overviewIPCard(o, 66)
		if strings.Contains(ansi.Strip(strings.Join(failure.Lines, "\n")), o.Locale.T("profiles.just_updated")) {
			t.Fatal("a failed lookup claimed a successful update")
		}
	}
}

func TestOverviewIPCardReflectsLookupState(t *testing.T) {
	const width = 44
	for _, tc := range []struct {
		name, message, serviceState                   string
		unavailable, loading, failed, focused, target bool
		iconColor                                     string
	}{
		{name: "core stopped", serviceState: "inactive", message: "dashboard.ip.afterStart"},
		{name: "snapshot unavailable", serviceState: "inactive", unavailable: true, message: "dashboard.ip.unavailable"},
		{name: "stopping", serviceState: "deactivating", message: "dashboard.ip.unavailable"},
		{name: "service failed", serviceState: "failed", message: "dashboard.ip.unavailable"},
		{name: "waiting", message: "dashboard.ip.waiting", serviceState: "active", target: true, iconColor: theme.Accent},
		{name: "unfocused request", message: "dashboard.ip.loading", serviceState: "active", loading: true, iconColor: theme.ProxyNodeEmphasizedBlue},
		{name: "focused request", message: "dashboard.ip.loading", serviceState: "active", loading: true, focused: true, target: true, iconColor: theme.ProxyNodeEmphasizedBlue},
		{name: "failed", message: "dashboard.ip.failed", serviceState: "active", failed: true, target: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			active := tc.serviceState == "active"
			o := View{StateUnavailable: tc.unavailable, Hover: "ip.refresh", Snapshot: app.Snapshot{
				Installed: true, MixedPort: 7890, Service: service.Status{Active: active, State: tc.serviceState},
			}, Model: Model{ipInfo: ipState{loading: tc.loading, failed: tc.failed}}}
			if !active || tc.failed {
				o.ipInfo.info = netprobe.IPInfo{IP: "198.51.100.7"}
			}
			if tc.focused {
				o.Focus = "ip.refresh"
			}
			card := overviewIPCard(o, width)
			view := ansi.Strip(strings.Join(card.Lines, "\n"))
			icon := "↻"
			if tc.loading {
				icon = spinner.MiniDot.Frames[0]
			}
			if !strings.HasSuffix(strings.TrimSpace(ansi.Strip(card.Lines[1])), icon) {
				t.Fatalf("missing %s icon in header %q", icon, ansi.Strip(card.Lines[1]))
			}
			if tc.iconColor != "" {
				screen := uv.NewScreenBuffer(width, 1)
				uv.NewStyledString(card.Lines[1]).Draw(screen, screen.Bounds())
				iconX := width - 4
				glyph := screen.CellAt(iconX, 0)
				expectThemeColor(t, "IP action foreground", glyph.Style.Fg, tc.iconColor)
				expectThemeColor(t, "IP action background", glyph.Style.Bg, theme.Panel)
				if tc.loading {
					paddingColor := theme.Disabled
					if tc.focused {
						paddingColor = theme.Muted
					}
					expectThemeColor(t, "IP action padding", screen.CellAt(iconX+1, 0).Style.Fg, paddingColor)
				}
				if tc.focused {
					marker := screen.CellAt(iconX-2, 0)
					if marker.Content != widget.IconFocus {
						t.Fatalf("missing focus marker during request: %q", marker.Content)
					}
					expectThemeColor(t, "IP focus marker", marker.Style.Fg, theme.Focus)
				}
			}
			message := o.Locale.T(tc.message)
			compactView := strings.Join(strings.Fields(view), " ")
			compactMessage := strings.Join(strings.Fields(message), " ")
			if !strings.Contains(compactView, compactMessage) || strings.Contains(view, "198.51.100.7") || hasAction(card.Targets, "ip.refresh") != tc.target {
				t.Fatalf("incorrect lookup state or action in %s", view)
			}
			assertCenteredCardMessage(t, card.Lines[3:len(card.Lines)-1], message)
		})
	}
}
