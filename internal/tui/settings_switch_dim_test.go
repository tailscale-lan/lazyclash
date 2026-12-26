package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func TestSettingsModalKeepsDimmedCapsuleSwitchShape(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.switchGlyphs = switchGlyphs{left: true, right: true}
	m.page, m.settings.Tab, m.focus = "settings", settings.Access, settings.AllowLANToggleID
	m.width, m.height = 160, 45
	m.layout()
	hit := findTarget(t, m, settings.AllowLANToggleID)

	m.openNetwork("lan")
	m.layout()
	row := ansi.Strip(ansi.Cut(strings.Split(m.screen, "\n")[hit.Y], hit.X, hit.X+hit.W))
	if want := " \ue0b6\ue0b4 \ue0b4 "; row != want {
		t.Fatalf("dimmed switch = %q, want capsule %q", row, want)
	}
	cells := themeViewCells(m)
	if cells.CellAt(hit.X+2, hit.Y).Style.Fg == cells.CellAt(hit.X+4, hit.Y).Style.Fg {
		t.Fatal("dimmed capsule lost thumb and rail contrast")
	}
}
