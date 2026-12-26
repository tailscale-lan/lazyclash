package overview

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/internal/traffic"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func compactOverviewFixture() View {
	now := trafficChartTestNow()
	o := View{Snapshot: settingsTestSnapshot(), Runtime: liveRuntime(), RuntimeReceived: true, Tooltips: true,
		Now: now, TrafficNow: now, TrafficHistory: []traffic.Point{{At: now, Up: 2048, Down: 4096, Valid: true}}}
	s := &o.Snapshot
	s.RunningVersion = s.Version
	s.Service = o.Runtime.Service
	s.Mode.Desired, s.Mode.Actual = "direct", "rule"
	s.Capabilities.Scope, s.Capabilities.TUN.Supported = "user", false
	s.TerminalProxy.Shell, s.TerminalProxy.State, s.TerminalProxy.Loaded = "bash", "off", true
	s.Applied, s.AppliedName = "main", "Daily"
	s.ProfileDetails = []app.ProfileInfo{{ID: "main", Name: "Daily", Origin: "example.test", Validated: true, Quota: &profile.Quota{UsedBytes: 1 << 30, TotalBytes: 3 << 30}}}
	s.Groups = []controller.Group{{Name: "Work", Type: "Selector", Now: "Berlin"}, {Name: "Auto", Type: "URLTest", Now: "Tokyo"}}
	return o
}

func TestCompactOverviewFirstScreen(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		for _, size := range [][2]int{{36, 13}, {76, 20}} {
			o := compactOverviewFixture()
			width := size[0]
			o.ViewportHeight, o.Locale, o.Monochrome, o.PlainButtons = size[1], i18n.New(language), true, true
			o.Snapshot.AppliedName = "Daily projects"
			p := o.Page(width)
			tr := o.Locale.T
			profile := tr("dashboard.profile.active") + "  Daily projects"
			if language == i18n.English && width == 36 {
				profile = tr("dashboard.profile.active") + " Daily projects"
			}
			first := ansi.Strip(strings.Join(p.Lines[:o.ViewportHeight], "\n"))
			for _, text := range []string{tr("settings.userService"), tr("dashboard.status.running"), tr("dashboard.core.stop"),
				profile, tr("terminal.title"), tr("dashboard.network.virtualNIC"), "↓ 4.0 KiB/s", "↑ 2.0 KiB/s"} {
				if !strings.Contains(first, text) {
					t.Fatalf("%s/%d: missing %q on first screen:\n%s", language, width, text, first)
				}
			}
			if strings.Contains(first, "已选用") || strings.Contains(first, "Selected") {
				t.Fatalf("compact heading repeated the selection status: %s", first)
			}
			if strings.Contains(first, "1.0 GiB") != (width == 76) {
				t.Fatalf("quota did not use the space available above the path:\n%s", first)
			}
			for _, id := range []string{"core.manage", "core.toggle", "card.profiles", "network.configure", "terminal.toggle"} {
				hit := findTarget(t, p.Targets, id)
				if hit.Y+hit.H > o.ViewportHeight {
					t.Fatalf("%s/%d: %s is below the fold", language, width, id)
				}
			}
			if width == 76 && !strings.Contains(first, "Work ▾ → Berlin") {
				t.Fatalf("missing group path:\n%s", first)
			}
			if strings.Contains(first, tr("navigation.controls.viewGroup")) {
				t.Fatalf("request guidance should appear only in the picker tooltip:\n%s", first)
			}
			toggle := findTarget(t, p.Targets, "core.toggle")
			face := ansi.Strip(ansi.Cut(p.Lines[toggle.Y], toggle.X, toggle.X+toggle.W))
			if strings.TrimSpace(face) != "["+tr("dashboard.core.stop")+"]" {
				t.Fatalf("service toggle owns read-only text: %q", face)
			}
			hit := findTarget(t, p.Targets, RouteGroupID)
			if hit.Tooltip.Owner != RouteGroupID || hit.Tooltip.Text != tr("navigation.controls.viewGroup") || !hit.Tooltip.OnFocus {
				t.Fatalf("group picker omitted request guidance: %+v", hit)
			}
			o.TrafficHistory[0].Up, o.TrafficHistory[0].Down = (1<<30)-1, (1<<30)-1
			o.Focus = "core.toggle"
			again := o.Page(width)
			if !slices.Equal(p.Cards, again.Cards) || !slices.Equal(p.Targets, again.Targets) {
				t.Fatal("changing rate widths or keyboard focus moved card targets")
			}
		}
	}
}

func TestCompactCoreKeepsRatesAndControlsInPlaceAsHoursGrow(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := compactOverviewFixture()
		o.Locale, o.Shape, o.ViewportHeight = i18n.New(lang), widget.ShapeCapsule, 20
		o.Snapshot.Service.PID, o.Runtime.Service.PID = 42, 42
		o.Snapshot.Service.StartedAt = o.Now.Add(-time.Hour)
		before := o.Page(76) // 80 columns including page margins.
		hit := findTarget(t, before.Targets, "core.toggle")
		if !strings.Contains(ansi.Strip(before.Lines[hit.Y]), "● "+o.Locale.T("dashboard.status.running")+"  01:00:00") {
			t.Fatal("expected a plain clock beside the running status")
		}
		o.Snapshot.Service.StartedAt = o.Now.Add(-1000 * time.Hour)
		after := o.Page(76)
		row := ansi.Strip(after.Lines[hit.Y])
		for _, text := range []string{"1000:00:00", "↑ 2.0 KiB/s  ↓ 4.0 KiB/s"} {
			if !strings.Contains(row, text) {
				t.Fatalf("%s: long uptime displaced %q: %s", lang, text, row)
			}
		}
		if !slices.Equal(before.Cards, after.Cards) || !slices.Equal(before.Targets, after.Targets) {
			t.Fatalf("%s: clock growth moved the controls", lang)
		}
	}
}

