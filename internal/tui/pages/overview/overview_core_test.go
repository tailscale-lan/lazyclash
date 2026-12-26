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
)

func TestCoreCardShowsObservedClockWithStatusAtEverySize(t *testing.T) {
	now := time.Now()
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, size := range [][2]int{{160, 45}, {80, 24}, {40, 12}, {20, 10}} {
			t.Run(fmt.Sprintf("%s/%dx%d", language, size[0], size[1]), func(t *testing.T) {
				o := View{Locale: i18n.New(language), Height: size[1], Now: now, Snapshot: app.Snapshot{
					Installed: true, Version: "v1.19.33", RunningVersion: "v1.19.33", Capabilities: app.Capabilities{Scope: "system", Runtime: app.Capability{Supported: true}},
					Service: service.Status{Active: true, State: "active", PID: 4242, StartedAt: now.Add(-time.Hour - 2*time.Minute - 11*time.Second)},
				}}
				width := size[0]
				if width >= 90 {
					width = (width - 2) / 2
				}
				card := overviewCoreCard(o, width)
				hit, face := coreCardTarget(t, card.Block, "core.toggle")
				plain := ansi.Strip(strings.Join(card.Lines, "\n"))
				clock := "01:02:11"
				if !strings.Contains(face, o.Locale.T("dashboard.core.stop")) || !strings.Contains(plain, "● "+o.Locale.T("dashboard.status.running")) || !strings.Contains(plain, clock) ||
					strings.Contains(plain, "v1.19.33") || strings.Contains(plain, "4242") {
					t.Fatalf("incorrect core status or clock:\n%s", plain)
				}
				if width >= 40 && (!strings.Contains(ansi.Strip(card.Lines[hit.Y]), clock) ||
					!strings.Contains(plain, "Mihomo · "+o.Locale.T("settings.systemService"))) {
					t.Fatalf("wide geometry lost the clock or service identity:\n%s", plain)
				}
				o.Now = o.Now.Add(time.Second)
				if !strings.Contains(ansi.Strip(strings.Join(overviewCoreCard(o, width).Lines, "\n")), "01:02:12") {
					t.Fatal("clock did not advance")
				}
				o.Snapshot.Service.StartedAt = o.Now
				if !strings.Contains(ansi.Strip(strings.Join(overviewCoreCard(o, width).Lines, "\n")), "00:00:00") {
					t.Fatal("new process inherited the old uptime")
				}
			})
		}
	}
}

