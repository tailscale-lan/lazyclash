package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestProfileUserAgentPlaceholderFollowsSavedDefault(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		t.Run(language, func(t *testing.T) {
			const remoteURL = "https://example.invalid/feed"
			record := app.ProfileSettings{ID: "remote", Name: "Remote", Address: remoteURL}
			b := &fakeBackend{
				snapshot:           app.Snapshot{Installed: true, Profiles: []string{record.ID}, ProfileDetails: profileFixtures(record.ID)},
				getProfileSettings: func(context.Context, string) (app.ProfileSettings, error) { return record, nil },
			}
			m := profileInteractionsModel(b, 118, 32)
			m.locale = i18n.New(language)
			m.theme, m.colorProfile, m.noColor = prefs.ThemeDark, colorprofile.TrueColor, false
			for _, global := range []string{"", "TeamClient/2.0 (test)", ""} {
				if global != m.snapshot.ClientSettings.SubscriptionUserAgent {
					m.page, m.focus = "settings", settings.SubscriptionsID
					m.openClientSetting(settings.SubscriptionsID)
					m.clientSetting.inputs[0].SetValue(global)
					cmd := m.saveClientSetting()
					if cmd == nil {
						t.Fatal("changed global User-Agent did not queue a save")
					}
					m, _ = update(m, cmd())
					if m.form != "" || m.snapshot.ClientSettings.SubscriptionUserAgent != global {
						t.Fatal("did not observe the committed global User-Agent setting")
					}
					m.page = "profiles"
				}
				want := global
				if want == "" {
					want = profile.DefaultSourceUserAgent()
				}
				for _, form := range []string{"profile-create", "profile-settings"} {
					if form == "profile-create" {
						m.openProfileCreate()
						m.profileDialogs.fields.source.SetValue(remoteURL)
					} else {
						m = openSettingsForTest(t, m, record.ID)
					}
					m.profileCreateSetField(profileCreateUserAgent)
					m.layout()
					hit := findTarget(t, m, profileCreateFieldID(profileCreateUserAgent))
					row := strings.Split(ansi.Strip(m.View().Content), "\n")[hit.Y+1]
					frame := ansi.Cut(row, hit.X, hit.X+hit.W)
					if got := strings.TrimSpace(strings.Trim(frame, "│")); got != want {
						t.Fatalf("%s shows %q, want only the visible User-Agent %q", form, got, want)
					}
					expectThemeColor(t, "placeholder", themeViewCells(m).CellAt(hit.X+2, hit.Y+1).Style.Fg, theme.Muted)
					if got := m.profileDialogs.fields.userAgent.Value(); got != "" || m.profileSettingsDirty() ||
						hasAction(m.targets, hit.ID+".clear") {
						t.Fatal("the placeholder was treated as a draft edit")
					}
					m, _ = update(m, special(tea.KeyEscape))
				}
			}
		})
	}
}

