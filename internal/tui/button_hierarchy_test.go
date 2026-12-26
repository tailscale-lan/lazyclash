package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func expectActionFill(t *testing.T, m Model, id, label, fill string) {
	t.Helper()
	r := findTarget(t, m, id)
	canvas := themeViewCells(m)
	expectThemeColor(t, id+" face", canvas.CellAt(r.X+r.W-1, r.Y).Style.Bg, fill)
	row := ansi.Cut(strings.Split(m.screen, "\n")[r.Y], r.X, r.X+r.W)
	if !strings.Contains(ansi.Strip(row), label) {
		t.Errorf("%s face omitted %q: %q", id, label, ansi.Strip(row))
	}
}

func TestCompactIconsChangeOnlyForegroundOnHover(t *testing.T) {
	for _, tc := range []struct {
		page, id, glyph, hover string
	}{
		{"proxies", "proxies.providers", widget.IconCollection, theme.Accent},
		{"rules", "rules.providers", widget.IconCollection, theme.Accent},
		{"settings", "network.returnOverview", "‹", theme.Accent},
		{"connections", "conn.pause", "Ⅱ", theme.Accent},
		{"connections", "conn.close-all", "×", theme.Error},
		{"logs", "core.start", "▶", theme.Success},
		{"logs", "card.install", "↓", theme.Accent},
		{"logs", "logs.clear", "×", theme.Error},
		{"logs", "logs.follow", "▶", theme.Accent},
		{"logs", "logs.search", "/", theme.Accent},
		{"logs", "logs.latest", "↓", theme.Accent},
		{"profiles", "profiles.update-all", "↻", theme.Accent},
	} {
		t.Run(tc.id, func(t *testing.T) {
			m := headerModel(tc.page, 20, 18)
			m.locale = i18n.New(i18n.English)
			m.noColor, m.colorProfile, m.theme = false, colorprofile.TrueColor, prefs.ThemeDark
			if tc.id == "core.start" || tc.id == "card.install" {
				m.snapshot.Service.Active, m.snapshot.Service.State = false, "inactive"
				m.snapshot.ConfigReady, m.snapshot.Installed = true, tc.id == "core.start"
			}
			if tc.page == "settings" {
				m.settings.Shortcut = "settings.network"
			}
			m.layout()
			hit := findTarget(t, m, tc.id)
			for _, hover := range []bool{false, true} {
				ink := theme.Muted
				if hover {
					m.hover, ink = tc.id, tc.hover
					m.layout()
				}
				if findTarget(t, m, tc.id) != hit {
					t.Fatal("hover moved the icon target")
				}
				screen := themeViewCells(m)
				found := false
				for x := hit.X; x < hit.X+hit.W; x++ {
					cell := screen.CellAt(x, hit.Y)
					expectThemeColor(t, "button surface", cell.Style.Bg, theme.Background)
					if cell.Content == tc.glyph {
						found = true
						expectThemeColor(t, "icon", cell.Style.Fg, ink)
					}
				}
				if !found {
					t.Fatalf("expected compact glyph %s", tc.glyph)
				}
			}
		})
	}
}

func TestOverviewInstallActionUsesPrimaryFill(t *testing.T) {
	m := ready(&fakeBackend{})
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.wizard.Inline = false
	m.focus = "core.install"
	m.layout()
	expectActionFill(t, m, "core.install", m.tr("dashboard.action.install"), theme.PrimaryButtonBackground)

	m, cmd := update(m, special(tea.KeyEnter))
	defer m.cancel()
	if cmd == nil || !m.wizard.Inline || m.page != "overview" || m.focus != "setup.install" {
		t.Fatal("Install no longer starts the inline setup")
	}
}

