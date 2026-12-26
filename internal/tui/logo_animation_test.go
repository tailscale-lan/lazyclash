package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
)

func TestSidebarLogoIsClickableWithoutBecomingATabStop(t *testing.T) {
	m := ready(&fakeBackend{})
	m.width, m.height = 120, 24
	m.layout()
	logoHit := findTarget(t, m, "logo")
	if logoHit.X != 0 || logoHit.Y != dashboardGeometry(m.dashboardOptions()).HeaderY || logoHit.W != frame.SidebarWidth {
		t.Fatalf("unexpected logo target: %+v", logoHit)
	}
	for _, target := range m.focusTargets() {
		if target.ID == "logo" {
			t.Fatal("the logo uses a sidebar shortcut, not a separate Tab stop")
		}
	}
	if !strings.Contains(ansi.Strip(m.screen), "lazyClash") {
		t.Fatal("static logo missing from sidebar")
	}
}
