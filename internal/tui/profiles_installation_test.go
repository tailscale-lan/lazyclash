package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func TestProfilesWithoutCoreOpenInstallationFromKeyboardAndMouse(t *testing.T) {
	for _, input := range []string{"keyboard", "mouse"} {
		t.Run(input, func(t *testing.T) {
			b := &fakeBackend{}
			if input == "mouse" {
				b.snapshot.Profiles = []string{"saved"}
				b.snapshot.ProfileDetails = profileFixtures("saved")
			}
			m := newTestModel(t.Context(), b, "en")
			t.Cleanup(m.cancel)
			m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
			m, check := update(m, m.snapshotCmd(m.id, m.opCtx, true)())
			if m.busy || m.inlineVersionCtx == nil {
				t.Fatal("expected the initial version check")
			}
			job, ctx := m.id, m.inlineVersionCtx
			m, _ = update(m, key("3"))
			for _, id := range []string{"profiles.url", "profiles.add", "profiles.create", "profiles.update-all", "profiles.refresh.0"} {
				if hasAction(m.targets, id) {
					t.Fatalf("offered %s without an installed core", id)
				}
			}
			view := ansi.Strip(m.View().Content)
			if input == "keyboard" {
				if !strings.Contains(view, m.tr("empty.profiles.none")) {
					t.Fatal("empty library did not show its empty state")
				}
				m.enterContent()
				assertFocus(t, m, "profiles.install")
				m, _ = update(m, special(tea.KeyEnter))
			} else {
				findTarget(t, m, "profile.0")
				if !strings.Contains(view, m.tr("profiles.install_required")) {
					t.Fatal("saved library lost its install guidance")
				}
				if !strings.Contains(view, "saved") {
					t.Fatal("an existing subscription disappeared after uninstall")
				}
				m, _ = clickTarget(t, m, "profiles.install")
			}
			if m.page != "overview" || !m.inlineInstallVisible() || m.wizard.InstallRequested || m.id != job || ctx.Err() != nil || m.inlineVersionCtx != ctx {
				t.Fatalf("installation shortcut interrupted the active check: page=%q, job=%q, install requested=%t", m.page, m.job, m.wizard.InstallRequested)
			}
			m, _ = update(m, inlineOperationMsg(t, check))
			if m.busy || m.wizard.InstallRequested || m.wizard.Step != core.Source {
				t.Fatal("completing the original version check started an installation")
			}
		})
	}
}

func TestProfilesInstallNoticeFollowsLibraryAtBothWidths(t *testing.T) {
	for _, size := range [][2]int{{120, 28}, {42, 26}} {
		m := ready(&fakeBackend{})
		m.page, m.locale, m.width, m.height = "profiles", i18n.New(i18n.Chinese), size[0], size[1]
		width := dashboardBodyWidth(m.dashboardOptions())
		layout := m.profileView().Grid(width)
		title := findAuxiliaryLine(layout.Empty.Lines, m.tr("empty.profiles.none"))
		if len(layout.Intro.Lines) != 0 || title < 1 || len(layout.Empty.Targets) != 1 {
			t.Fatalf("%v: empty library should group the title and action", size)
		}
		button := layout.Empty.Targets[0]
		if button.ID != "profiles.install" || button.Y != title+2 || strings.TrimSpace(ansi.Strip(layout.Empty.Lines[title+1])) != "" || button.X != (width-button.W)/2 {
			t.Fatalf("%v: installation target is not centered beneath the title: %+v", size, button)
		}
		m.snapshot.Profiles = []string{"saved"}
		m.snapshot.ProfileDetails = profileFixtures("saved")
		layout = m.profileView().Grid(width)
		if len(layout.Empty.Lines) != 0 || len(layout.Intro.Targets) != 1 {
			t.Fatalf("%v: saved library should keep its install shortcut above the list", size)
		}
		button = layout.Intro.Targets[0]
		wantRow := 0
		if size[0] == 42 {
			wantRow = 1
		}
		if button.ID != "profiles.install" || button.Y != wantRow || layout.Card(0).Y <= button.Y {
			t.Fatalf("%v: incorrect toolbar reflow: %+v", size, button)
		}
	}
}

