package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

func TestProfileSettingsFitsLocalAndRemoteEditors(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m := profilesPreview(true)
			m.width, m.height, m.locale = 160, 45, i18n.New(language)
			m.snapshot.ProfileDetails[1].UpdatedAt = time.Date(2026, 12, 11, 17, 56, 0, 0, time.Local)
			m.profileDialogs.fields.source.SetValue("https://example.invalid/sub")
			m.profileDialogs.fields.description.SetValue("工作")
			m.layout()

			description := findTarget(t, m, "profile-create.description")
			source := findTarget(t, m, "profile-create.source")
			agent := findTarget(t, m, "profile-create.user-agent")
			save := findTarget(t, m, "profile-create.save")
			name, proxy := findTarget(t, m, "profile-create.name"), findTarget(t, m, profileProxyUpdatesID)
			if name.Y >= description.Y || description.Y >= source.Y || source.Y >= agent.Y || agent.Y+agent.H >= proxy.Y {
				t.Fatal("settings are out of order or the wide switch is not separated from inputs")
			}
			rows := strings.Split(ansi.Strip(m.screen), "\n")
			if !strings.Contains(rows[source.Y-1], m.tr("profile_settings.address")) ||
				!strings.Contains(rows[name.Y-1], m.tr("profile_settings.name")) ||
				!strings.Contains(rows[save.Y], m.tr("profiles.updated_date")+" · 2026-12-11 17:56:00") {
				t.Fatal("missing exact settings labels or the updated timestamp beside buttons")
			}
			m, _ = click(m, description)
			m, _ = update(m, special(tea.KeyLeft))
			assertSearchCursorCell(t, m, "作")
			m, _ = clickTarget(t, m, "profile-create.description.clear")
			if m.focus != description.ID || m.profileDialogs.fields.description.Value() != "" || m.profileDialogs.fields.name.Value() == "" {
				t.Fatal("clicking the description's clear button should clear only that editor")
			}

			m.profileDialogs.fields.source.SetValue("/configs/home.yaml")
			m.layout()
			for _, hit := range m.targets {
				if hit.ID == agent.ID {
					t.Fatal("local profile still exposes a User-Agent editor")
				}
			}
			localSource, localSave := findTarget(t, m, source.ID), findTarget(t, m, save.ID)
			rows = strings.Split(ansi.Strip(m.screen), "\n")
			if !strings.Contains(rows[localSource.Y-1], m.tr("profile_settings.local_path")) || hasAction(m.targets, profileProxyUpdatesID) {
				t.Fatal("local settings showed a remote control or the wrong path label")
			}
			if localSave.Y-localSource.Y >= save.Y-source.Y {
				t.Fatal("hiding User-Agent should shorten the form")
			}
			m.profileCreateSetField(profileCreateSource)
			m.profileDialogs.fields.source.SetValue("https://")
			m, _ = update(m, special(tea.KeyEnter))
			if m.failure == "" || !strings.Contains(ansi.Strip(m.screen), m.failure) {
				t.Fatalf("invalid source should display its validation error: %q", m.failure)
			}
		})
	}
}

