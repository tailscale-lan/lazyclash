package overview

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func coreCardTarget(t *testing.T, block layout.Block, id string) (layout.Region, string) {
	t.Helper()
	for _, hit := range block.Targets {
		if hit.ID == id {
			if hit.H != 1 {
				t.Fatalf("%s should occupy a single row: %+v", id, hit)
			}
			return hit, ansi.Strip(ansi.Cut(block.Lines[hit.Y], hit.X, hit.X+hit.W))
		}
	}
	t.Fatalf("missing %s: %+v", id, block.Targets)
	return layout.Region{}, ""
}

func TestCoreCardKeepsManagementAndActionSeparateFromStatus(t *testing.T) {
	now := time.Now()
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{16, 36, 72} {
			for _, plain := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%d/plain=%t", language, width, plain), func(t *testing.T) {
					o := View{Locale: i18n.New(language), PlainButtons: plain, Now: now, Snapshot: app.Snapshot{
						Installed: true, Version: "v1.19.33", RunningVersion: "v1.19.33",
						Service: service.Status{Active: true, State: "active", PID: 42, StartedAt: now.Add(-time.Hour)},
					}}
					block := overviewCoreCard(o, width)
					assertCanvas(t, strings.Join(block.Lines, "\n"), width, len(block.Lines))
					assertRegions(t, block.Targets, width, len(block.Lines))
					manage, link := coreCardTarget(t, block.Block, "core.manage")
					stops := overviewFocusRegions(block.cards, block.Targets)
					if len(stops) != 2 {
						t.Fatalf("expected management and status controls: %+v", stops)
					}
					hit := stops[1]
					if hit.ID != "core.toggle" || link != " › " || manage.W != headingLinkSpace ||
						hit.X+hit.W != width-2 || manage.X+manage.W != width-2 || hit.Y <= manage.Y {
						t.Fatalf("missing right-aligned action under the management heading: %+v", block.Targets)
					}
					body := ansi.Strip(strings.Join(block.Lines[hit.Y+1:], "\n"))
					if !strings.Contains(body, "Mihomo") {
						t.Fatal("Mihomo identity missing below status")
					}
					if width >= 36 {
						_, face := coreCardTarget(t, block.Block, "core.toggle")
						want := o.Locale.T("dashboard.core.stop")
						if plain {
							want = "[" + want + "]"
						}
						if strings.TrimSpace(face) != want || !strings.Contains(ansi.Strip(block.Lines[hit.Y]), "● "+o.Locale.T("dashboard.status.running")+"  ") || !strings.Contains(block.Lines[hit.Y], "01:00:00") {
							t.Fatalf("expected read-only status and uptime beside the action: %q", face)
						}
					}
				})
			}
		}
	}
}

func TestCoreStatusOnlyOffersAnActionForConfirmedServiceStates(t *testing.T) {
	for _, tc := range []struct {
		state                    string
		active, busy, actionable bool
	}{
		{state: "active", active: true, actionable: true}, {state: "inactive", actionable: true}, {state: "failed", actionable: true},
		{state: "active", active: true, busy: true}, {state: "activating"}, {state: "deactivating", active: true}, {state: "unknown"},
	} {
		o := View{Busy: tc.busy, Focus: "core.toggle", Snapshot: app.Snapshot{
			Installed: true, Service: service.Status{Active: tc.active, State: tc.state},
		}}
		card := overviewCoreCard(o, 72)
		label, _, _ := headerCoreState(o)
		if got := hasAction(card.Targets, "core.toggle"); got != tc.actionable || !strings.Contains(ansi.Strip(strings.Join(card.Lines, "\n")), label) {
			t.Fatalf("%s: action=%t, label=%q", tc.state, got, label)
		}
		if tc.actionable {
			hit, focused := coreCardTarget(t, card.Block, "core.toggle")
			o.Focus, o.Hover = "", "core.toggle"
			hover, face := coreCardTarget(t, overviewCoreCard(o, 72).Block, "core.toggle")
			if hover != hit || !strings.Contains(focused, "›") || strings.Contains(face, "›") {
				t.Fatalf("%s: focus/hover moved the status", tc.state)
			}
		}
	}
}
