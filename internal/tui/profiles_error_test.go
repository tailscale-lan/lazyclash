package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
)

func TestInitialProfileReadFailureDoesNotPresentAnEmptyLibrary(t *testing.T) {
	b := &fakeBackend{snapshotErr: errors.New("invalid configuration library; preserving it for inspection")}
	m := ready(b)
	m.page = "profiles"
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
	view := ansi.Strip(m.View().Content)
	for _, absent := range []string{m.tr("empty.profiles.none"), "Mihomo not installed", m.tr("profiles.url_placeholder")} {
		if strings.Contains(view, absent) {
			t.Fatalf("unreadable snapshot was presented as known state: %q\n%s", absent, view)
		}
	}
	for _, present := range []string{m.tr("profiles.unavailable"), "invalid configuration", "Retry"} {
		if !strings.Contains(view, present) {
			t.Fatalf("missing read failure feedback %q\n%s", present, view)
		}
	}
	findTarget(t, m, "page.refresh")
	if len(m.notification.Overlays) != 1 || hasAction(m.targets, "notification.details.1") {
		t.Fatal("expected the short read error to fit on the page before retrying")
	}
	toast := ansi.Strip(m.notification.Overlays[0].Content)
	body := strings.Join(strings.Fields(strings.ReplaceAll(toast, "×", "")), " ")
	if !strings.Contains(body, b.snapshotErr.Error()) {
		t.Fatalf("incomplete profile read error: %s", toast)
	}

	m.newJob("save-start-page")
	profilesBody, _ := bodyText(m.profileBlock(80))
	if !strings.Contains(ansi.Strip(profilesBody), b.snapshotErr.Error()) || strings.Contains(profilesBody, m.tr("profiles.loading")) {
		t.Fatal("saving a preference replaced the subscription diagnosis with a loading message")
	}
	m, _ = update(m, choiceSavedMsg{id: m.id, choice: startPageChoice, value: "profiles"})
	profilesBody, _ = bodyText(m.profileBlock(80))
	if !strings.Contains(ansi.Strip(profilesBody), b.snapshotErr.Error()) {
		t.Fatal("saving a preference cleared the subscription diagnosis")
	}

	cmd := m.activate("page.refresh")
	m.layout()
	view = ansi.Strip(m.View().Content)
	if !strings.Contains(view, m.tr("profiles.loading")) || strings.Contains(view, m.tr("empty.profiles.none")) {
		t.Fatal("retry presented an empty library before a successful read")
	}
	b.snapshotErr = nil
	b.snapshot = app.Snapshot{Profiles: []string{"default"}, ProfileDetails: profileFixtures("default")}
	m, _ = update(m, actionCmd(t, cmd)())
	view = ansi.Strip(m.View().Content)
	if !m.snapshotReady || strings.Contains(view, m.tr("profiles.unavailable")) || !strings.Contains(view, m.tr("empty.profiles.none")) || hasAction(m.targets, "profile.0") {
		t.Fatal("successful retry did not show the loaded library", view)
	}
}

func TestProfileRefreshFailureRetainsLoadedCardsAndState(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{
		Installed: true, Version: "known", Applied: "work", AppliedName: "My Profile",
		Profiles: []string{"default", "work"},
		ProfileDetails: []app.ProfileInfo{
			{ID: "default", Name: "default", Validated: true},
			{ID: "work", Name: "My Profile", Validated: true},
		},
	}}
	m := ready(b)
	m.page = "profiles"
	m.width, m.height = 120, 32
	b.snapshotErr = errors.New("read temporarily failed")
	cmd := m.refresh()
	m, _ = update(m, actionCmd(t, cmd)())
	view := ansi.Strip(m.View().Content)
	if !m.snapshotReady || !strings.Contains(view, "My Profile") || m.snapshot.Version != "known" || !strings.Contains(view, "read temporarily failed") || strings.Contains(view, m.tr("profiles.unavailable")) || strings.Contains(view, "State unavailable") {
		t.Fatal("refresh failure discarded a successful snapshot", view)
	}
}
