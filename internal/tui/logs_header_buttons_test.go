package tui

import (
	"testing"

	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/i18n"
)

func TestLogsHeaderButtonsOnlyActivateOnTheirRow(t *testing.T) {
	m := redesignedLogsModel(160, 32, 10)
	defer m.stopRuntime()
	m.colorProfile, m.noColor = colorprofile.TrueColor, false
	m.locale = i18n.New(i18n.English)
	m.layout()
	follow, clear := findTarget(t, m, "logs.follow"), findTarget(t, m, "logs.clear")
	generation, ctx := m.runtime.generation, m.runtime.ctx
	m = clickAroundHeader(t, m, clear, follow)
	if m.logs.Reading().Paused || m.logs.Reading().Retained != 10 {
		t.Fatal("click on the old edge rows activated a log button")
	}
	m, _ = click(m, follow)
	if !m.logs.Reading().Paused {
		t.Fatal("the button row did not pause")
	}
	if resume, gotClear := findTarget(t, m, "logs.follow"), findTarget(t, m, "logs.clear"); resume != follow || gotClear != clear {
		t.Fatalf("switching Pause to Resume shifted the buttons: %+v %+v → %+v %+v", follow, clear, resume, gotClear)
	}
	m, _ = click(m, clear)
	if m.logs.Reading().Frozen != 0 || m.logs.Reading().Retained != 0 || !m.logs.Reading().Paused ||
		hasAction(m.targets, "logs.clear") || m.runtime.generation != generation || ctx.Err() != nil {
		t.Fatal("clear should remove only cached logs, preserve capture and pause, and then become disabled")
	}
	m, _ = clickTarget(t, m, "logs.follow")
	if m.logs.Reading().Paused {
		t.Fatal("the button row did not resume display")
	}
}