func TestProfileSettingsNarrowLayoutKeepsEditorsAndActionsReachable(t *testing.T) {
	m := profilesPreview(true)
	m.width, m.height, m.locale = 40, 36, i18n.New(i18n.Chinese)
	m.profileDialogs.fields.source.SetValue("https://example.invalid/sub")
	m.layout()
	name, description := findTarget(t, m, "profile-create.name"), findTarget(t, m, "profile-create.description")
	if name.X != description.X || name.W != description.W || description.Y < name.Y+name.H {
		t.Fatalf("narrow name and description should stack: %+v / %+v", name, description)
	}

	m.snapshot.ProfileDetails[1].UpdatedAt = time.Date(2026, 12, 11, 17, 56, 0, 0, time.Local)
	m.snapshot.ProfileDetails[1].Quota = &profile.Quota{TotalBytes: 100, UsedBytes: 50, ExpiresAt: 1800000000}
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if !hasAction(m.targets, profileProxyUpdatesID) {
		t.Fatal("the inputs and switch should both fit at 80×24")
	}
	save := findTarget(t, m, "profile-create.save")
	m, _ = update(m, special(tea.KeyPgDown))
	view, _ := m.renderProfileForm("")
	if !strings.Contains(ansi.Strip(view), "50 B / 100 B") || findTarget(t, m, save.ID).Y != save.Y {
		t.Fatal("paging through the form should expose subscription metadata and keep Save in place at 80×24")
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
	var actions []layout.Region
	for _, id := range []string{"profile-create.cancel", "profile-create.save"} {
		action := findTarget(t, m, id)
		if len(actions) > 0 {
			prev := actions[len(actions)-1]
			if action.Y < prev.Y || action.Y == prev.Y && action.X < prev.X+prev.W {
				t.Fatalf("buttons wrapped out of order: %+v after %+v", action, prev)
			}
		}
		actions = append(actions, action)
	}
	// The timestamp sits above the actions when sharing their row would collide.
	screen := strings.Split(ansi.Strip(m.screen), "\n")
	footerRow := actions[0].Y
	if !strings.Contains(screen[footerRow-1], "上次更新 · ") || strings.Contains(screen[footerRow], "上次更新") {
		t.Fatal("narrow footer did not put the timestamp above the buttons")
	}
	// Page away from the first input, then type to bring it back.
	m.profileCreateSetField(profileCreateName)
	m, _ = update(m, special(tea.KeyPgDown))
	if hasAction(m.targets, name.ID) {
		t.Fatal("paging down should move the first editor out of view")
	}
	m, _ = update(m, paste("q"))
	if m.View().Cursor == nil || !strings.Contains(m.profileDialogs.fields.name.Value(), "q") {
		t.Fatal("typing into the focused editor should bring it back into view")
	}
	for _, id := range []string{name.ID, description.ID, "profile-create.source", "profile-create.user-agent", profileProxyUpdatesID} {
		field := findTarget(t, m, id)
		cursor := m.View().Cursor
		cursorCorrect := cursor != nil && cursor.X >= field.X && cursor.X < field.X+field.W &&
			cursor.Y >= field.Y && cursor.Y < field.Y+field.H
		if id == profileProxyUpdatesID || id == "profile-create.source" {
			cursorCorrect = cursor == nil
		}
		if m.focus != id || !cursorCorrect {
			t.Fatalf("Tab should reveal the active editor and its cursor: %+v, focus=%s, cursor=%+v", field, m.focus, cursor)
		}
		m, _ = update(m, special(tea.KeyTab))
	}
	for _, action := range actions {
		if m.focus != action.ID {
			t.Fatalf("action focus = %s, want %s", m.focus, action.ID)
		}
		m, _ = update(m, special(tea.KeyTab))
	}
	for i := len(actions) - 1; i >= 0; i-- {
		m, _ = update(m, shiftTab())
		if m.focus != actions[i].ID {
			t.Fatalf("reverse action focus = %s, want %s", m.focus, actions[i].ID)
		}
	}
	m, _ = update(m, special(tea.KeyPgDown))
	for _, action := range actions {
		if now := findTarget(t, m, action.ID); now.X != action.X || now.Y != action.Y {
			t.Fatalf("scrolling moved a footer action: %+v -> %+v", action, now)
		}
	}

	m.profileCreateSetField(profileCreateSource)
	m.profileDialogs.fields.source.SetValue("~/work")
	m.paths = profiles.Completion{Active: true, Matches: []profiles.PathMatch{{Label: "work.yaml", Path: "~/work.yaml"}}}
	m.layout()
	source := findTarget(t, m, "profile-create.source")
	rows := strings.Split(ansi.Strip(m.screen), "\n")
	if !strings.Contains(rows[source.Y+source.H], "work.yaml") {
		t.Fatalf("selected path should follow its source editor:\n%s", ansi.Strip(m.screen))
	}
	m, _ = update(m, special(tea.KeyTab))
	if m.profileDialogs.fields.source.Value() != "~/work.yaml" || m.focus != source.ID {
		t.Fatal("Tab did not complete the visible path")
	}
}
