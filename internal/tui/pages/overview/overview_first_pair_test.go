package overview

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
)

func TestOverviewFirstPairFitsThreeRowsOfCards(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		for _, size := range []struct{ width, height, first int }{
			{90, 27, 7}, {96, 28, 7}, {96, 29, 9}, {135, 41, 9}, {136, 46, 9},
		} {
			t.Run(fmt.Sprintf("%s/%dx%d", lang, size.width, size.height), func(t *testing.T) {
				o := compactOverviewFixture()
				o.Locale, o.ViewportHeight, o.SidebarRates = i18n.New(lang), size.height, true
				p := o.Page(size.width)
				for i, card := range p.Cards[:6] {
					want := 9
					if i < 2 {
						want = size.first
					}
					if card.H != want || card.Y+card.H > size.height {
						t.Fatalf("card %d should fit in %d lines: %+v", i, want, card)
					}
				}
				for id, y := range map[string]int{"core.manage": 1, "card.profiles": 1, "core.toggle": 3} {
					if hit := findTarget(t, p.Targets, id); hit.Y != y {
						t.Errorf("%s moved to row %d, want %d", id, hit.Y, y)
					}
				}
				lines := p.Lines[:size.first]
				nameRow, sourceRow := 3, 4
				if size.first == 7 {
					nameRow, sourceRow = 1, 3
				}
				for text, row := range map[string]int{
					o.Locale.T("dashboard.profile.active"): 1, o.Snapshot.AppliedName: nameRow,
					"example.test": sourceRow, "1.0 GiB / 3.0 GiB": size.first - 3, "━━": size.first - 2,
				} {
					if y := findAuxiliaryLine(lines, text); y != row {
						t.Fatalf("%q on row %d, want %d:\n%s", text, y, row, ansi.Strip(strings.Join(lines, "\n")))
					}
				}
				scope := o.Locale.T("settings.userService")
				if size.first == 7 {
					if findAuxiliaryLine(lines, "Mihomo · "+scope) != 5 || findAuxiliaryLine(lines, o.Snapshot.Version) >= 0 {
						t.Fatal("short pair lost the combined service line")
					}
					return
				}
				for _, y := range []int{2, 4, 6} {
					if strings.TrimSpace(ansi.Strip(ansi.Cut(lines[y], 0, p.Cards[0].W))) != "" {
						t.Fatalf("expected a blank row at %d: %q", y, ansi.Strip(lines[y]))
					}
				}
				for _, y := range []int{2, 5} {
					if strings.TrimSpace(ansi.Strip(ansi.Cut(lines[y], p.Cards[1].X, size.width))) != "" {
						t.Fatalf("expected a blank profile row at %d: %q", y, ansi.Strip(lines[y]))
					}
				}
				for y, pair := range map[int][2]string{5: {"Mihomo", o.Snapshot.Version}, 7: {scope, "systemd"}} {
					line := ansi.Strip(lines[y])
					if labelColumn(t, line, pair[0]) != 2 || labelColumn(t, line, pair[1])+ansi.StringWidth(pair[1]) != p.Cards[0].W-2 {
						t.Fatalf("misaligned core metadata: %q", line)
					}
				}
			})
		}
	}
}

func TestOverviewFirstPairPreservesDiagnosticsAndMissingData(t *testing.T) {
	o := compactOverviewFixture()
	o.Locale, o.ViewportHeight, o.SidebarRates = i18n.New(i18n.English), 29, true
	o.Snapshot.ProfilePending = true
	o.Snapshot.RunningVersion = "v1.19.32"
	p := o.Page(136)
	first := ansi.Strip(strings.Join(p.Lines[:9], "\n"))
	for _, text := range []string{o.Snapshot.Version, o.Snapshot.RunningVersion, o.Locale.T("dashboard.core.restartVersion"),
		o.Locale.T("profiles.refresh_failed"), "example.test", "1.0 GiB / 3.0 GiB", "━━─"} {
		if strings.Count(first, text) != 1 || p.Cards[0].H != 9 || p.Cards[1].H != 9 {
			t.Fatalf("expected %q once in the first nine rows:\n%s", text, first)
		}
	}

	o.Snapshot.RunningVersion = o.Snapshot.Version
	o.Snapshot.ProfilePending = false
	o.Snapshot.ProfileDetails[0].Quota = nil
	o.Snapshot.Capabilities.Scope, o.Snapshot.Capabilities.Backend = "system", service.BuiltinBackend
	p = o.Page(90)
	first = ansi.Strip(strings.Join(p.Lines[:9], "\n"))
	if !strings.Contains(first, "System Service") || !strings.Contains(first, "Built-in Supervisor") ||
		!strings.Contains(first, "example.test") || strings.Contains(first, "━━") {
		t.Fatalf("incorrect manager or unreported quota:\n%s", first)
	}
	o.Snapshot.Capabilities.Backend = ""
	o.Snapshot.Version = "v2\n" + strings.Repeat("x", 100)
	o.Snapshot.RunningVersion = o.Snapshot.Version
	o.Snapshot.Applied = ""
	p = o.Page(90)
	first = ansi.Strip(strings.Join(p.Lines[:9], "\n"))
	if p.Cards[0].H != 9 || !strings.Contains(first, "Mihomo  v2x") || strings.Contains(first, "systemd") ||
		strings.Contains(first, "runtime.backend.") || findTarget(t, p.Targets, "card.profiles").Y != 5 {
		t.Fatalf("long version or empty subscription disturbed the pair:\n%s", first)
	}
}