func TestCompactOverviewWarningsAndStaleRates(t *testing.T) {
	o := compactOverviewFixture()
	o.ViewportHeight, o.Locale = 13, i18n.New(i18n.Chinese)
	o.Snapshot.Service.PID++
	o.Snapshot.ProfilePending = true
	o.Snapshot.Mode.Error = "unavailable"
	p := o.Page(36)
	first := ansi.Strip(strings.Join(p.Lines[:13], "\n"))
	if !strings.Contains(first, o.Locale.T("profiles.refresh_failed")) || !strings.Contains(first, "↑ —  ↓ —") ||
		!strings.Contains(first, o.Locale.T("dashboard.overview.mode", o.Locale.T("dashboard.status.unknown"))) || strings.Contains(first, "KiB/s") {
		t.Fatalf("first screen lost warning or reported stale readings:\n%s", first)
	}
	for _, size := range [][2]int{{95, 20}, {76, 30}} {
		o.ViewportHeight = size[1]
		o.SidebarRates = size[0] == 95
		p := o.Page(size[0])
		body := ansi.Strip(strings.Join(p.Lines[:p.Cards[2].Y], "\n"))
		if !strings.Contains(body, "1.0 GiB") || strings.Contains(body, "↓ —") == o.SidebarRates {
			t.Fatalf("full-size cards lost quota or duplicated sidebar readings:\n%s", body)
		}
	}
}

func TestOverviewSummaryPreservesExpiryAndWarnings(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		o := compactOverviewFixture()
		o.Locale = i18n.New(language)
		o.Snapshot.AppliedName = strings.Repeat("Daily", 10) + " (2)"
		info := &o.Snapshot.ProfileDetails[0]
		info.Quota.ExpiresAt = o.Now.Unix()
		expired := o.Locale.T("profiles.expired")
		for _, size := range [][2]int{{36, 13}, {76, 20}, {90, 20}} {
			o.ViewportHeight = size[1]
			p := o.Page(size[0])
			head := ansi.Strip(strings.Join(p.Lines[:size[1]], "\n"))
			if strings.Count(head, expired) != 1 || !strings.Contains(head, "(2)") {
				t.Fatalf("%s/%v: expired or duplicate name lost:\n%s", language, size, head)
			}
			if size[0] == 36 && !strings.Contains(ansi.Strip(p.Lines[p.Cards[1].Y+1]), expired) {
				t.Fatalf("expected expiry beside the name:\n%s", head)
			}
		}
		// A full card can also be too narrow for both a large quota and expiry.
		info.Quota.UsedBytes, info.Quota.TotalBytes = (1<<40)-1, (1<<40)-1
		card := overviewProfileCard(o, 34)
		body := ansi.Strip(strings.Join(card.Lines, "\n"))
		if strings.Count(body, expired) != 1 || !strings.Contains(body, "1024.0 GiB / 1024.0 GiB") {
			t.Fatalf("expiry and wide quota should both remain readable:\n%s", body)
		}
		o.ViewportHeight, o.Snapshot.ProfilePending = 13, true
		p := o.Page(36)
		head := ansi.Strip(strings.Join(p.Lines[:o.ViewportHeight], "\n"))
		if !strings.Contains(head, o.Locale.T("profiles.refresh_failed")) || strings.Contains(head, expired) {
			t.Fatalf("refresh failure must take precedence:\n%s", head)
		}
	}
}

func TestOverviewSummaryKeepsPathAndRatesAsViewportGrows(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		o := compactOverviewFixture()
		o.Locale = i18n.New(language)
		info := &o.Snapshot.ProfileDetails[0]
		expiry := o.Now.AddDate(0, 1, 0)
		info.Quota.ExpiresAt = expiry.Unix()
		for _, width := range []int{76, 89, 90, 110} {
			for height := 18; height <= 32; height++ {
				o.ViewportHeight = height
				p := o.Page(width)
				head := ansi.Strip(strings.Join(p.Lines[:height], "\n"))
				if height == 18 && width < 90 && strings.Contains(head, info.Origin) {
					t.Fatalf("expected the single row of detail to go to usage and expiry:\n%s", head)
				}
				for _, want := range []string{"Work ▾", "Berlin", "↓ 4.0 KiB/s", "↑ 2.0 KiB/s", "1.0 GiB / 3.0 GiB", expiry.Format("2006-01-02")} {
					if !strings.Contains(head, want) {
						t.Fatalf("%s/%dx%d: missing %q:\n%s", language, width, height, want, head)
					}
				}
			}
		}
	}
}
