package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestClippedNodeRequiresVisibleName(t *testing.T) {
	for _, height := range []int{21, 24, 32} {
		for _, action := range []string{"enter", "click", "edge"} {
			t.Run(fmt.Sprintf("120x%d/%s", height, action), func(t *testing.T) {
				m := proxyHoverModel(t, 64)
				m.noColor, m.colorProfile = false, colorprofile.TrueColor
				m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: height})
				m, _ = update(m, special(tea.KeyDown))
				next := tea.KeyDown
				grid := m.proxyFrame().Grid(dashboardBodyWidth(m.dashboardOptions()))
				if grid.CardPadding > 0 {
					next = tea.KeyRight
				}
				m, _ = update(m, special(next))
				id := m.focus
				_, group, name, ok := m.proxyFrame().AtFocus()
				if !ok || name == "" || name == group.Now {
					t.Fatalf("expected an unselected node, got %q", id)
				}
				// A three-line wheel step should place the title behind the
				// pinned heading, regardless of directory or card spacing.
				card := listSearchTarget(t, m.contentTargets(), id)
				m.scroll = card.Anchor().Y - 3
				m, _ = update(m, tea.MouseWheelMsg{X: 110, Y: 8, Button: tea.MouseWheelDown})
				if m.targetVisible(id) || strings.Contains(ansi.Strip(m.screen), name) || !strings.Contains(ansi.Strip(m.screen), "Enter 定位") {
					t.Fatalf("expected a clipped card under the pinned heading:\n%s", ansi.Strip(m.screen))
				}
				if action == "enter" {
					m, _ = update(m, special(tea.KeyEnter))
				} else {
					var body layout.Region
					for _, r := range m.targets {
						if r.ID == id && (body.ID == "" || action == "edge" && r.X > body.X) {
							body = r
						}
					}
					if !body.PointerOnly {
						t.Fatalf("expected a clickable fragment for %q, got %+v", id, body)
					}
					m, _ = click(m, body)
				}
				if m.focus != id || !m.targetVisible(id) || !strings.Contains(ansi.Strip(m.screen), name) ||
					m.busy || m.proxies.PendingNode != "" || m.snapshot.Groups[0].Now != group.Now {
					t.Fatalf("first action should only reveal %q:\n%s", name, ansi.Strip(m.screen))
				}
				m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
				if m.busy {
					t.Fatal("key repeat selected the revealed node")
				}
				m, cmd := update(m, special(tea.KeyEnter))
				if cmd == nil || !m.busy || m.proxies.PendingNode != name {
					t.Fatal("a fresh press should select the revealed node")
				}
			})
		}
	}
}

func TestTooltipCoveringNextNodeMustCloseBeforeSelection(t *testing.T) {
	m := proxyHoverModel(t, 64)
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	name := strings.Repeat("香港Ab", 18) + "尾"
	m.snapshot.Groups[0].All[1] = name
	m.snapshot.Proxies[name] = controller.Proxy{Name: name, Type: "Shadowsocks"}
	prepareProxyTestDirectory(&m)
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 24})
	m.focus = "node.0.1"
	m.layout()
	card := findTarget(t, m, m.focus)
	m, _ = update(m, special(tea.KeyDown))
	_, _, node, _ := m.proxyFrame().AtFocus()
	m, _ = update(m, tea.MouseMotionMsg{X: card.X + 3, Y: card.Anchor().Y})
	m, _ = update(m, m.tooltip.generation)
	if m.targetVisible(m.focus) || strings.Contains(ansi.Strip(m.screen), node) {
		t.Fatalf("expected the tooltip to cover %q", node)
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.busy || m.tooltip.open != "" || !m.targetVisible(m.focus) {
		t.Fatal("Enter should only uncover the focused node")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.proxies.PendingNode != node {
		t.Fatal("a fresh Enter should select the visible node")
	}
}

func scrolledProfileModel(t *testing.T, width, height, steps int) (Model, *profileClickBackend) {
	t.Helper()
	m, b := profileClickModel(t, true, false, false, false)
	names := []string{"Work", "Home"}
	for i := range 12 {
		names = append(names, fmt.Sprintf("extra-%d", i))
	}
	b.snapshot.Profiles, b.snapshot.ProfileDetails = names, profileFixtures(names...)
	b.snapshot.Applied = "Work"
	m.adoptSnapshot(b.snapshot)
	m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: height})
	for range steps {
		m, _ = update(m, tea.MouseWheelMsg{X: width - 10, Y: 8, Button: tea.MouseWheelDown})
	}
	return m, b
}

