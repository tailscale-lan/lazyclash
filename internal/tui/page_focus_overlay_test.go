package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestPageNavigationCardFocusPreservesOverlappingTaskNotice(t *testing.T) {
	m := pageNavigationModel()
	m.snapshot.Installed = true
	m.focus = "overview.card.dashboard.control.routingMode"
	m.newJob("action")
	defer m.cancel()
	m.message = "Updating subscription; existing connections remain available while this task runs. The saved configuration remains available until the update finishes."
	m.syncNotification()
	m.notification.Items[0].ShowAfter = time.Time{} // Exercise the visible, long-running progress card.
	m.layout()

	o := m.navigationOptions()
	g := dashboardGeometry(o)
	// Choose a card from the actual layout whose focus border the notice
	// covers; shorter, independently flowing cards can move between columns.
	focused := false
	for _, card := range m.overviewCards() {
		bounds := card
		bounds.X += g.X
		bounds.Y += g.Y - m.scroll
		edges := []layout.Region{
			{X: bounds.X, Y: bounds.Y, W: bounds.W, H: 1},
			{X: bounds.X, Y: bounds.Y + bounds.H - 1, W: bounds.W, H: 1},
			{X: bounds.X, Y: bounds.Y, W: 1, H: bounds.H},
			{X: bounds.X + bounds.W - 1, Y: bounds.Y, W: 1, H: bounds.H},
		}
		for _, overlay := range notificationLayout(o) {
			for _, edge := range edges {
				if layout.Overlap(edge, overlay.Bounds) {
					m.focus, focused = card.ID, true
				}
			}
		}
		if focused {
			break
		}
	}
	if !focused {
		t.Fatal("fixture has no card focus border underneath the task notice")
	}
	m.layout()
	o = m.navigationOptions()
	g = dashboardGeometry(o)
	m.populatePageBody(&o)
	rows := strings.Split(m.screen, "\n")
	intersects := false
	for _, overlay := range notificationLayout(o) {
		for _, card := range m.overviewCards() {
			if card.ID != m.focus {
				continue
			}
			card.X += g.X
			card.Y += g.Y - m.scroll
			intersects = intersects || layout.Overlap(card, overlay.Bounds)
		}
		for offset, expected := range strings.Split(overlay.Content, "\n") {
			y := overlay.Bounds.Y + offset
			actual := ansi.Cut(rows[y], overlay.Bounds.X, overlay.Bounds.X+overlay.Bounds.W)
			if ansi.Strip(actual) != ansi.Strip(expected) {
				t.Fatalf("card focus overwrote task notice row %d: got %q, want %q", offset, ansi.Strip(actual), ansi.Strip(expected))
			}
		}
	}
	if !intersects {
		t.Fatal("fixture did not overlap the focused card and task notice")
	}
}
