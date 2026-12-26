package settings

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func installedOptions(language string) Options {
	o := Options{Locale: i18n.New(language), Tooltips: true}
	o.Snapshot = app.Snapshot{
		Installed: true, ConfigReady: true, Version: "v1.19.33",
		CoreSettings:    mihomo.DefaultGeneralSettings(),
		RuntimeSettings: app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097},
		Capabilities:    app.Capabilities{Backend: service.SystemdBackend, Autostart: app.Capability{Supported: true}, Scope: "user", Runtime: app.Capability{Supported: true}},
		Service:         service.Status{State: "active", Active: true, EnableState: "enabled", Enabled: true, LingerKnown: true, Linger: true},
	}
	o.Snapshot.RuntimeSettings.LANAllowedIPs = mihomo.DefaultLANAllowedIPs
	return o
}

func TestSettingsGridKeepsSectionsStableAcrossTabs(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		for _, size := range []struct{ width, height int }{{164, 49}, {164, 46}, {135, 45}, {135, 44}, {135, 40}, {135, 35}, {95, 32}, {80, 24}, {79, 24}, {36, 16}} {
			o := installedOptions(lang)
			o.BodyHeight = size.height - 4
			var sections []layout.Region
			for _, tab := range []Tab{Access, Network, Resources} {
				o.Tab = tab
				page := o.Layout(size.width)
				if len(page.Sections) != 4 {
					t.Fatalf("%s/%v: expected all four cards, got %+v", lang, size, page.Sections)
				}
				if sections == nil {
					sections = page.Sections
				} else if !slices.Equal(sections, page.Sections) {
					t.Fatalf("%s/%v: changing to %s moved cards: %+v to %+v", lang, size, tab.ID(), sections, page.Sections)
				}
				if size.width >= ColumnsMinWidth {
					for _, start := range []int{0, 2} {
						a, b := sections[start], sections[start+1]
						if a.Y != b.Y || a.H != b.H || a.X != 0 || a.W+settingsColumnGap != b.X || b.X+b.W != size.width {
							t.Fatalf("%s/%v: misaligned cards: %+v %+v", lang, size, a, b)
						}
					}
				}
				for i, line := range page.Lines {
					if w := ansi.StringWidth(line); w != size.width {
						t.Fatalf("%s/%v: row %d width=%d: %q", lang, size, i, w, ansi.Strip(line))
					}
				}
				if size.height >= 32 && len(page.Lines) > size.height-4 {
					t.Fatalf("%s/%v: expected all cards to fit below the header and above the footer, got %d lines", lang, size, len(page.Lines))
				}
			}
		}
	}
}

func TestDNSOverrideSummaryOnlyReportsEnabledMode(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := installedOptions(lang)
		o.Tab = Network
		for _, tc := range []struct {
			enabled    bool
			mode, want string
		}{
			{false, "fake-ip", o.Locale.T("settings.dnsInherited")},
			{true, "", o.Locale.T("settings.dnsApplied")},
			{true, "fake-ip", "Fake-IP"},
			{true, "redir-host", "Redir-Host"},
		} {
			const upstream = "https://example.invalid/private-query"
			o.Snapshot.DNSOverride = mihomo.DNSOverride{Enabled: tc.enabled, EnhancedMode: tc.mode, Nameservers: upstream}
			card := Mihomo(o, 65)
			idx := slices.IndexFunc(card.Targets, func(h layout.Region) bool { return h.ID == "settings.dnsOverride" })
			if idx < 0 {
				t.Fatal("missing DNS override action")
			}
			hit := card.Targets[idx]
			row := ansi.Strip(card.Lines[hit.Y])
			if hit.X != 0 || hit.W != 65 || !strings.Contains(row, tc.want+" "+settingsDetailChevron) || strings.Contains(row, "example.invalid") {
				t.Fatalf("%s/%+v: unexpected DNS action %+v %q", lang, tc, hit, row)
			}
		}
	}
}

func gridCard(o Options, index int) Card {
	page := o.Layout(164)
	section := page.Sections[index]
	card := Card{id: section.ID}
	for _, line := range page.Lines[section.Y : section.Y+section.H] {
		card.Lines = append(card.Lines, ansi.Cut(line, section.X, section.X+section.W))
	}
	return card
}