func TestOverviewVersionLookupRetryUsesPrimaryFill(t *testing.T) {
	checks := 0
	m := ready(&fakeBackend{
		checkUpdate: func(context.Context, mihomo.Channel, download.Config) (app.CoreUpdateCheck, error) {
			checks++
			return app.CoreUpdateCheck{}, errors.New("fixture lookup failure")
		},
	})
	defer m.cancel()
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	// A stopped check without a result or error offers Check again, not Retry.
	m.wizard.UpdateCheck = app.CoreUpdateCheck{}
	m.focus = "setup.resolve"
	m.layout()
	expectActionFill(t, m, "setup.resolve", m.tr("wizard.version.check_again"), theme.ButtonSecondaryBackground)

	m, cmd := update(m, special(tea.KeyEnter))
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if checks != 1 || m.focus != "setup.resolve" || m.wizard.FailedKind != "install-check" {
		t.Fatal("Check again did not reach the version lookup failure")
	}
	expectActionFill(t, m, "setup.resolve", m.tr("wizard.retry"), theme.PrimaryButtonBackground)
	expectActionFill(t, m, "setup.change-route", m.tr("dashboard.setup.changeRoute"), theme.ButtonSecondaryBackground)
	expectActionFill(t, m, "setup.choose-file", m.tr("dashboard.setup.chooseFile"), theme.ButtonSecondaryBackground)

	m, cmd = update(m, special(tea.KeyEnter))
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if checks != 2 {
		t.Fatal("Enter on Retry did not retry the version lookup")
	}
}

func TestDeleteGlobalOverrideConfirmationUsesDangerFillWithSafeDefault(t *testing.T) {
	m, b := customizationFixtureModel(t)
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	b.saved.GlobalOverride = []byte("dns: {enable: false}\n")
	b.saved.HasGlobalOverride, b.saved.GlobalOverrideEnabled = true, true
	m = openGlobalOverrideThroughProfileForTest(t, m)

	m.hover = ""
	m.layout()
	expectActionFill(t, m, overrides.DeleteID, m.tr("customization.workspace.delete"), theme.Panel)
	m.profileDialogs.customization.Dirty = true
	m, cmd := clickTarget(t, m, overrides.DeleteID)
	if cmd != nil || m.profileDialogs.customization.Page.Name == "confirm" || b.overrideWrites != 0 || m.failure != m.tr("customization.finish_draft") {
		t.Fatal("opening confirmation bypassed the unsaved draft guard")
	}
	m.profileDialogs.customization.Dirty = false

	m, _ = clickTarget(t, m, overrides.DeleteID)
	if c := m.profileDialogs.customization; c.Page.Name != "confirm" || c.Page.Focus != overrides.BackID {
		t.Fatal("Delete override did not default to Cancel")
	}
	m.hover = ""
	m.layout()
	expectActionFill(t, m, overrides.BackID, m.tr("customization.cancel"), theme.ModalButtonSecondaryBackground)
	expectActionFill(t, m, overrides.SaveID, m.tr("customization.delete"), theme.Error)

	m, cmd = update(m, special(tea.KeyEnter))
	if cmd != nil || b.overrideWrites != 0 || m.profileDialogs.customization.Page.Name == "confirm" {
		t.Fatal("Enter on default Cancel deleted the override")
	}
	m, _ = clickTarget(t, m, overrides.DeleteID)
	m, _ = update(m, special(tea.KeyTab))
	m, cmd = update(m, special(tea.KeyEnter))
	m.finishCustomization(t, cmd)
	if b.overrideWrites != 1 || hasAction(m.targets, overrides.DeleteID) {
		t.Fatal("explicit confirmation did not delete just one override")
	}
}

func TestDiscardCustomizationConfirmationKeepsQuietDangerStyle(t *testing.T) {
	m, _ := customizationFixtureModel(t)
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.openCustomizationMenu(t)
	m.profileDialogs.customization.Dirty = true
	m, _ = update(m, special(tea.KeyEscape))
	if c := m.profileDialogs.customization; c.Page.Name != "confirm" || c.Page.Focus != overrides.BackID {
		t.Fatal("dirty edit did not open the confirmation focused on Cancel")
	}
	expectActionFill(t, m, overrides.SaveID, m.tr("customization.discard"), theme.Panel)
}

