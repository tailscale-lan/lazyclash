package tui

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func TestWizardRevealBeforeRemovalAndIgnoreRepeatedConfirmation(t *testing.T) {
	m, _ := coreRemovalDetails(t, i18n.English, service.System)
	directionCleanup(t, &m)
	m, _ = update(m, tea.WindowSizeMsg{Width: 24, Height: 11})
	m.wizard.Focus, m.wizard.Reveal = "remove-core", true
	m.layout()
	findTarget(t, m, "remove-core")
	m, _ = update(m, special(tea.KeyHome))
	if m.wizard.Focus != "remove-core" || hasAction(m.targets, "remove-core") {
		t.Fatal("fixture must scroll the focused action away")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.wizard.Step != core.Manage || !hasAction(m.targets, "remove-core") {
		t.Fatal("first Enter should only reveal the removal action")
	}
	m, _ = update(m, special(tea.KeyEnter), special(tea.KeyTab))
	findTarget(t, m, "confirm-removal")
	for _, code := range []rune{tea.KeyEnter, tea.KeySpace} {
		m, _ = update(m, tea.KeyPressMsg{Code: code, IsRepeat: true})
		if m.busy || m.wizard.Step != core.Remove || m.wizard.Focus != "confirm-removal" {
			t.Fatal("held key submitted or dismissed the removal confirmation")
		}
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 16, Height: 5})
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
	if m.busy || m.wizard.Step != core.Remove || m.wizard.Focus != "cancel" {
		t.Fatal("resizing restored permission to remove the core")
	}
}

func TestPortsRevealBeforeRemovingAnAccountDraft(t *testing.T) {
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	b.getProxyAuth = func(context.Context) (app.ProxyAuthSettings, error) {
		return app.ProxyAuthSettings{Usernames: []string{"one", "two", "three", "four"}}, nil
	}
	m := openProxyAuthFixture(t, b, 120, 38)
	directionCleanup(t, &m)
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
	id := network.AuthRowID("remove", 0)
	m.network.Focus, m.network.Reveal = id, true
	m.layout()
	findTarget(t, m, id)
	for range 3 {
		m, _ = update(m, special(tea.KeyPgDown))
	}
	if m.network.Focus != id || hasAction(m.targets, id) {
		t.Fatal("fixture must scroll the account action away")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if len(m.network.Access.Auth.Rows) != 4 || !hasAction(m.targets, id) {
		t.Fatal("first Enter should reveal the account without removing it")
	}
	m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
	if len(m.network.Access.Auth.Rows) != 4 {
		t.Fatal("a held key removed an account")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if len(m.network.Access.Auth.Rows) != 3 {
		t.Fatal("fresh Enter did not remove the visible account")
	}
}

func TestPortsResizeClearsPendingApply(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Service: service.Status{Active: true}}}
	m := reviewPorts(t, portsModel(t, b))
	directionCleanup(t, &m)
	m, _ = update(m, special(tea.KeyTab))
	if m.network.Focus != "ports.apply" {
		t.Fatal("fixture must focus apply")
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 16, Height: 5})
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
	if m.busy || m.network.Step != "review" || m.network.Focus != "ports.back" {
		t.Fatal("resizing lost the review or left Apply focused")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.busy || m.network.Step != "edit" {
		t.Fatal("Enter after resize should return to the draft")
	}
}
