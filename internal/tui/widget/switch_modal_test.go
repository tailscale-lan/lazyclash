package widget

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// A dimmed dashboard is composited onto an opaque backdrop before the modal
// is painted. Keep the selected switch shape while dimming the colors so a
// settings modal does not turn every background switch into a square pixel
// track.
func TestSwitchCapsuleSurvivesDimmedBackdrop(t *testing.T) {
	for _, on := range []bool{false, true} {
		view := (Switch{On: on}).View(SwitchOptions{Capsule: true, Dim: true})
		plain := ansi.Strip(theme.Backdrop(view))
		if !strings.Contains(plain, "\ue0b6") || !strings.Contains(plain, "\ue0b4") {
			t.Fatalf("on=%t lost capsule glyphs when dimmed: %q", on, plain)
		}
		if strings.Contains(plain, "░") {
			t.Fatalf("on=%t fell back to pixel track when dimmed: %q", on, plain)
		}
	}
}
