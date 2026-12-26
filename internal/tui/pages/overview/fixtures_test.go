package overview

import (
	"image/color"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func assertCanvas(t *testing.T, value string, width, height int) {
	t.Helper()
	lines := strings.Split(value, "\n")
	if len(lines) > height {
		t.Fatalf("%dx%d: got %d lines", width, height, len(lines))
	}
	for i, line := range lines {
		if w := ansi.StringWidth(line); w > width {
			t.Fatalf("%dx%d: line %d width %d: %q", width, height, i, w, ansi.Strip(line))
		}
	}
}

func assertRegions(t *testing.T, regions []layout.Region, width, height int) {
	t.Helper()
	for _, r := range regions {
		if r.X < 0 || r.Y < 0 || r.W <= 0 || r.H <= 0 || r.X+r.W > width || r.Y+r.H > height {
			t.Fatalf("outside %dx%d: %+v", width, height, r)
		}
	}
}

func hasAction(regions []layout.Region, id string) bool {
	for _, r := range regions {
		if r.ID == id {
			return true
		}
	}
	return false
}

func liveRuntime() app.RuntimeSnapshot {
	memory := uint64(16 << 20)
	return app.RuntimeSnapshot{State: "ready", Service: service.Status{Active: true, State: "active"}, RunningVersion: "v1.19.33", ObservedAt: time.Now(), Traffic: &controller.Traffic{Up: 2048, Down: 4096, UpTotal: 1 << 20, DownTotal: 2 << 20}, Connections: &controller.ConnectionSnapshot{UploadTotal: 1 << 20, DownloadTotal: 2 << 20, Connections: []controller.Connection{}}, Memory: &memory}
}

func expectThemeColor(t *testing.T, label string, got color.Color, want string) {
	t.Helper()
	if got == nil || color.RGBAModel.Convert(got) != color.RGBAModel.Convert(lipgloss.Color(want)) {
		t.Errorf("%s = %v, want %s", label, got, want)
	}
}

func findTarget(t *testing.T, targets []layout.Region, id string) layout.Region {
	t.Helper()
	for _, hit := range targets {
		if hit.ID == id {
			return hit
		}
	}
	t.Fatalf("missing target %q in %+v", id, targets)
	return layout.Region{}
}

func headerCoreState(o View) (full, compact, color string) {
	control, compact := o.coreStatus()
	full, color = control.StatusFace()
	return full, compact, color
}

func settingsTestSnapshot() app.Snapshot {
	return app.Snapshot{
		Installed: true, ConfigReady: true, HasRun: true,
		Version: "v1.19.33", RunningVersion: "v1.19.32", Controller: "127.0.0.1:9097",
		Service:         service.Status{State: "inactive", EnableState: "disabled", Linger: true, LingerKnown: true},
		Mode:            app.ModeStatus{Desired: "rule", Actual: "global"},
		CoreSettings:    mihomo.DefaultGeneralSettings(),
		RuntimeSettings: app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097},
		Capabilities:    app.Capabilities{Backend: service.SystemdBackend, Autostart: app.Capability{Supported: true}, Scope: "system", Runtime: app.Capability{Supported: true}, TUN: app.Capability{Supported: true}},
	}
}

func coreSwitchPhase(o View) string {
	s, _ := corestatus.Control(o.Snapshot, o.Locale, o.CoreAction, o.Busy, o.StateUnavailable)
	switch {
	case s.Toggle.Pending:
		return "pending"
	case !s.Toggle.Enabled():
		return "disabled"
	case s.Toggle.On:
		return "on"
	default:
		return "off"
	}
}

func hostTUNSnapshot() app.Snapshot {
	return app.Snapshot{Installed: true, ConfigReady: true, HasRun: true,
		Service:      service.Status{Scope: service.System, State: "inactive"},
		Capabilities: app.Capabilities{Scope: "system", Runtime: app.Capability{Supported: true}, TUN: app.Capability{Supported: true}},
	}
}

func findAuxiliaryLine(lines []string, label string) int {
	for row, line := range lines {
		if strings.Contains(ansi.Strip(line), label) {
			return row
		}
	}
	return -1
}

// Use the rendered cell position because the type is ordinary group-header text.
func labelColumn(t *testing.T, line, label string) int {
	t.Helper()
	before, _, found := strings.Cut(line, label)
	if !found {
		t.Fatalf("missing label %q in %q", label, line)
	}
	return ansi.StringWidth(before)
}
