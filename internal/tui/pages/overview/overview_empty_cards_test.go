package overview

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
)

func assertCenteredCardMessage(t *testing.T, body []string, want string) {
	t.Helper()
	first, last := -1, -1
	var message strings.Builder
	for y, line := range body {
		row := ansi.Strip(line)
		if strings.TrimSpace(row) == "" {
			continue
		}
		if first == -1 {
			first = y
		}
		last = y
		left := len(row) - len(strings.TrimLeft(row, " "))
		right := len(row) - len(strings.TrimRight(row, " "))
		if max(left-right, right-left) > 1 {
			t.Errorf("%q has %d/%d cells beside its message: %q", want, left, right, row)
		}
		message.WriteString(strings.Join(strings.Fields(row), ""))
	}
	if message.String() != strings.Join(strings.Fields(want), "") {
		t.Errorf("body = %q, want %q", message.String(), want)
	}
	if below := len(body) - 1 - last; max(first-below, below-first) > 1 {
		t.Errorf("%q has %d/%d lines above/below its message", want, first, below)
	}
}

func TestOverviewEmptyMessagesCenterWithinTheirFinalCardBodies(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{152, 72, 24} {
			t.Run(fmt.Sprintf("%s/%d", language, width), func(t *testing.T) {
				o := View{Locale: i18n.New(language), Snapshot: app.Snapshot{
					Installed: true, Service: service.Status{State: "inactive"},
				}}
				layout := o.Page(width)
				for _, tc := range []struct{ title, headerAction, message string }{
					{"dashboard.website.title", "⚡", "dashboard.website.empty"},
					{"dashboard.overview.ipInfo", "↻", "dashboard.ip.afterStart"},
				} {
					card := findTarget(t, layout.Cards, "overview.card."+tc.title)
					var rows []string
					for _, line := range layout.Lines[card.Y : card.Y+card.H] {
						rows = append(rows, ansi.Strip(ansi.Cut(line, card.X, card.X+card.W)))
					}
					if !strings.HasPrefix(rows[1], "  "+o.Locale.T(tc.title)) {
						t.Errorf("%s title moved: %q", tc.title, rows[1])
					}
					headerEnd := 1
					for headerEnd < len(rows) && !strings.Contains(rows[headerEnd], tc.headerAction) {
						headerEnd++
					}
					if headerEnd+2 >= len(rows)-1 || width >= 72 && headerEnd != 1 {
						t.Fatalf("%s missing or misplaced header action %q: %q", tc.title, tc.headerAction, rows)
					}
					// The header separator and the bottom perimeter are outside the body.
					assertCenteredCardMessage(t, rows[headerEnd+2:len(rows)-1], o.Locale.T(tc.message))
				}
			})
		}
	}
}

// The center action moves with its card body when a taller neighbor dictates the row height.
func TestOverviewProfileEmptyActionsFollowTheirRenderedLabels(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{152, 72, 24, 16} {
			for _, saved := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%d/saved=%v", language, width, saved), func(t *testing.T) {
					o := View{Locale: i18n.New(language), Snapshot: app.Snapshot{
						Installed: true, Profiles: []string{"default"}, Service: service.Status{State: "inactive"},
					}}
					key := "profiles.add_subscription"
					if saved {
						o.Snapshot.Profiles = append(o.Snapshot.Profiles, "travel")
						key = "dashboard.profile.choose"
					}
					layout := o.Page(width)
					card := findTarget(t, layout.Cards, "overview.card.dashboard.profile.title")
					row := func(y int) string {
						return ansi.Strip(ansi.Cut(layout.Lines[y], card.X, card.X+card.W))
					}
					if got := strings.TrimSpace(row(card.Y + 1)); got != o.Locale.T("dashboard.profile.title") {
						t.Fatalf("empty heading = %q", got)
					}
					var label, otherText strings.Builder
					first, last := -1, -1
					for y := card.Y + 3; y < card.Y+card.H-1; y++ {
						if strings.TrimSpace(row(y)) == "" {
							continue
						}
						if first == -1 {
							first = y
						}
						last = y
						actionRow := false
						for _, hit := range layout.Targets {
							if hit.ID != "card.profiles" || hit.Y != y {
								continue
							}
							actionRow = true
							left, right := hit.X-card.X, card.X+card.W-(hit.X+hit.W)
							if max(left-right, right-left) > 1 {
								t.Errorf("button off center: %+v in %+v", hit, card)
							}
							label.WriteString(ansi.Strip(ansi.Cut(layout.Lines[y], hit.X, hit.X+hit.W)))
						}
						if !actionRow {
							otherText.WriteString(row(y))
						}
					}
					joined := func(s string) string { return strings.Join(strings.Fields(s), "") }
					if joined(label.String()) != joined(o.Locale.T(key)) {
						t.Errorf("button text under hit regions: %q", label.String())
					}
					message := ""
					if saved {
						message = o.Locale.T("dashboard.profile.unselected")
					}
					if joined(otherText.String()) != joined(message) {
						t.Errorf("unexpected empty-state text %q", otherText.String())
					}
					if above, below := first-(card.Y+3), card.Y+card.H-2-last; max(above-below, below-above) > 1 {
						t.Errorf("body has %d/%d rows above/below its contents", above, below)
					}
				})
			}
		}
	}
}