func TestPageReadRecoveryActionsUsePrimaryFill(t *testing.T) {
	for _, page := range []string{"proxies", "rules", "connections", "logs"} {
		t.Run(page+"/snapshot", func(t *testing.T) {
			m := ready(&fakeBackend{snapshotErr: errors.New("fixture initial read failure")})
			m.page, m.width, m.height = page, 120, 32
			m.notification.Items = nil
			m.noColor, m.colorProfile, m.theme = false, colorprofile.TrueColor, prefs.ThemeDark
			m.layout()
			expectActionFill(t, m, "snapshot.retry", m.tr("empty.retry"), theme.PrimaryButtonBackground)
		})
	}
	for _, tc := range []struct {
		page, action, label string
		fail                func(*Model)
	}{
		{"proxies", "proxies.retry", "empty.retry", func(m *Model) { m.snapshot.APIError = "fixture proxy read failure" }},
		{"rules", "rules.retry", "rules.retry_label", func(m *Model) {
			m.rules.Snapshot = app.RuleSnapshot{State: "unavailable", Error: "fixture rule read failure"}
		}},
		{"connections", "conn.retry", "empty.retry", func(m *Model) {
			m.runtime.snapshot.Connections, m.runtime.snapshot.ConnectionsError = nil, "fixture connection read failure"
		}},
	} {
		t.Run(tc.page+"/page-source", func(t *testing.T) {
			m := headerModel(tc.page, 120, 32)
			if tc.page == "connections" {
				m = emptyStreamModel(t, i18n.English, tc.page)
				m.width, m.height = 120, 32
			}
			tc.fail(&m)
			m.noColor, m.colorProfile, m.theme = false, colorprofile.TrueColor, prefs.ThemeDark
			m.layout()
			expectActionFill(t, m, tc.action, m.tr(tc.label), theme.PrimaryButtonBackground)
		})
	}
	m := headerModel("logs", 120, 32)
	m.noColor, m.colorProfile, m.theme = false, colorprofile.TrueColor, prefs.ThemeDark
	m.logs.Append(controller.LogEntry{Level: "info", Message: "Sample retained entry"})
	setLogQuery(&m, "does-not-match")
	m.layout()
	expectActionFill(t, m, "logs.reset-filters", m.tr("empty.clear_filters"), theme.ButtonSecondaryBackground)
}

func TestLogsHeaderRecoveryUsesPrimaryFillAndExistingActions(t *testing.T) {
	for _, tc := range []struct {
		name, state, action, label string
		installed, active          bool
	}{
		{"uninstalled", "inactive", "card.install", "dashboard.action.install", false, false},
		{"stopped", "inactive", "core.start", "dashboard.action.start", true, false},
		{"failed", "failed", "core.start", "dashboard.action.start", true, false},
		{"running", "active", "", "", true, true},
		{"starting", "activating", "", "", true, false},
		{"unsupported", "unsupported", "", "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := headerModel("logs", 120, 32)
			m.snapshot.Installed, m.snapshot.Service.State, m.snapshot.Service.Active = tc.installed, tc.state, tc.active
			m.noColor, m.colorProfile, m.theme = false, colorprofile.TrueColor, prefs.ThemeDark
			m.layout()
			if tc.action == "" {
				if hasAction(m.targets, "core.start") || hasAction(m.targets, "card.install") {
					t.Fatal("log header offered an inapplicable recovery action")
				}
				return
			}
			expectActionFill(t, m, tc.action, m.tr(tc.label), theme.PrimaryButtonBackground)
			expectActionFill(t, m, "logs.clear", m.tr("logs.clear"), theme.Raised)
			hit := findTarget(t, m, tc.action)
			m, cmd := click(m, hit)
			defer m.cancel()
			if tc.installed {
				if cmd == nil || !m.busy || m.page != "logs" {
					t.Fatal("Start did not invoke the existing service action")
				}
			} else if !m.wizard.Inline || m.page != "overview" || m.focus != "setup.install" {
				t.Fatal("Install did not open the existing guided setup")
			}
		})
	}
}
