package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestActionButtonGroupsKeepOneCellBeforeFocusAndNoneAfter(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, mode := range []string{"square", "capsule", "plain"} {
			for _, sample := range []struct {
				name, first, focused string
				render               func(*Model) (string, []layout.Region)
			}{
				{"header", "logs.clear", "logs.follow", func(m *Model) (string, []layout.Region) {
					m.page, m.focus = "logs", "logs.follow"
					m.snapshot.Installed, m.snapshot.Service.Active = true, true
					m.snapshot.Service.State = "active"
					m.syncRuntime()
					primeLogRuntime(m)
					m.acceptRuntimeEvent(logSessionEvent("fixture entry"))
					defer m.stopRuntime()
					m.layout()
					return m.screen, m.targets
				}},
				{"profile-toolbar", "profiles.add", "profiles.create", func(m *Model) (string, []layout.Region) {
					m.focus = "profiles.create"
					m.profilesUI.URL.SetValue("https://example.invalid/sub")
					b := m.profileView().Toolbar(120)
					return strings.Join(b.Lines, "\n"), b.Targets
				}},
				{"profile-create", "profile-create.cancel", "profile-create.save", func(m *Model) (string, []layout.Region) {
					m.openProfileCreate()
					m.profileCreateSetField(profileCreateSave)
					return m.renderProfileFieldsForm("")
				}},
				{"profile-delete", "profile-delete.cancel", "profile-delete.confirm", func(m *Model) (string, []layout.Region) {
					m.openProfileDelete("work")
					m.profileDialogs.deleteFocus = "profile-delete.confirm"
					return m.renderProfileDeleteForm("")
				}},
				{"host-confirmation", "tun.cancel", "tun.confirm", func(m *Model) (string, []layout.Region) {
					m.tunFocus = "tun.confirm"
					return m.renderTUNConfirmation("")
				}},
				{"ports", "ports.back", "ports.apply", func(m *Model) (string, []layout.Region) {
					m.network = network.New()
					m.network.Open, m.network.Step, m.network.Focus = true, "review", "ports.apply"
					return m.renderNetwork("")
				}},
				{"wizard", "done", "retry", func(m *Model) (string, []layout.Region) {
					m.openManagementWizard(false)
					m.abortLookup()
					m.busy, m.job = false, ""
					m.wizard.Step, m.wizard.Focus, m.wizard.Problem = core.Result, "retry", "Archive unavailable"
					m.wizard.FailedStage = "extract"
					return m.renderWizard("")
				}},
				{"inline-install", "setup.back", "setup.install", func(m *Model) (string, []layout.Region) {
					m.focus, m.wizard.Step = "setup.install", core.Confirm
					return m.inlineInstallBody(120)
				}},
				{"notification", "notification.details.1", "notification.close.1", func(m *Model) (string, []layout.Region) {
					item := notice.Item{ID: 1, Kind: "done", Message: "Saved", Details: "Saved to the local profile library."}
					o := dashboardOptions{Locale: m.locale, PlainButtons: m.noColor, Focus: "notification.close.1"}
					card := notice.Card(item, o.noticeView(), 54, 1, true)
					return card.Content, card.Targets
				}},
				{"core-install", "setup.done", "setup.job-route", func(m *Model) (string, []layout.Region) {
					m.wizard.Step, m.wizard.Problem, m.focus = core.Result, "Interrupted", "setup.job-route"
					return m.inlineInstallBody(120)
				}},
			} {
				t.Run(fmt.Sprintf("%s/%s/%s", sample.name, language, mode), func(t *testing.T) {
					m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: sample.name != "core-install", Profiles: []string{"work"}, ProfileDetails: profileFixtures("default", "work")}})
					m.locale, m.noColor = i18n.New(language), mode == "plain"
					if mode == "capsule" {
						m.colorProfile = colorprofile.TrueColor
						m.switchGlyphs = switchGlyphs{left: true, right: true}
					}
					m.width, m.height = 160, 45
					screen, hits := sample.render(&m)
					find := func(id string) layout.Region {
						t.Helper()
						for _, hit := range hits {
							if hit.ID == id {
								return hit
							}
						}
						t.Fatalf("missing action %q", id)
						return layout.Region{}
					}
					before, focused := find(sample.first), find(sample.focused)
					if before.Y != focused.Y || before.X+before.W != focused.X {
						t.Fatalf("adjacent buttons added another gap before the focus gutter: %+v %+v", before, focused)
					}
					row := strings.Split(screen, "\n")[focused.Y]
					if actions := ansi.Cut(row, before.X, focused.X+focused.W); strings.ContainsAny(actions, "\ue0b6\ue0b4") {
						t.Fatalf("action buttons have rounded ends: %q", ansi.Strip(actions))
					}
					if got := ansi.Strip(ansi.Cut(row, focused.X, focused.X+2)); got != " ›" {
						t.Fatalf("focus gutter must leave one cell before the arrow: %q", got)
					}
				})
			}
		}
	}
}