func TestClippedProfileContextMenuCannotBypassNotice(t *testing.T) {
	for _, tc := range []struct {
		width, height, steps int
		clipped              bool
	}{{80, 24, 4, true}, {40, 16, 3, false}} {
		t.Run(fmt.Sprint(tc.width), func(t *testing.T) {
			m, b := scrolledProfileModel(t, tc.width, tc.height, tc.steps)
			const id = "profile.1"
			card := findTarget(t, m, id)
			publishNotice(&m, "profile.refresh", "error", "Subscription update failed")
			closeID := notice.Covering(m.notification.Overlays, id)
			x, y := card.X+1, card.Y+card.H-1
			if card.PointerOnly != tc.clipped || closeID == "" || m.notification.Covers(x, y) || strings.Contains(ansi.Strip(m.screen), "Home") {
				t.Fatal("expected a hidden title with an uncovered cell beside the notification")
			}
			m, _ = update(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight})
			if m.menu.IsOpen() || m.focus != closeID || m.notification.restoreFocus != id {
				t.Fatalf("right click bypassed the covering notification: focus=%q menu=%t", m.focus, m.menu.IsOpen())
			}
			m, _ = update(m, special(tea.KeyEnter))
			if m.focus != id || m.menu.IsOpen() || m.busy || m.form != "" || len(b.calls) > 0 || m.snapshot.Applied != "Work" {
				t.Fatal("closing the notice should only restore focus")
			}
		})
	}
}

func TestClippedProfileClickRevealsBeforeApplying(t *testing.T) {
	for _, size := range [][3]int{{40, 16, 4}, {80, 24, 4}, {96, 24, 2}, {120, 32, 2}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m, b := scrolledProfileModel(t, size[0], size[1], size[2])
			const id = "profile.1"
			body := findTarget(t, m, id)
			if !body.PointerOnly || strings.Contains(ansi.Strip(m.screen), "Home") {
				t.Fatalf("expected just the card's details:\n%s", ansi.Strip(m.screen))
			}
			m, _ = update(m, tea.MouseMotionMsg{X: body.X + body.W/2, Y: body.Y})
			if !strings.Contains(ansi.Strip(m.screen), "Click Locate") {
				t.Fatalf("missing actual click action:\n%s", ansi.Strip(m.screen))
			}
			if size[0] == 40 {
				m, _ = update(m, tea.MouseClickMsg{X: body.X, Y: body.Y, Button: tea.MouseRight})
			} else {
				m, _ = click(m, body)
			}
			if !m.targetVisible(id) || m.focus != id || m.busy || m.menu.IsOpen() || m.form != "" || len(b.calls) > 0 || m.snapshot.Applied != "Work" || !strings.Contains(ansi.Strip(m.screen), "Home") {
				t.Fatalf("first click should only show Home:\n%s", ansi.Strip(m.screen))
			}
			m, cmd := clickTarget(t, m, id)
			m = finishProfileJob(t, m, cmd)
			if len(b.calls) != 1 || b.calls[0] != "Home" || m.snapshot.Applied != "Home" {
				t.Fatalf("visible card should apply Home once, calls=%v", b.calls)
			}
		})
	}
}

func TestClippedTallProfileRevealsTitleOnNavigation(t *testing.T) {
	m := profileNavigationModel(40, 8)
	t.Cleanup(m.cancel)
	info := &m.snapshot.ProfileDetails[2]
	info.Validated = false
	info.ValidationFailure.Code = "diagnostic.config.validationGeoSite"
	m.layout()
	m, _ = update(m, special(tea.KeyDown))
	if m.focus != "profile.1" || !m.targetVisible(m.focus) || !strings.Contains(ansi.Strip(m.screen), info.Name) {
		t.Fatalf("navigating to an oversized card hid the title:\n%s", ansi.Strip(m.screen))
	}
}
