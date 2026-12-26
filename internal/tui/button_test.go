package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestHeaderButtonFocusDoesNotMoveOtherActionsOrHits(t *testing.T) {
	for _, size := range [][2]int{{30, 12}, {60, 20}, {80, 24}, {160, 45}, {216, 55}} {
		m := headerModel("logs", size[0], size[1])
		m.focus = "logs.clear"
		m.layout()
		first, second := findTarget(t, m, "logs.clear"), findTarget(t, m, "logs.follow")
		m.focus, m.hover = "logs.follow", "logs.clear"
		m.layout()
		if findTarget(t, m, "logs.clear") != first || findTarget(t, m, "logs.follow") != second {
			t.Fatalf("focus/hover moved header hit regions at %v", size)
		}
	}
}

func TestUnavailableProviderButtonsKeepTheirPlainHeaderSlots(t *testing.T) {
	for _, page := range []string{"proxies", "rules"} {
		for _, width := range []int{40, 80, 160} {
			m := headerModel(page, width, 24)
			m.noColor = true
			m.layout()
			id := page + ".providers"
			slot := findTarget(t, m, id)
			painted := func() string {
				row := strings.Split(ansi.Strip(m.screen), "\n")[slot.Y]
				return ansi.Cut(row, slot.X, slot.X+slot.W)
			}
			active := painted()
			if !strings.Contains(active, "[") || !strings.Contains(active, "]") {
				t.Fatalf("%s/%d: active button has no boundary: %q", page, width, active)
			}
			m.snapshot.Installed, m.snapshot.Service.Active, m.snapshot.Service.State = false, false, "inactive"
			m.layout()
			if got := painted(); got != strings.NewReplacer("[", " ", "]", " ").Replace(active) {
				t.Fatalf("%s/%d: disabled slot %q does not align with %q", page, width, got, active)
			}
			if hasAction(m.targets, id) || hasAction(m.focusTargets(), id) {
				t.Fatalf("%s/%d: disabled button has an active hit or keyboard target", page, width)
			}
		}
	}
}
