package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
)

func assertAuxiliaryCentered(t *testing.T, lines []string, label string, width int) int {
	t.Helper()
	for row, line := range lines {
		plain := ansi.Strip(line)
		if !strings.Contains(plain, label) {
			continue
		}
		left := ansi.StringWidth(plain[:strings.Index(plain, label)])
		if want := (width - ansi.StringWidth(label)) / 2; left != want {
			t.Fatalf("%q starts at %d, want centered at %d", label, left, want)
		}
		return row
	}
	t.Fatalf("missing empty-state title %q:\n%s", label, ansi.Strip(strings.Join(lines, "\n")))
	return -1
}

func TestEmptyProfilesKeepImportControlsAboveCenteredHint(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}})
		m.page, m.width, m.height, m.locale = "profiles", 80, 24, i18n.New(language)
		width := dashboardGeometry(m.dashboardOptions()).Width
		body, targets := bodyText(m.profileBlock(width))
		lines := strings.Split(body, "\n")
		row := assertAuxiliaryCentered(t, lines, m.tr("empty.profiles.none"), width)
		if hasAction(targets, "profile.0") || !hasAction(targets, "profiles.url") || !hasAction(targets, "profiles.create") || row <= findAuxiliaryLine(lines, m.tr("profiles.create")) {
			t.Fatal("empty library should show import controls and a centered hint")
		}
		m.snapshotReady = false
		body, targets = bodyText(m.profileBlock(width))
		lines = strings.Split(body, "\n")
		if row := assertAuxiliaryCentered(t, lines, m.tr("profiles.unavailable"), width); row <= 0 || !hasAction(targets, "page.refresh") {
			t.Fatal("profile read failure lost centered explanation or retry")
		}
		if strings.Contains(ansi.Strip(body), m.tr("empty.profiles.none")) {
			t.Fatal("profile read failure was presented as an empty library")
		}
	}
}

func findAuxiliaryLine(lines []string, label string) int {
	for row, line := range lines {
		if strings.Contains(ansi.Strip(line), label) {
			return row
		}
	}
	return -1
}
