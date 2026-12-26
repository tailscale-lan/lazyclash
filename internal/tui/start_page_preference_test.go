package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestSettingsStartPageMenu(t *testing.T) {
	const trigger = "settings.startPage"
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	m := ready(b)
	directionCleanup(t, &m)
	m.width, m.height, m.page, m.focus = 80, 24, "settings", "settings.language"
	m.locale = i18n.New(i18n.Chinese)
	m.layout()
	m, _ = update(m, special(tea.KeyTab))
	if m.focus != trigger || !strings.Contains(m.contextHelp(), m.tr("settings.chooseStartPage")) {
		t.Fatal("expected start page selector after the language selector")
	}
	m, _ = update(m, special(tea.KeyEnter))
	pages := prefs.StartPages()
	if !m.menu.IsOpen() || len(m.menu.Items()) != len(pages) {
		t.Fatalf("wrong number of start pages: %+v", m.menu.Items())
	}
	for i, page := range pages {
		want := widget.MenuItem{ID: page, Label: pageTitle(page, m.locale), Checked: page == prefs.StartPageOverview}
		if got := m.menu.Items()[i]; got != want {
			t.Fatalf("option %d = %+v, want %+v", i, got, want)
		}
	}
	id := m.id
	m, _ = update(m, special(tea.KeyDown), special(tea.KeyEscape), special(tea.KeyEnter))
	m, _ = update(m, special(tea.KeyEnter))
	if m.menu.IsOpen() || m.busy || m.id != id || m.focus != trigger {
		t.Fatal("cancelling and reselecting the default should leave the preference alone")
	}

	// A failed write leaves the saved selection checked so the user can retry.
	b.saveStartPage = func(context.Context, string) error { return errors.New("disk full") }
	for attempt := range 2 {
		m, _ = clickTarget(t, m, trigger)
		if !m.menu.Items()[0].Checked {
			t.Fatalf("default page no longer checked on attempt %d", attempt+1)
		}
		var cmd tea.Cmd
		m, cmd = update(m, menuMouse(m.menu, 1, tea.MouseLeft))
		if !m.busy || m.menu.IsOpen() || m.navigationOptions().settingsView().Select(trigger).Value != prefs.StartPageOverview {
			t.Fatal("start page changed before the save finished")
		}
		var result tea.Msg = cmd()
		for batch, ok := result.(tea.BatchMsg); ok; batch, ok = result.(tea.BatchMsg) {
			result = batch[0]()
		}
		m, _ = update(m, result)
		if attempt == 0 {
			if !strings.Contains(m.failure, "disk full") || m.busy {
				t.Fatal("failed start page save lost its error")
			}
			b.saveStartPage = nil
		}
	}
	m, _ = update(m, choiceSavedMsg{id: id, choice: startPageChoice, value: "rules"})
	m, _ = update(m, special(tea.KeyEnter))
	if m.page != "settings" || m.startPage != "proxies" || b.prefs.StartPage != m.startPage || !m.menu.Items()[1].Checked {
		t.Fatal("saved start page should be checked without navigating away")
	}
}
