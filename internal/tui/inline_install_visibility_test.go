package tui

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func inlineScrolledAway(t *testing.T, id string, height int) Model {
	t.Helper()
	m := ready(&fakeBackend{})
	m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 45})
	if id != "setup.install" {
		m, _ = clickTarget(t, m, "setup.version")
		choice, value := tea.KeyDown, "v1.19.33"
		if id == "setup.local" {
			choice, value = tea.KeyEnd, "/tmp/fixture-mihomo"
		}
		m, _ = update(m, special(choice))
		m, _ = update(m, special(tea.KeyEnter))
		m, _ = update(m, tea.PasteMsg{Content: value})
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: height})
	findTarget(t, m, id)
	for range 3 {
		m, _ = update(m, tea.MouseWheelMsg{X: 8, Y: 6, Button: tea.MouseWheelUp})
	}
	if m.focus != id || m.targetVisible(id) || !m.inlineCanInstall() {
		t.Fatalf("expected a hidden, enabled %s with focus, got %s", id, m.focus)
	}
	return m
}

func TestInlineInstallOffscreenActivationOnlyReveals(t *testing.T) {
	for _, height := range []int{10, 12} {
		for _, tc := range []struct {
			id, job string
			key     rune
		}{
			{"setup.install", "resolve", tea.KeyEnter},
			{"setup.install", "resolve", tea.KeySpace},
			{"setup.local", "prepare", tea.KeyEnter},
			{"setup.version-input", "resolve", tea.KeyEnter},
		} {
			press := special(tc.key)
			t.Run(fmt.Sprintf("%d/%s/%s", height, tc.id, press.String()), func(t *testing.T) {
				m := inlineScrolledAway(t, tc.id, height)
				directionCleanup(t, &m)
				job := m.id
				repeat := press
				repeat.IsRepeat = true
				for _, msg := range []tea.KeyPressMsg{repeat, press, repeat} {
					m, _ = update(m, msg)
					if m.focus != tc.id || m.busy || m.id != job || m.wizard.InstallRequested {
						t.Fatal("hidden or repeated activation requested an installation")
					}
				}
				findTarget(t, m, tc.id)
				m, _ = update(m, press)
				if !m.busy || !m.wizard.InstallRequested || m.job != tc.job {
					t.Fatalf("fresh activation of visible %s did not start %s", tc.id, tc.job)
				}
			})
		}
	}
}

func TestInlineInstallHiddenEditsDoNotChangeDraft(t *testing.T) {
	for _, msg := range []tea.Msg{key("x"), special(tea.KeySpace), tea.PasteMsg{Content: "/other"}, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}} {
		m := inlineScrolledAway(t, "setup.local", 10)
		directionCleanup(t, &m)
		draft := m.wizard.Local.Value()
		m, _ = update(m, msg)
		if !m.inputVisible("setup.local") || m.wizard.Local.Value() != draft || m.busy || m.wizard.InstallRequested {
			t.Fatalf("%T must only reveal the input", msg)
		}
		m, _ = update(m, key("x"))
		if m.wizard.Local.Value() != draft+"x" {
			t.Fatal("visible editor did not resume typing")
		}
	}

	m := inlineScrolledAway(t, "setup.local", 10)
	directionCleanup(t, &m)
	draft := m.wizard.Local.Value()
	m, _ = update(m, special(tea.KeyEscape))
	if m.focus != "menu" || m.wizard.Local.Value() != draft || m.busy {
		t.Fatal("Escape did not leave the hidden input with its draft intact")
	}
}

func TestInlineInstallClippedEditorRejectsEditsAndSubmission(t *testing.T) {
	m := inlineScrolledAway(t, "setup.local", 10)
	directionCleanup(t, &m)
	m, _ = update(m, special(tea.KeyEnter))
	id, draft := m.focus, m.wizard.Local.Value()
	for _, msg := range []tea.Msg{tea.PasteMsg{Content: "hidden"}, special(tea.KeyEnter)} {
		// A clipped input can retain a mouse hit without the editable row.
		for i, hit := range m.targets {
			if hit.ID == id {
				m.targets[i], _ = layout.Clip(hit, hit.X, hit.Y, hit.W-1, hit.H)
			}
		}
		if !m.targetVisible(id) || m.inputVisible(id) {
			t.Fatal("expected a partial input")
		}
		m, _ = update(m, msg)
		if !m.inputVisible(id) || m.wizard.Local.Value() != draft || m.busy || m.wizard.InstallRequested {
			t.Fatalf("%T reached a clipped input", msg)
		}
	}
}

func TestInlineInstallCoveredEditorRespectsNotice(t *testing.T) {
	m := inlineScrolledAway(t, "setup.version-input", 10)
	directionCleanup(t, &m)
	id, draft := m.focus, m.wizard.Version.Value()
	m.scroll = m.total
	m.notification.Items = []notice.Item{{ID: 1, Page: m.page, Kind: "error", Message: "Refresh failed", Details: "Try again."}}
	m.layout()
	if m.targetVisible(id) || notice.Covering(m.notification.Overlays, id) == "" {
		t.Fatal("expected a notice covering the input")
	}
	m, _ = update(m, paste("hidden"), special(tea.KeyEnter))
	if m.focus != "notification.close.1" || m.busy || m.wizard.InstallRequested || m.wizard.Version.Value() != draft {
		t.Fatal("editing or activation reached through the notice")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.focus != id || !m.inputVisible(id) || m.busy {
		t.Fatal("closing the notice did not restore the visible input")
	}
}
