package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/service"
)

// Synthetic metadata exercises the actual view, without contacting sources or
// changing a service. Previews intentionally contain no real subscription data.
func profilesPreview(detail bool) Model {
	now := time.Now()
	snapshot := app.Snapshot{
		Installed: true, ConfigReady: true, HasRun: true, Version: "v1.19.33",
		Applied: "Everyday", ProfilePending: true, Service: service.Status{Active: true, State: "active"},
		Profiles: []string{"Everyday", "Home", "Travel"},
		ProfileDetails: []app.ProfileInfo{
			{ID: "default", Name: "default", Core: "mihomo", Validated: true},
			{ID: "Everyday", Name: "Everyday", Core: "mihomo", Kind: "remote", Origin: "subscription.example", UpdatedAt: now.Add(-2 * time.Hour), Validated: true, Pending: true, HasOverrides: true},
			{ID: "Home", Name: "Home", Core: "mihomo", Kind: "local", Origin: "Local file", UpdatedAt: now.Add(-3 * 24 * time.Hour), Validated: true},
			{ID: "Travel", Name: "Travel", Core: "mihomo", Kind: "remote", Origin: "travel.example", UpdatedAt: now.Add(-20 * time.Minute), Validated: true},
		},
	}
	m := ready(&fakeBackend{snapshot: snapshot})
	m.page, m.focus = "profiles", "profile.0"
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	if detail {
		read := m.openProfileSettings("Everyday")
		m.acceptProfileSettings(read().(profileSettingsLoadedMsg))
	}
	return m
}

func TestProfilesCanvasAcrossSizesAndColors(t *testing.T) {
	for _, size := range [][2]int{{216, 55}, {160, 45}, {120, 32}, {80, 24}, {60, 20}, {30, 12}, {20, 7}, {8, 4}} {
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ASCII} {
			for _, detail := range []bool{false, true} {
				t.Run(fmt.Sprintf("%dx%d/%s/details=%v", size[0], size[1], profile, detail), func(t *testing.T) {
					m := profilesPreview(detail)
					m.profilesUI.URL.SetValue("https://private-user:private-password@example.invalid/private-path?token=private-query")
					m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					m.colorProfile = profile
					view := m.View().Content
					assertCanvas(t, view, size[0], size[1])
					assertRegions(t, m.targets, size[0], size[1])
					if profile == colorprofile.ASCII && strings.Contains(view, "\x1b") {
						t.Fatal("NO_COLOR retained styling")
					}
					if ansi.Strip(view) != ansi.Strip(m.screen) {
						t.Fatal("color adaptation changed the Profiles geometry")
					}
				})
			}
		}
	}
}

func TestProfileFormsShowOnlyResizeNoticeWhenTooShort(t *testing.T) {
	for _, form := range []string{"profile-create", "profile-settings", "profile-delete", "profile-document", "editor-preference", "source"} {
		t.Run(form, func(t *testing.T) {
			m := profilesPreview(false)
			m.form, m.width, m.height = form, 40, 4
			view, hits := m.renderProfileForm(strings.Repeat("#", m.width))
			assertCanvas(t, view, m.width, m.height)
			if strings.TrimSpace(ansi.Strip(view)) != m.tr("profiles.enlarge") || len(hits) != 0 {
				t.Fatalf("resize notice exposed dashboard content or actions: %q, %+v", ansi.Strip(view), hits)
			}
		})
	}
}