func TestCoreStatusKeepsFailuresTransitionsAndMissingTimingExplicit(t *testing.T) {
	now := time.Now()
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, tc := range []struct {
			name, state, serviceError, apiError, action                      string
			requestedRunning, active, missingTime, futureTime, noPID, uptime bool
			unsupported, stateUnavailable                                    bool
			toggle                                                           string
		}{
			{name: "stopped", state: "inactive", toggle: "off"},
			{name: "failed", state: "failed", toggle: "off"},
			{name: "unexpected exit", state: "inactive", requestedRunning: true, toggle: "off"},
			{name: "starting", state: "activating", toggle: "pending"},
			{name: "stopping", state: "deactivating", toggle: "pending"},
			{name: "reloading", state: "reloading", toggle: "pending"},
			{name: "unknown", state: "unknown", toggle: "disabled"},
			{name: "empty state", toggle: "disabled"},
			{name: "unrecognized state", state: "new-state", toggle: "disabled"},
			{name: "service unavailable", state: "unknown", serviceError: "fixture manager unavailable", toggle: "disabled"},
			{name: "monitor unavailable", state: "active", active: true, apiError: "fixture controller unavailable", toggle: "on", uptime: true},
			{name: "read-only running process", state: "active", active: true, unsupported: true, toggle: "disabled", uptime: true},
			{name: "stale running snapshot", state: "active", active: true, stateUnavailable: true, toggle: "disabled"},
			{name: "missing time", state: "active", active: true, missingTime: true, toggle: "on"},
			{name: "future time", state: "active", active: true, futureTime: true, toggle: "on"},
			{name: "missing process", state: "active", active: true, noPID: true, toggle: "on"},
			{name: "local start", state: "inactive", action: "start", toggle: "pending"},
			{name: "local stop", state: "active", active: true, action: "stop", toggle: "pending"},
			{name: "local restart", state: "active", active: true, action: "restart", toggle: "pending"},
		} {
			t.Run(language+"/"+tc.name, func(t *testing.T) {
				o := View{Locale: i18n.New(language), Now: now, Busy: tc.action != "", CoreAction: tc.action, StateUnavailable: tc.stateUnavailable,
					Snapshot: app.Snapshot{Installed: true, Version: "v1.19.33", RunningVersion: "v1.19.33", Service: service.Status{Active: tc.active, State: tc.state, PID: 4242, StartedAt: now.Add(-time.Hour)}, ServiceError: tc.serviceError, APIError: tc.apiError}}
				if tc.unsupported {
					o.Snapshot.Capabilities = app.Capabilities{Scope: "user", Runtime: app.Capability{Reason: "fixture read only"}}
				}
				if tc.missingTime {
					o.Snapshot.Service.StartedAt = time.Time{}
				}
				if tc.futureTime {
					o.Snapshot.Service.StartedAt = now.Add(time.Second)
				}
				if tc.noPID {
					o.Snapshot.Service.PID = 0
				}
				if tc.state == "failed" || tc.requestedRunning {
					o.Snapshot.Service.Result, o.Snapshot.Service.ExitCode = "exit-code", 1
				}
				if tc.requestedRunning {
					o.Snapshot.Desired = app.DesiredState{Known: true, Running: true}
				}
				if got := coreSwitchPhase(o); got != tc.toggle {
					t.Fatalf("switch state=%s want %s", got, tc.toggle)
				}
				block := overviewCoreCard(o, 72)
				plain := ansi.Strip(strings.Join(block.Lines, "\n"))
				face, _, _ := headerCoreState(o)
				_, afterStatus, found := strings.Cut(plain, face)
				if !found || !strings.Contains(afterStatus, "Mihomo") || hasAction(block.Targets, "core.toggle") != (tc.toggle == "on" || tc.toggle == "off") {
					t.Fatalf("%s: status switch did not show the observation above the identity:\n%s", tc.name, plain)
				}
				if strings.Contains(plain, "01:00:00") != tc.uptime {
					t.Fatalf("%s displayed an incorrect process clock:\n%s", tc.name, plain)
				}
				if strings.Contains(plain, o.Snapshot.Version) {
					t.Fatalf("matching installed and running versions repeated in overview:\n%s", plain)
				}
				if strings.Count(plain, face) != 1 {
					t.Fatalf("expected one %q state label:\n%s", face, plain)
				}
				if tc.state == "reloading" && face != "◌ "+o.Locale.T("dashboard.status.reloading") {
					t.Fatalf("reload labeled as another operation: %q", face)
				}
				if (tc.state == "failed" || tc.requestedRunning) && !strings.Contains(plain, o.Locale.T("dashboard.core.serviceResult", "exit-code", 1)) {
					t.Fatal("failed service lost its exit reason")
				}
				if strings.Contains(plain, "lazyclash doctor") != (tc.state == "failed" || tc.requestedRunning || tc.serviceError != "") {
					t.Fatal("service diagnostics hint did not match the observed failure")
				}
				if tc.requestedRunning && !strings.Contains(plain, o.Locale.T("dashboard.core.exitHint")) {
					t.Fatal("unexpected exit lost its recovery hint")
				}
				if tc.apiError != "" && !strings.Contains(plain, o.Locale.T("dashboard.core.monitorUnavailable")) {
					t.Fatal("controller failure replaced process state")
				}
			})
		}
	}
}

