package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
)

func TestCoreCardMouseOnlyActivatesTheServiceButton(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, active := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/active=%t", language, active), func(t *testing.T) {
				m, b := coreToggleTestModel(t, active)
				defer m.stopRuntime()
				m.locale = i18n.New(language)
				m.width = 80 // Exercise the read-only uptime beside the other card details.
				m.snapshot.Service.StartedAt = time.Now().Add(-time.Hour)
				m.layout()
				hit := findTarget(t, m, "core.toggle")
				calls := 0
				action := "start"
				if active {
					action = "stop"
				}
				b.control = func(_ context.Context, got string) error {
					calls++
					if got != action {
						t.Fatalf("clicked button requested %q, want %q", got, action)
					}
					return nil
				}

				fields := []string{"Mihomo"}
				if active {
					fields = append(fields, "● "+m.tr("dashboard.status.running"), "01:00:00")
				} else {
					fields = append(fields, "○ "+m.tr("dashboard.status.stopped"))
				}
				g := dashboardGeometry(m.navigationOptions())
				for _, field := range fields {
					found := false
					for y, row := range strings.Split(m.screen, "\n") {
						body := ansi.Strip(ansi.Cut(row, g.X, g.X+g.Width))
						prefix, _, ok := strings.Cut(body, field)
						if !ok {
							continue
						}
						found = true
						m, _ = update(m, tea.MouseClickMsg{X: g.X + ansi.StringWidth(prefix), Y: y, Button: tea.MouseLeft})
						if m.busy || calls != 0 || b.reads != 0 {
							t.Fatalf("clicking read-only %q issued a service operation", field)
						}
						break
					}
					if !found {
						t.Fatalf("missing read-only field %q", field)
					}
				}
				m, cmd := update(m, tea.MouseClickMsg{X: hit.X + hit.W - 1, Y: hit.Y, Button: tea.MouseLeft})
				if cmd == nil || !m.busy || m.focus != "core.toggle" || calls != 0 {
					t.Fatal("clicking the button did not queue the action")
				}
				actionCmd(t, cmd)()
				if calls != 1 {
					t.Fatalf("button issued %d service requests, want one", calls)
				}
			})
		}
	}
}

func TestNarrowCoreActionStaysWholeAndSeparateFromStatus(t *testing.T) {
	m, _ := coreToggleTestModel(t, true)
	defer m.stopRuntime()
	m.noColor, m.width, m.height = true, 20, 40
	m.layout()
	hit := findTarget(t, m, "core.toggle")
	lines := strings.Split(ansi.Strip(m.screen), "\n")
	face := ansi.Cut(lines[hit.Y], hit.X, hit.X+hit.W)
	want := "›[" + m.tr("dashboard.core.stop") + "]"
	if strings.TrimSpace(face) != want || !strings.Contains(lines[hit.Y-1], "● "+m.tr("dashboard.status.running")) {
		t.Fatalf("expected a complete action below the observation: %q", lines)
	}
	for _, x := range []int{hit.X - 1, hit.X + hit.W} {
		outside, _ := update(m, tea.MouseClickMsg{X: x, Y: hit.Y, Button: tea.MouseLeft})
		if outside.busy {
			t.Fatalf("blank cell at %d activated the service", x)
		}
	}
	inside, _ := update(m, tea.MouseClickMsg{X: hit.X + hit.W - 1, Y: hit.Y, Button: tea.MouseLeft})
	if !inside.busy {
		t.Fatal("clicking the last painted cell missed the button")
	}
	next, _ := update(m, special(tea.KeyTab))
	back, _ := update(next, shiftTab())
	if next.focus == "core.toggle" || back.focus != "core.toggle" {
		t.Fatalf("service button should occupy one Tab stop, got %q then %q", next.focus, back.focus)
	}
}