func TestProfileUserAgentPlaceholderDoesNotPersist(t *testing.T) {
	for _, form := range []string{"profile-create", "profile-settings"} {
		t.Run(form, func(t *testing.T) {
			const fallback, custom = "GlobalClient/1.0", "ProfileClient/3.0"
			record := app.ProfileSettings{ID: "remote", Name: "Remote", Address: "https://example.invalid/feed"}
			var saved []string
			b := &fakeBackend{
				snapshot: app.Snapshot{
					Installed: true, Profiles: []string{record.ID}, ProfileDetails: profileFixtures(record.ID),
					ClientSettings: prefs.ClientSettings{SubscriptionUserAgent: fallback},
				},
				getProfileSettings: func(context.Context, string) (app.ProfileSettings, error) { return record, nil },
				saveProfileSettings: func(_ context.Context, value app.ProfileSettings) error {
					record = value
					saved = append(saved, value.UserAgent)
					return nil
				},
				createProfile: func(_ context.Context, draft app.ProfileDraft) error {
					saved = append(saved, draft.UserAgent)
					return nil
				},
			}
			m := profileInteractionsModel(b, 118, 32)
			for _, clear := range []bool{false, true} {
				if form == "profile-create" {
					m.openProfileCreate()
					m.profileDialogs.fields.source.SetValue(record.Address)
				} else {
					m = openSettingsForTest(t, m, record.ID)
				}
				m.profileCreateSetField(profileCreateUserAgent)
				if !clear || form == "profile-create" {
					m, _ = update(m, tea.PasteMsg{Content: custom})
				}
				hit := findTarget(t, m, profileCreateFieldID(profileCreateUserAgent))
				row := strings.Split(ansi.Strip(m.View().Content), "\n")[hit.Y+1]
				if !strings.Contains(row, custom) || strings.Contains(row, fallback) {
					t.Fatalf("an explicit User-Agent should replace the placeholder: %q", row)
				}
				want := custom
				if clear {
					m, _ = clickTarget(t, m, hit.ID+".clear")
					row = strings.Split(ansi.Strip(m.View().Content), "\n")[hit.Y+1]
					frame := ansi.Cut(row, hit.X, hit.X+hit.W)
					if m.profileDialogs.fields.userAgent.Value() != "" || strings.TrimSpace(strings.Trim(frame, "│")) != fallback {
						t.Fatalf("clearing did not restore the placeholder: %q", row)
					}
					want = ""
				}
				m, cmd := clickTarget(t, m, "profile-create.save")
				m = finishProfileJob(t, m, cmd)
				if m.form != "" || len(saved) == 0 || saved[len(saved)-1] != want {
					t.Fatalf("saved %q after clearing=%v, want last value %q", saved, clear, want)
				}
			}
			if form == "profile-settings" {
				m = openSettingsForTest(t, m, record.ID)
				if m.profileDialogs.fields.userAgent.Value() != "" || m.profileSettingsDirty() {
					t.Fatal("reopening the cleared settings should show an empty inherited value")
				}
			}
		})
	}
}

func TestProfileUserAgentPlaceholderFitsShortNarrowDialogs(t *testing.T) {
	for _, form := range []string{"profile-create", "profile-settings"} {
		t.Run(form, func(t *testing.T) {
			m := profilesPreview(false)
			m.locale, m.width, m.height = i18n.New(i18n.Chinese), 36, 16
			if form == "profile-create" {
				m.openProfileCreate()
			} else {
				m = openSettingsForTest(t, m, "Everyday")
			}
			m.profileDialogs.fields.source.SetValue("https://example.invalid/feed")
			m.profileCreateSetField(profileCreateUserAgent)
			m.layout()
			input := findTarget(t, m, profileCreateFieldID(profileCreateUserAgent))
			save := findTarget(t, m, "profile-create.save")
			m.snapshot.ClientSettings.SubscriptionUserAgent = "App\t" + strings.Repeat("用户代理🙂", 20)
			m.layout()
			view := m.View().Content
			row := strings.Split(ansi.Strip(view), "\n")[input.Y+1]
			frame := ansi.Cut(row, input.X, input.X+input.W)
			if !strings.HasPrefix(frame, "│ App 用户代理") || !strings.HasSuffix(frame, " │") || !strings.Contains(frame, "…") {
				t.Fatalf("placeholder split the input frame: %q", frame)
			}
			if findTarget(t, m, input.ID) != input || findTarget(t, m, save.ID) != save {
				t.Fatal("long placeholder changed editor or footer geometry")
			}
			assertCanvas(t, view, m.width, m.height)
			m.profileDialogs.fields.source.SetValue("/tmp/profile.yaml")
			m.profileCreateSetField(profileCreateSource)
			m.layout()
			if hasAction(m.targets, input.ID) || strings.Contains(ansi.Strip(m.View().Content), "App 用户代理") {
				t.Fatal("a local source displayed the remote User-Agent placeholder")
			}
		})
	}
}
