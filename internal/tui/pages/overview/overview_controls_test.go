package overview

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/service"
)

func TestOverviewControlStatesRemainExplicit(t *testing.T) {
	o := View{Snapshot: app.Snapshot{
		Installed: true, Service: service.Status{Active: true, State: "active"},
		Capabilities: app.Capabilities{Scope: "user", Runtime: app.Capability{Supported: true}},
		Mode:         app.ModeStatus{Desired: "rule", Actual: "rule", Running: true},
	}}
	o.Snapshot.TerminalProxy.State = "off"
	block := overviewNetworkCard(o, 56)
	plain := ansi.Strip(strings.Join(block.Lines, "\n"))
	if hasAction(block.Targets, "tun.toggle") || hasAction(block.Targets, "system.toggle") ||
		hasAction(block.Targets, "tun.help") || hasAction(block.Targets, "system.bypass") ||
		strings.Contains(plain, o.Locale.T("dashboard.status.unavailable")) || !hasAction(block.Targets, "network.configure") {
		t.Fatalf("headless summary must keep details in settings:\n%s", plain)
	}
	o.Busy = true
	core := overviewCoreCard(o, 56)
	if hasAction(core.Targets, "core.toggle") {
		t.Fatal("busy core exposed its status switch as actionable")
	}
	if block := overviewModeCard(o, 56); len(block.Targets) != 0 {
		t.Fatal("busy mode control retained an actionable target")
	}
}
