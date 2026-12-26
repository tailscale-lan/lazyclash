package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestExclusiveKeyHintsExplainToggleRequiresEscape(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, kind := range []string{"menu", "confirmation"} {
			m, _ := profileClickModel(t, true, true, false, false)
			if kind == "menu" {
				m = profileMenuRightClick(t, m, "profile.0")
			} else {
				m = connectionsModel(t, &fakeBackend{})
				m.connectionActivate("conn.close-all")
			}
			m.locale = i18n.New(language)
			m.layout()
			footer := ansi.Strip(strings.Split(m.screen, "\n")[m.height-1])
			if !strings.Contains(footer, m.tr("dashboard.footer.hideHintsAfterClose")) || strings.Contains(footer, m.tr("dashboard.footer.quit")) {
				t.Fatalf("%s advertised unavailable global shortcuts: %s", kind, footer)
			}
			m, _ = update(m, ctrlT(), key("q"))
			if m.keyHints.hidden || m.quitting || kind == "menu" && !m.menu.IsOpen() || kind == "confirmation" && !m.connections.Confirming {
				t.Fatal("exclusive input did not retain Ctrl+T and q")
			}
			m, _ = update(m, special(tea.KeyEscape))
			m, save := update(m, ctrlT())
			m = finishKeyHintsSave(t, m, save)
			if !m.keyHints.hidden {
				t.Fatal("Esc then Ctrl+T did not hide hints")
			}
		}
	}
}

func TestMenusWithoutEnabledActionsDoNotAdvertiseEnter(t *testing.T) {
	m := ready(&fakeBackend{})
	m.menu.Show([]widget.MenuItem{{ID: "disabled", DisabledReason: "unavailable"}}, 0, 0)
	if strings.Contains(m.contextHelp(), "Enter") || m.menu.Key(special(tea.KeyEnter)).Action != "" {
		t.Fatal("disabled menu advertised or activated an unavailable action")
	}
}

func TestNarrowExclusiveKeyHintsDoNotAdvertiseGlobalToggle(t *testing.T) {
	for _, o := range []dashboardOptions{
		{Width: 12, EditingInput: true},
		{Width: 12, OverlayOwnsKeys: true},
	} {
		line, _ := dashboardKeyHints(o)
		if got := ansi.Strip(line); got != "Esc" {
			t.Fatalf("narrow exclusive input advertised unavailable toggle: %q", got)
		}
	}
}

func TestBusyProfileInputDoesNotAdvertiseImport(t *testing.T) {
	m, _ := profileClickModel(t, true, true, false, false)
	m.focus, m.busy = "profiles.url", true
	m.profilesUI.URL.SetValue("https://example.invalid/sub")
	if strings.Contains(m.contextHelp(), "Enter") {
		t.Fatal("busy URL field advertised an import it cannot accept")
	}
	if handled, _ := m.profileURLKey(special(tea.KeyEnter)); handled {
		t.Fatal("busy URL field unexpectedly handled import")
	}
	m.busy = false
	if m.contextHelp() != m.tr("navigation.profiles.importing") {
		t.Fatal("ready URL field did not restore its import hint")
	}
}

func TestNotificationHintsFollowTheFocusedAction(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m := ready(&fakeBackend{})
		m.locale, m.busy = i18n.New(language), true
		for _, test := range []struct{ id, hint string }{
			{"notification.details.1", "details"}, {"notification.close.1", "dismiss"},
			{"notification.cancel.1", "cancel"},
		} {
			m.focus = test.id
			if !strings.HasPrefix(m.contextHelp(), m.tr("notification.hints."+test.hint)) {
				t.Fatalf("notification action %s retained page or busy hints", test.id)
			}
		}

	}
}

func TestPortsHintsDistinguishCancelReviewAndApply(t *testing.T) {
	m := portsModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
	if strings.Contains(m.contextHelp(), "Enter") {
		t.Fatal("unchanged port fields should not advertise review")
	}
	m.network.Mixed.SetValue("8888")
	m.layout()
	for _, id := range []string{"ports.mixed", "ports.http", "ports.save", "ports.cancel"} {
		m.network.Focus = id
		label := m.tr("profile_settings.save")
		if id == "ports.cancel" {
			label = m.tr("ports.cancel")
		}
		if !strings.HasPrefix(m.contextHelp(), "Enter "+label+" · ") {
			t.Fatalf("%s advertises a different action: %s", id, m.contextHelp())
		}
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.network.Open || m.busy {
		t.Fatal("Enter on cancel did not just close the port dialog")
	}
	m = reviewPorts(t, portsModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}}))
	m.network.Focus = "ports.back"
	if !strings.HasPrefix(m.contextHelp(), "Enter "+m.tr("ports.back_edit")+" · ") {
		t.Fatal("port review back button advertised applying changes")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.network.Step != "edit" || m.busy {
		t.Fatal("back button applied instead of returning to edit")
	}
}

func TestDialogHintsUseOneScreenRowAndRespectVisibility(t *testing.T) {
	for _, kind := range []string{"terminal", "terminal-port", "wizard", "providers", "profile-delete"} {
		t.Run(kind, func(t *testing.T) {
			m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true, Profiles: []string{"work"}}})
			var button, hint string
			switch kind {
			case "terminal", "terminal-port":
				load := m.openNetwork("terminal")
				m, _ = update(m, actionCmd(t, load)())
				button, hint = "ports.cancel", "Enter "+m.tr("access.proxyTitle")
				if kind == "terminal-port" {
					m.openTerminalPorts()
					m.network.Mixed.SetValue("8888")
					hint = "Enter " + m.tr("network.terminalConfig.confirm")
				}
			case "wizard":
				m.openDownloads()
				button, hint = "back", "Esc"
			case "providers":
				m, _ = ruleProvidersModel(t, 2)
				m.focus = "providers.back"
				button, hint = m.focus, "Enter "+m.tr("providers.close")
			case "profile-delete":
				m.openProfileDelete("work")
				button, hint = deleteCancel, "Enter "+m.tr("profiles.create_cancel")
			}
			for _, size := range [][2]int{{130, 36}, {40, 16}} {
				m.width, m.height = size[0], size[1]
				for _, hidden := range []bool{false, true} {
					m.keyHints.hidden = hidden
					m.layout()
					hit := findTarget(t, m, button)
					screen := ansi.Strip(m.screen)
					rows := strings.Split(screen, "\n")
					if hidden {
						if strings.Contains(screen, hint) {
							t.Fatalf("hidden hint %q was displayed:\n%s", hint, screen)
						}
					} else if hit.Y >= m.height-1 || !strings.Contains(rows[m.height-1], hint) || strings.Contains(strings.Join(rows[:m.height-1], "\n"), hint) {
						t.Fatalf("%dx%d: expected %q only in the last row:\n%s", m.width, m.height, hint, screen)
					}
				}
			}
		})
	}
}