func TestGroupHeadingsSeparateTheirFirstControl(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		for _, height := range []int{35, 40, 44, 45, 46, 49} {
			o := installedOptions(lang)
			o.BodyHeight = height - 4
			check := func(card Card, headings ...string) {
				t.Helper()
				for i, id := range headings {
					title := o.Locale.T("settings." + id)
					y := slices.IndexFunc(card.Lines, func(line string) bool {
						return strings.TrimSpace(ansi.Strip(line)) == title
					})
					text := func(line int) string { return strings.TrimSpace(ansi.Strip(card.Lines[line])) }
					if y < 2 || y+2 >= len(card.Lines) || text(y-2) == "" || text(y+1) != "" || text(y+2) == "" {
						t.Fatalf("%s/%d: expected text two rows above and below %q", lang, height, title)
					}
					if i == 0 && card.id == "settings.mihomo" {
						if !strings.Contains(text(y-2), o.Locale.T(o.Tab.ID())) || !strings.Contains(text(y-1), "━") {
							t.Fatalf("%s/%d: the tab divider should be the only row between tabs and %q", lang, height, title)
						}
					} else if text(y-1) != "" {
						t.Fatalf("%s/%d: expected a blank line before %q", lang, height, title)
					}
				}
			}
			check(gridCard(o, 1), "proxyInbound", "controlAPI")
			o.Tab = Network
			check(gridCard(o, 1), "networkGroup", "dnsGroup")
			o.Tab = Resources
			check(gridCard(o, 1), "runtimeGroup", "resourceGroup")
		}
	}
}

func TestSettingsUseOneRowSpacingWhenRoomy(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		for _, height := range []int{45, 46, 49} {
			o := installedOptions(lang)
			o.BodyHeight = height - 4
			const step = 2
			// Check adjacent items in each group, including the short pairs
			// and the flat cards. A rendered row may have no action.
			check := func(card Card, skip int, sizes ...int) {
				t.Helper()
				var lines []int
				for y, line := range card.Lines {
					if strings.TrimSpace(ansi.Strip(line)) != "" {
						lines = append(lines, y)
					}
				}
				rows := lines[skip:]
				for i, size := range sizes {
					if i > 0 {
						rows = rows[1:] // next group heading
					}
					if len(rows) < size {
						t.Fatalf("%s/%d/%s: missing controls in %v", lang, height, card.id, lines)
					}
					for j, y := range rows[:size] {
						if j > 0 && y-rows[j-1] != step {
							t.Fatalf("%s/%d/%s: expected step %d in %v, all text rows %v", lang, height, card.id, step, rows[:size], lines)
						}
					}
					rows = rows[size:]
				}
				if len(rows) != 0 {
					t.Fatalf("%s/%d/%s: extra lines in %v", lang, height, card.id, lines)
				}
			}
			check(gridCard(o, 2), 1, 4)
			check(gridCard(o, 3), 1, 4)
			check(gridCard(o, 0), 1, 9)
			check(gridCard(o, 1), 4, 5, 1)
			o.Tab = Network
			check(gridCard(o, 1), 4, 4, 2)
			o.Tab = Resources
			check(gridCard(o, 1), 4, 2, 5)
		}
	}
}

func TestSpacingGrowsWithViewport(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		o := installedOptions(language)
		o.Tab = Resources
		for height := 29; height <= 46; height++ {
			o.BodyHeight = height - 4
			page := o.Layout(132)
			if got, want := len(page.Lines), min(o.BodyHeight, 35); got != want {
				t.Fatalf("%s/%d: grid occupies %d rows, want %d", language, height, got, want)
			}
			if height < 38 {
				continue
			}
			y := func(id string) int {
				t.Helper()
				for _, hit := range page.Targets {
					if hit.ID == id {
						return hit.Y
					}
				}
				t.Fatalf("missing %s", id)
				return -1
			}
			for _, pair := range [][2]string{
				{"settings.language", "settings.startPage"}, {"settings.startPage", "settings.theme"},
				{"settings.theme", "settings.iconStyle"}, {"settings.iconStyle", "key-hints.toggle"}, {"settings.logLevel", "settings.findProcessMode"},
				{"settings.etagSupport", "settings.geoAutoUpdate"},
			} {
				if y(pair[1])-y(pair[0]) != 2 {
					t.Fatalf("%s/%d: expected a blank row between %v", language, height, pair)
				}
			}
		}
	}
}