func TestLatestLogsButtonReservesStatusAndCompactIcon(t *testing.T) {
	m := redesignedLogsModel(120, 32, 60)
	defer m.stopRuntime()
	m.colorProfile, m.noColor = colorprofile.TrueColor, false
	m.switchGlyphs = switchGlyphs{left: true, right: true}
	m.applyLogs(m.logs.Scroll(-10, m.logViewport()))
	m.layout()
	for _, tc := range []struct {
		width int
		label string
	}{
		{120, "   " + m.tr("logs.latest") + " ↓ "},
		{28, "  ↓ "},
	} {
		body, hits := m.logsBody(tc.width)
		hit := findTarget(t, Model{targets: hits}, "logs.latest")
		line := strings.Split(ansi.Strip(body), "\n")[hit.Y]
		if !strings.HasPrefix(line, m.tr("logs.browsing")) || hit.X+hit.W != tc.width {
			t.Fatalf("status and button should both fit: %q", line)
		}
		button := ansi.Cut(line, hit.X, hit.X+hit.W)
		if button != tc.label {
			t.Fatalf("wrong latest action at %d: %q", tc.width, button)
		}
	}
}

func TestProfileToolbarDimsWithoutMovingButtons(t *testing.T) {
	m := profilesPreview(false)
	m.colorProfile, m.noColor = colorprofile.TrueColor, false
	m.switchGlyphs = switchGlyphs{left: true, right: true}
	v := m.profileView()
	before := v.Toolbar(120)
	v.Dim = true
	after := v.Toolbar(120)
	if before.Lines[1] == after.Lines[1] {
		t.Fatal("dialog did not dim the toolbar")
	}
	if ansi.Strip(before.Lines[1]) != ansi.Strip(after.Lines[1]) {
		t.Fatal("opening the dialog moved the toolbar")
	}
}

func TestSettingsButtonIgnoresSwitchGlyphsAndKeepsRowAndFocus(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	m.snapshot.Service.State, m.snapshot.Service.Active = "active", true
	directionCleanup(t, &m)
	m.locale, m.noColor, m.colorProfile = i18n.New(i18n.Chinese), false, colorprofile.TrueColor
	m.switchGlyphs = switchGlyphs{left: true, right: true}
	m.page, m.focus, m.width, m.height = "settings", "network", 120, 32
	m.settings.Tab = settings.Resources
	m.layout()
	hit := findTarget(t, m, "restart")
	check := func(background string) {
		t.Helper()
		line := strings.Split(m.View().Content, "\n")[hit.Y]
		face := ansi.Strip(ansi.Cut(line, hit.X, hit.X+hit.W))
		if face != "   "+m.tr("dashboard.action.restart")+" " || m.focus != "network" || findTarget(t, m, hit.ID) != hit {
			t.Fatalf("unexpected button %q, focus %q", face, m.focus)
		}
		cells := themeViewCells(m)
		expectThemeColor(t, "row", cells.CellAt(hit.X-1, hit.Y).Style.Bg, theme.Panel)
		for _, x := range []int{hit.X + 2, hit.X + 3, hit.X + hit.W - 1} {
			expectThemeColor(t, "button", cells.CellAt(x, hit.Y).Style.Bg, background)
		}
	}
	check(theme.ButtonSecondaryBackground)
	m, _ = update(m, tea.MouseMotionMsg{X: hit.X + 3, Y: hit.Y})
	check(theme.ButtonSecondaryHoverBackground)
	for _, x := range []int{hit.X + 1, hit.X, hit.X - 1} {
		m, _ = update(m, tea.MouseMotionMsg{X: x, Y: hit.Y})
		check(theme.ButtonSecondaryBackground)
	}
	m, _ = update(m, tea.MouseMotionMsg{})
	m.switchGlyphs = switchGlyphs{}
	m.layout()
	check(theme.ButtonSecondaryBackground)
}

func TestBusyToolbarButtonsDoNotExposeMouseTargets(t *testing.T) {
	m := ready(&fakeBackend{})
	m.busy = true
	if hits := m.rulesView().FilterButtons().Targets; len(hits) != 0 {
		t.Fatalf("busy rule buttons retained mouse targets: %+v", hits)
	}
	if hits := m.logs.Toolbar(120, 5, m.logControls()).Targets; len(hits) != 0 {
		t.Fatalf("busy log buttons retained mouse targets: %+v", hits)
	}
}