func TestOverviewTitlesKeepSpacingAndNavigationActionsStayInHeading(t *testing.T) {
	o := View{Height: 45, Snapshot: app.Snapshot{
		Installed: true, Version: "v1.19.33", Service: service.Status{Active: true, State: "active"}, ConfigReady: true, Applied: "work", Profiles: []string{"default", "work"},
		ProfileDetails: []app.ProfileInfo{{ID: "work", Name: strings.Repeat("A long profile name ", 12), Origin: "example.invalid", Kind: "remote", Validated: true, HasOverrides: true}},
	}}
	body := o.Page(135)
	core, profile := body.Cards[0], body.Cards[1]
	if core.W != profile.W || core.H != profile.H || core.Y != profile.Y {
		t.Fatalf("paired card edges differ: %+v / %+v", core, profile)
	}
	for _, card := range body.Cards {
		if strings.TrimSpace(ansi.Strip(ansi.Cut(body.Lines[card.Y+2], card.X, card.X+card.W))) != "" {
			t.Fatalf("card title lost spacing: %s", card.ID)
		}
	}
	manage, _ := coreCardTarget(t, body.Block, "core.manage")
	action, _ := coreCardTarget(t, body.Block, "core.toggle")
	aboveStatus := ansi.Strip(ansi.Cut(body.Lines[action.Y-1], core.X, core.X+core.W))
	if manage.Y != core.Y+1 || action.Y != core.Y+3 || action.X+action.W != core.X+core.W-2 ||
		strings.TrimSpace(aboveStatus) != "" {
		t.Fatalf("unexpected status row layout: management=%+v action=%+v card=%+v row above status=%q", manage, action, core, aboveStatus)
	}
	for _, hit := range body.Targets {
		if hit.ID == "card.profiles" && hit.Y != profile.Y+1 {
			t.Fatalf("profile navigation not in heading: %+v", hit)
		}
	}
}

func TestCoreCardKeepsFailureBelowStatusAndAboveIdentity(t *testing.T) {
	for _, width := range []int{56, 72} {
		o := View{Height: 45, Snapshot: app.Snapshot{
			Installed: true, Service: service.Status{State: "failed", Result: "exit-code", ExitCode: 7},
		}}
		card := overviewCoreCard(o, width)
		hit, face := coreCardTarget(t, card.Block, "core.toggle")
		if strings.TrimSpace(face) != o.Locale.T("dashboard.core.retry") || !strings.Contains(ansi.Strip(card.Lines[hit.Y]), "! "+o.Locale.T("dashboard.status.failed")) {
			t.Fatalf("failed service lost its failure label or separate retry control: %q", face)
		}
		before := ansi.Strip(strings.Join(card.Lines[:hit.Y], "\n"))
		after := ansi.Strip(strings.Join(card.Lines[hit.Y+1:], "\n"))
		for _, detail := range []string{o.Locale.T("dashboard.core.serviceResult", "exit-code", 7), "lazyclash doctor"} {
			if strings.Contains(before, detail) || !strings.Contains(after, detail) || strings.Index(after, detail) >= strings.Index(after, "Mihomo") {
				t.Fatalf("%d columns: %q not in expected position relative to lifecycle action:\n%s", width, detail, ansi.Strip(strings.Join(card.Lines, "\n")))
			}
		}
	}
}

func TestCoreStatusMonitoringRecoversWhenLiveDataSupersedesAnOlderSnapshot(t *testing.T) {
	o := View{Snapshot: app.Snapshot{
		Installed: true, Version: "v1.19.33", RunningVersion: "v1.19.33",
		Service:  service.Status{Active: true, State: "active"},
		APIError: "an older controller check failed",
	}, Runtime: liveRuntime(), RuntimeReceived: true}
	card := overviewCoreCard(o, 72)
	if plain := ansi.Strip(strings.Join(card.Lines, "\n")); strings.Contains(plain, "Monitoring unavailable") || hasAction(card.Targets, "card.logs") {
		t.Fatalf("healthy live metrics retained a stale controller diagnostic:\n%s", plain)
	}
	o.Runtime.TrafficError, o.Runtime.Traffic = "traffic stream interrupted", nil
	card = overviewCoreCard(o, 72)
	if plain := ansi.Strip(strings.Join(card.Lines, "\n")); !strings.Contains(plain, "● Running") || !strings.Contains(plain, "Monitoring unavailable") || hasAction(card.Targets, "card.logs") {
		t.Fatalf("independent source failure hid its warning or replaced process state:\n%s", plain)
	}
}