func TestProfileSettingsWithoutCorePermitMetadataAndBlockSourceChanges(t *testing.T) {
	const source = "https://subscription.example.invalid/profile"
	original := app.ProfileSettings{ID: "saved", Name: "saved", Address: source, UserAgent: "Fixture/1"}
	for _, field := range []string{"source", "user-agent", "description"} {
		t.Run(field, func(t *testing.T) {
			saves := 0
			b := &fakeBackend{
				snapshot: app.Snapshot{Profiles: []string{"saved"}, ProfileDetails: profileFixtures("saved")},
				getProfileSettings: func(context.Context, string) (app.ProfileSettings, error) {
					return original, nil
				},
				saveProfileSettings: func(_ context.Context, draft app.ProfileSettings) error {
					saves++
					if draft.Description != "New description" || draft.Address != source || draft.UserAgent != original.UserAgent {
						t.Error("unexpected metadata-only settings update")
					}
					return nil
				},
			}
			m := profileInteractionsModel(b, 100, 32)
			t.Cleanup(m.cancel)
			m = openSettingsForTest(t, m, original.ID)
			for _, id := range []string{"profile-create.source", "profile-create.user-agent"} {
				if hasAction(m.targets, id) {
					t.Fatalf("unavailable source field %s accepts clicks", id)
				}
			}
			switch field {
			case "source":
				m.profileDialogs.fields.source.SetValue("https://subscription.example.invalid/new")
			case "user-agent":
				m.profileDialogs.fields.userAgent.SetValue("Fixture/2")
			case "description":
				m.profileDialogs.fields.description.SetValue("New description")
			}
			m, cmd := clickTarget(t, m, "profile-create.save")
			if field == "description" {
				m = finishProfileJob(t, m, cmd)
				if saves != 1 || m.form != "" {
					t.Fatal("metadata-only save was blocked without a core")
				}
			} else if m.busy || saves != 0 || m.form != "profile-settings" || m.failure != m.tr("profiles.install_required") {
				t.Fatal("changing the source without a core submitted a refresh or lost settings")
			}
		})
	}
}

func TestEmptyProfilesInstallShortcutAtNarrowWidths(t *testing.T) {
	for _, tc := range []struct {
		name, language string
		width, height  int
		title          []string
		button, hint   string
	}{
		{"Chinese 42x26", i18n.Chinese, 42, 26, []string{"暂无订阅"}, "前往安装内核", "Enter 前往安装"},
		{"English 42x26", i18n.English, 42, 26, []string{"No saved profiles"}, "Go to installation", "Enter Core setup"},
		{"English 20x12", i18n.English, 20, 12, []string{"No saved", "profiles"}, "Core setup", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &fakeBackend{prefs: prefs.Values{StartPage: "profiles"}}
			m := newTestModel(t.Context(), b, tc.language)
			t.Cleanup(m.cancel)
			m.noColor = true
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
			rows := strings.Split(ansi.Strip(m.View().Content), "\n")
			for i := range rows {
				rows[i] = strings.TrimSpace(rows[i])
			}
			action := findTarget(t, m, "profiles.install")
			start := action.Y - 1 - len(tc.title)
			if start < 0 || action.Y >= len(rows) {
				t.Fatalf("install action outside its empty state: %+v", action)
			}
			for i, want := range tc.title {
				if rows[start+i] != want {
					t.Errorf("title row %d = %q, want %q", i, rows[start+i], want)
				}
			}
			if rows[action.Y-1] != "" || rows[action.Y] != "›["+tc.button+"]" {
				t.Errorf("rows above and at install action = %q", rows[action.Y-1:action.Y+1])
			}
			if footer := rows[len(rows)-1]; tc.hint != "" && !strings.HasPrefix(footer+" ", tc.hint+" ") {
				t.Errorf("footer = %q, want %q first", footer, tc.hint)
			}
			m, _ = update(m, special(tea.KeyEnter))
			if m.page != "overview" || !m.inlineInstallVisible() || m.wizard.InstallRequested {
				t.Fatal("Enter did not open the installation controls")
			}
		})
	}
}
