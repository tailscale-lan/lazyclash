package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func firstStartModel(t *testing.T) (Model, *coreToggleTestBackend) {
	t.Helper()
	m, b := coreToggleTestModel(t, false)
	m.width, m.height = 80, 24
	m.snapshot.HasRun, b.snapshot.HasRun = false, false
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	b.control = func(ctx context.Context, action string) error {
		if action != "start" {
			t.Fatal(action)
		}
		b.snapshot.Service.Active, b.snapshot.Service.State = true, "active"
		b.snapshot.Desired.Running, b.snapshot.HasRun = true, true
		b.snapshot.ServiceObservedAt = time.Now()
		return nil
	}
	m.layout()
	return m, b
}

func TestFirstStartShowsRunningOverview(t *testing.T) {
	m, _ := firstStartModel(t)
	defer func() { m.stopRuntime() }()
	m.completedInstall = &core.Model{Step: core.Result, Result: app.InstallResult{InstalledVersion: "v1.19.33"}}
	m.focus = "setup.start"
	m.layout()
	m, cmd := update(m, special(tea.KeyEnter))
	if !m.inlineInstallVisible() {
		t.Fatal("unconfirmed request closed the installation card")
	}
	v := inlineOperationMsg(t, cmd).(resultMsg)
	// An overlapping runtime observation must not consume the first start.
	m.snapshot.HasRun = true
	m, _ = update(m, v)
	if m.completedInstall != nil || !m.targetVisible("core.toggle") || strings.Contains(m.screen, "▀") ||
		!strings.Contains(ansi.Strip(m.screen), "Running") {
		t.Fatalf("expected the running overview immediately:\n%s", ansi.Strip(m.screen))
	}
}

func TestFirstStartRespectsPortConfirmationAndInput(t *testing.T) {
	m, b := firstStartModel(t)
	defer func() { m.stopRuntime() }()
	start := b.control
	b.control = func(context.Context, string) error { return testStartConflict(7897, 7898) }
	b.startWithPort = func(ctx context.Context, _ *app.StartPortConflict, port int) error {
		if port != 7898 {
			t.Fatal(port)
		}
		return start(ctx, "start")
	}
	cmd := m.setCoreRunning(true)
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if !m.network.Open || m.network.Focus != "ports.cancel" {
		t.Fatal("port conflict was treated as success")
	}
	m, cmd = clickTarget(t, m, "ports.start")
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if !core.Running(m.snapshot) || m.network.Open {
		t.Fatal("confirmed port retry did not start the core")
	}
	m, _ = update(m, key("3"))
	if m.page != "profiles" || strings.Contains(m.screen, "▀") {
		t.Fatal("first start consumed navigation or leaked across pages")
	}
}

func TestFirstStartChecksForOtherClients(t *testing.T) {
	for _, state := range []string{"running", "stopped", "port"} {
		t.Run(state, func(t *testing.T) {
			m, b := firstStartModel(t)
			defer func() { m.stopRuntime() }()
			m.navigate("proxies")
			m.layout()
			if state == "port" {
				start := b.control
				b.control = func(context.Context, string) error { return testStartConflict(7897, 7898) }
				b.startWithPort = func(ctx context.Context, _ *app.StartPortConflict, _ int) error { return start(ctx, "start") }
			} else {
				b.snapshot.HasRun = true
				if state == "running" {
					b.snapshot.Service.Active, b.snapshot.Service.State = true, "active"
					b.control = func(context.Context, string) error { t.Fatal("started a running service"); return nil }
				}
			}
			cmd := m.serviceAction("start")
			m, _ = update(m, inlineOperationMsg(t, cmd))
			if state == "port" {
				b.prefs.HasRun = true
				m, cmd = clickTarget(t, m, "ports.start")
				m, _ = update(m, inlineOperationMsg(t, cmd))
			}
			if !m.snapshot.Service.Active || m.page != "proxies" || strings.Contains(m.screen, "▀") {
				t.Fatal("a previous start in another terminal was missed")
			}
		})
	}
}
