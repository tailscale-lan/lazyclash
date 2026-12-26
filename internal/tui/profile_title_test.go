package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

func TestProfileTitleTooltipAndSelection(t *testing.T) {
	const name = "星海网络企业高级订阅套餐（亚太节点月付版） (2)"
	for _, tc := range []struct {
		width, height int
		pair          bool
	}{{40, 16, false}, {40, 16, true}, {96, 24, true}, {120, 32, true}} {
		t.Run(fmt.Sprintf("%dx%d/pair=%v", tc.width, tc.height, tc.pair), func(t *testing.T) {
			m, b := profileClickModel(t, true, false, false, false)
			m.colorProfile, m.noColor = colorprofile.TrueColor, false
			b.snapshot.ProfileDetails[1].Name = "\x1b[1m" + name + "\x1b[0m"
			if tc.pair {
				b.snapshot.Profiles = append(b.snapshot.Profiles, "second")
				b.snapshot.ProfileDetails = append(b.snapshot.ProfileDetails, profileFixtures("second")...)
				b.snapshot.ProfileDetails[2].Name = strings.Replace(name, "(2)", "(1)", 1)
			}
			m.adoptSnapshot(b.snapshot)
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			card := findTarget(t, m, "profile.0")
			at := card.TooltipTextRect()
			row := strings.Split(ansi.Strip(m.screen), "\n")[at.Min.Y]
			if label := ansi.Cut(row, at.Min.X, at.Max.X); !strings.HasSuffix(label, "… (2)") || m.tooltip.open != "" {
				t.Fatalf("expected a distinctive title without automatic help, got %q", label)
			}
			if tc.pair && findTarget(t, m, profiles.DragPrefix+"0").TooltipTextRect() != at {
				t.Fatal("dragging and F1 disagree on the title position")
			}
			m, _ = update(m, tea.MouseMotionMsg{X: at.Min.X, Y: at.Min.Y + 1})
			if m.tooltip.pointer.ID != "" {
				t.Fatal("card details opened a title tooltip")
			}
			m, _ = update(m, tea.MouseMotionMsg{X: at.Min.X, Y: at.Min.Y})
			if m.tooltip.pointer.Tooltip.Text != name || m.tooltip.open != "" {
				t.Fatal("the title should arm a delayed tooltip with the cleaned name")
			}
			m, _ = update(m, m.tooltip.generation)
			bounds := m.tooltip.bounds
			rows := strings.Split(ansi.Strip(m.screen), "\n")
			var shown string
			for _, row := range rows[bounds.Y : bounds.Y+bounds.H] {
				shown += strings.TrimSpace(ansi.Cut(row, bounds.X, bounds.X+bounds.W))
			}
			if strings.ReplaceAll(shown, " ", "") != strings.ReplaceAll(name, " ", "") || !strings.Contains(rows[m.height-1], m.tr("navigation.profiles.click")) {
				t.Fatalf("wrapped title %q, footer %q", shown, rows[m.height-1])
			}
			m, _ = update(m, special(tea.KeyEscape), special(tea.KeyF1))
			if m.focus != card.ID || !m.tooltip.keyboard || m.tooltip.bounds != bounds {
				t.Fatal("F1 should show the same name on the focused card")
			}
			point := tea.Mouse{X: at.Min.X, Y: at.Min.Y, Button: tea.MouseLeft}
			m, cmd := update(m, tea.MouseClickMsg(point))
			if m.profilesUI.Drag.Active() != tc.pair || m.tooltip.open != "" {
				t.Fatal("pressing the title did not dismiss the tooltip and preserve dragging")
			}
			if tc.pair {
				m, cmd = update(m, tea.MouseReleaseMsg(point))
			}
			m = finishProfileJob(t, m, cmd)
			if len(b.calls) != 1 || b.calls[0] != b.snapshot.Profiles[0] {
				t.Fatalf("clicking the title applied %v", b.calls)
			}
		})
	}
}

func TestProfileTitleTooltipCannotApplyAnObscuredNeighbor(t *testing.T) {
	m, b := profileClickModel(t, true, false, false, false)
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	b.snapshot.Profiles = []string{"Work", "Home"}
	b.snapshot.ProfileDetails = profileFixtures("Work", "Home")
	b.snapshot.Applied = "Work"
	b.snapshot.ProfileDetails[0].Name = strings.Repeat("大", 126)
	m.adoptSnapshot(b.snapshot)
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = update(m, special(tea.KeyF1))
	card := findTarget(t, m, "profile.1")
	at := tea.MouseMotionMsg{X: card.X + card.W/2, Y: card.Y + card.H - 1}
	m, _ = update(m, at)
	if m.targetVisible(card.ID) || strings.Contains(ansi.Strip(m.screen), "Home") || at.Y < m.tooltip.bounds.Y+m.tooltip.bounds.H {
		t.Fatal("expected just the lower part of Home below the open tooltip")
	}
	m, _ = update(m, tea.MouseClickMsg{X: at.X, Y: at.Y, Button: tea.MouseLeft})
	if m.busy || m.focus != card.ID || !m.targetVisible(card.ID) || m.tooltip.open != "" || len(b.calls) != 0 {
		t.Fatal("click should uncover Home without applying it")
	}
}

func TestProfileTitleAvoidsRedundantOrSensitiveTooltips(t *testing.T) {
	m := profilesPreview(false)
	t.Cleanup(m.cancel)
	m.snapshot.ProfileDetails[1].Name = "Office"
	m.snapshot.ProfileDetails[2].Name = "https://example.invalid/path?token=private"
	m, _ = update(m, tea.WindowSizeMsg{Width: 96, Height: 24})
	if strings.Contains(ansi.Strip(m.screen), "example.invalid") {
		t.Fatal("subscription address appeared as a display name")
	}
	for _, id := range []string{"profile.0", "profile.1", profiles.DragPrefix + "0", profiles.DragPrefix + "1"} {
		if findTarget(t, m, id).Tooltip.Text != "" {
			t.Fatalf("%s has unnecessary name help", id)
		}
	}
}

func TestProfileTitleF1RevealsClippedName(t *testing.T) {
	m := profilesPreview(false)
	t.Cleanup(m.cancel)
	m.snapshot.ProfileDetails[1].Name = strings.Repeat("长名称", 8) + " (12)"
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
	grid := m.profileView().Grid(dashboardBodyWidth(m.dashboardOptions()))
	m.scroll = grid.Card(0).Y + 1
	m.layout()
	card := findTarget(t, m, "profile.0")
	if card.Tooltip.Text != "" || m.tooltip.offscreen.ID != card.ID {
		t.Fatal("a clipped name should have only an offscreen keyboard hint")
	}
	m, _ = update(m, special(tea.KeyF1))
	if m.tooltip.open != card.ID || m.tooltip.bounds.H == 0 || m.scroll >= grid.Card(0).Y+1 || m.busy {
		t.Fatal("F1 should bring the hidden title into view and show its full name")
	}
}
