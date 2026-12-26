package tui

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestProfileImportNeedsVisibleInputAndFreshEnter(t *testing.T) {
	const source = "https://example.invalid/demo"
	for _, size := range [][2]int{{40, 16}, {80, 24}} {
		for _, tc := range []struct {
			name string
			msg  tea.Msg
		}{
			{"enter", special(tea.KeyEnter)},
			{"type", key("q")},
			{"paste", tea.PasteMsg{Content: "extra"}},
			{"escape", special(tea.KeyEscape)},
			{"clipboard", tea.ClipboardMsg{Selection: ansi.SystemClipboard, Content: "late"}},
		} {
			t.Run(fmt.Sprintf("%dx%d/%s", size[0], size[1], tc.name), func(t *testing.T) {
				m := profileNavigationModel(size[0], size[1])
				directionCleanup(t, &m)
				m, _ = update(m, special(tea.KeyEnd))
				if m.targetVisible("profiles.url") {
					t.Fatal("End did not move past the toolbar")
				}
				m, _ = update(m, key("a"))
				if m.focus != "profiles.url" || !m.inputVisible(m.focus) {
					t.Fatal("the import shortcut did not reveal its editor")
				}
				m, _ = update(m, tea.PasteMsg{Content: source})
				if tc.name == "clipboard" {
					m, _ = clickTarget(t, m, "profiles.url.paste")
					if !m.profileDialogs.urlPastePending || m.profilesUI.PasteDeadline.IsZero() {
						t.Fatal("paste button did not request the clipboard")
					}
				}
				for range 3 {
					m, _ = update(m, tea.MouseWheelMsg{X: 9, Y: 10, Button: tea.MouseWheelDown})
				}
				if m.targetVisible("profiles.url") {
					t.Fatal("expected the whole editor to be offscreen")
				}
				m, _ = update(m, tc.msg)
				if m.busy || m.quitting || m.profilesUI.URL.Value() != source {
					t.Fatal("a hidden editor submitted, changed the draft or triggered a shortcut")
				}
				switch tc.name {
				case "escape":
					if m.profilesUI.Editing || m.focus != "profiles.add" {
						t.Fatal("Escape failed to leave the hidden editor")
					}
				case "clipboard":
					if m.inputVisible("profiles.url") || m.profileDialogs.urlPastePending || !m.profilesUI.PasteDeadline.IsZero() {
						t.Fatal("a late clipboard response moved the viewport or remained pending")
					}
				default:
					if m.focus != "profiles.url" || !m.inputVisible(m.focus) {
						t.Fatal("first input did not reveal the full editor")
					}
					m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
					if m.busy {
						t.Fatal("held Enter started an import")
					}
					var cmd tea.Cmd
					m, cmd = update(m, special(tea.KeyEnter))
					if !m.busy || cmd == nil || !m.importingProfile() {
						t.Fatal("fresh Enter did not start the visible import")
					}
				}
			})
		}
	}
}

func TestProfileImportRejectsClippedAndTinyInputs(t *testing.T) {
	m := profileNavigationModel(40, 16)
	directionCleanup(t, &m)
	m, _ = update(m, key("a"))
	const source = "local.yaml"
	m, _ = update(m, tea.PasteMsg{Content: source})
	field := findTarget(t, m, "profiles.url")
	m.scroll = field.Y - dashboardGeometry(m.dashboardOptions()).Y + field.H - 1
	m.layout()
	if !m.targetVisible(m.focus) || m.inputVisible(m.focus) {
		t.Fatal("expected only the input border")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.busy || !m.inputVisible(m.focus) || m.profilesUI.URL.Value() != source {
		t.Fatal("Enter on a partial frame must only reveal it")
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 6})
	for _, msg := range []tea.Msg{key("x"), tea.PasteMsg{Content: "x"}, special(tea.KeyEnter)} {
		m, _ = update(m, msg)
		if m.busy || m.inputVisible(m.focus) || m.profilesUI.URL.Value() != source {
			t.Fatal("the resize notice allowed editing or submitting the hidden source")
		}
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.profilesUI.Editing || m.profilesUI.URL.Value() != source {
		t.Fatal("the resize notice trapped the editor or lost the draft")
	}
}

func TestProfileImportWrappedButtonsRevealSourceFirst(t *testing.T) {
	for _, id := range []string{"profiles.add", "profiles.url.paste"} {
		t.Run(id, func(t *testing.T) {
			m := profileNavigationModel(24, 16)
			directionCleanup(t, &m)
			m, _ = update(m, key("a"), paste("local.yaml"))
			bar := findTarget(t, m, "profiles.url")
			m.scroll = bar.Y - dashboardGeometry(m.dashboardOptions()).Y + bar.H
			m.layout()
			if m.targetVisible("profiles.url") {
				t.Fatal("the source must be above its wrapped buttons")
			}
			m, _ = clickTarget(t, m, id)
			if m.busy || m.profileDialogs.urlPastePending || m.focus != "profiles.url" || !m.inputVisible(m.focus) || m.profilesUI.URL.Value() != "local.yaml" {
				t.Fatal("clicking a wrapped action must reveal the source before submitting or requesting paste")
			}
		})
	}
}
