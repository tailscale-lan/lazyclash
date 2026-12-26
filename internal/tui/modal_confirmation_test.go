package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func confirmationModel(t *testing.T, prefix string) Model {
	t.Helper()
	if prefix == "linger" {
		m, _ := lingerModel(t)
		m, _ = update(m, special(tea.KeyEnter))
		return m
	}
	if prefix == "tun" {
		m := ready(hostTUNBackend())
		t.Cleanup(m.stopRuntime)
		m.width, m.height = 120, 32
		m.activate("tun.toggle")
		m.layout()
		return m
	}
	m := connectionsModel(t, &fakeBackend{})
	m, _ = clickTarget(t, m, "conn.close-all")
	return m
}

func checkConfirmationFocus(t *testing.T, m Model, prefix, action string) {
	t.Helper()
	open, focus := m.connections.Confirming, m.focus
	if prefix == "linger" {
		open, focus = m.form == lingerForm, m.lingerFocus
	}
	if prefix == "tun" {
		open, focus = m.form == "tun-confirm", m.tunFocus
	}
	if !open || m.busy || focus != prefix+"."+action {
		t.Fatalf("expected %s.%s, got focus=%q open=%v busy=%v", prefix, action, focus, open, m.busy)
	}
}

func TestConfirmationTraversalAndRepeat(t *testing.T) {
	for _, prefix := range []string{"tun", "conn", "linger"} {
		t.Run(prefix, func(t *testing.T) {
			m := confirmationModel(t, prefix)
			checkConfirmationFocus(t, m, prefix, "cancel")
			for _, width := range []int{120, 24} {
				m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 40})
				cancel, confirm := findTarget(t, m, prefix+".cancel"), findTarget(t, m, prefix+".confirm")
				if width == 24 {
					if cancel.Y+1 != confirm.Y || cancel.X != confirm.X || cancel.W != confirm.W {
						t.Fatalf("stacked buttons out of order: %+v %+v", cancel, confirm)
					}
				} else if cancel.Y != confirm.Y || cancel.X+cancel.W > confirm.X {
					t.Fatalf("horizontal buttons out of order: %+v %+v", cancel, confirm)
				}
				for _, mod := range []tea.KeyMod{0, tea.ModShift} {
					tab := tea.KeyPressMsg{Code: tea.KeyTab, Mod: mod}
					m, _ = update(m, tab)
					checkConfirmationFocus(t, m, prefix, "confirm")
					for _, k := range []tea.KeyPressMsg{special(tea.KeyEnter), key("y"), special(tea.KeySpace), tab} {
						k.IsRepeat = true
						m, _ = update(m, k)
						checkConfirmationFocus(t, m, prefix, "confirm")
					}
					m, _ = update(m, tab)
					checkConfirmationFocus(t, m, prefix, "cancel")
				}
			}
		})
	}
}

func TestConfirmationResizeInvalidatesDestructiveFocus(t *testing.T) {
	for _, prefix := range []string{"tun", "conn", "linger"} {
		t.Run(prefix, func(t *testing.T) {
			m := confirmationModel(t, prefix)
			m, _ = update(m, special(tea.KeyTab))
			checkConfirmationFocus(t, m, prefix, "confirm")
			m, _ = update(m, tea.WindowSizeMsg{Width: 16, Height: 5})
			if hasAction(m.targets, prefix+".confirm") {
				t.Fatal("resize notice retained destructive mouse target")
			}
			for _, k := range []tea.KeyPressMsg{special(tea.KeyEnter), key("y"), special(tea.KeySpace)} {
				m, _ = update(m, k)
				if m.busy || (!m.connections.Confirming && m.form == "") {
					t.Fatal("resize notice accepted a confirmation key")
				}
			}
			m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
			checkConfirmationFocus(t, m, prefix, "cancel")
			m, _ = update(m, special(tea.KeyEnter))
			if m.busy || m.connections.Confirming || m.form != "" {
				t.Fatal("Enter after restoring the window should safely cancel")
			}
		})
	}
}
