package tui

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/panels/providers"
)

type ruleProvidersTestBackend struct {
	*fakeBackend
	providers []controller.RuleProvider
	read      func(context.Context) (app.RuleProviderSnapshot, error)
	update    func(context.Context, string) error
}

func (b *ruleProvidersTestBackend) RuleProviders(ctx context.Context) (app.RuleProviderSnapshot, error) {
	if b.read != nil {
		return b.read(ctx)
	}
	return app.RuleProviderSnapshot{State: "ready", Providers: append([]controller.RuleProvider(nil), b.providers...)}, ctx.Err()
}

func (b *ruleProvidersTestBackend) UpdateObservedRuleProvider(ctx context.Context, name string, _ app.ConfigSource) error {
	if b.update != nil {
		return b.update(ctx, name)
	}
	return ctx.Err()
}

func ruleProvidersModel(t *testing.T, count int) (Model, *ruleProvidersTestBackend) {
	t.Helper()
	backend := &ruleProvidersTestBackend{fakeBackend: &fakeBackend{}}
	for index := 0; index < count; index++ {
		vehicle := "HTTP"
		if index == count-1 {
			vehicle = "Inline"
		} else if index == 1 {
			vehicle = "File"
		}
		backend.providers = append(backend.providers, controller.RuleProvider{
			Name: fmt.Sprintf("provider-%02d-中文", index), Type: "Rule", VehicleType: vehicle,
			Behavior: "Domain", Format: "yaml", RuleCount: 100 + index,
			UpdatedAt: time.Date(2026, 11, 6, 8, 30, 0, 0, time.UTC),
		})
	}
	m := rulesModel(t, backend.fakeBackend)
	m.backend = backend
	// The shared realtime session already belongs to the application. These
	// tests execute only the finite provider commands, not background readers.
	m.syncRuntime()
	m.width, m.height, m.scroll = 160, 45, 0
	m.message = ""
	m.notification.Items = nil
	m.notification.source = m.notificationSource()
	request := m.openProviders(providers.Rules)
	if request == nil {
		t.Fatal("opening the rule provider panel did not read its sources")
	}
	m.updateProviders(request())
	if count > 0 {
		m.focus = "provider.row." + backend.providers[0].Name
	}
	m.layout()
	return m, backend
}

func providerMessages(command tea.Cmd) []tea.Msg {
	if command == nil {
		return nil
	}
	message := command()
	if batch, ok := message.(tea.BatchMsg); ok {
		var messages []tea.Msg
		for _, next := range batch {
			messages = append(messages, providerMessages(next)...)
		}
		return messages
	}
	return []tea.Msg{message}
}

func TestRulesProvidersQuitAndCancellationStopReadsAndUpdates(t *testing.T) {
	for _, trigger := range []struct {
		name string
		stop func(*Model)
	}{
		{"quit", func(m *Model) { *m, _ = update(*m, key("q")) }},
		{"double Ctrl+C", func(m *Model) { *m, _ = confirmCtrlCForTest(*m) }},
		{"cancel task", func(m *Model) { m.cancelTask(true) }},
		{"parent canceled", func(m *Model) { *m, _ = update(*m, parentCanceledMsg{}) }},
	} {
		t.Run(trigger.name, func(t *testing.T) {
			m, backend := ruleProvidersModel(t, 7)
			var contexts []context.Context
			backend.read = func(ctx context.Context) (app.RuleProviderSnapshot, error) {
				contexts = append(contexts, ctx)
				return app.RuleProviderSnapshot{State: "ready", Providers: backend.providers}, nil
			}
			backend.update = func(ctx context.Context, name string) error {
				contexts = append(contexts, ctx)
				return nil
			}
			readCmd, _ := m.handleKey(key("g"))
			read := readCmd()
			m.focus = "providers.all"
			updateCmd, _ := m.handleKey(special(tea.KeyEnter))
			updates := providerMessages(updateCmd)
			if len(contexts) != 4 {
				t.Fatal("fixture did not begin one read, three updates and queued work")
			}
			trigger.stop(&m)
			for _, ctx := range contexts {
				if ctx.Err() == nil {
					t.Fatal("exit path retained a provider request context")
				}
			}
			if m.updateProviders(read) != nil {
				t.Fatal("late provider read restarted polling after cancellation")
			}
			for _, message := range updates {
				if m.updateProviders(message) != nil {
					t.Fatal("late provider update scheduled work after cancellation")
				}
			}
		})
	}
}

func TestRulesProvidersPageOwnsSearchKeysAndExactUpdateActions(t *testing.T) {
	m, backend := ruleProvidersModel(t, 5)
	m.closeProviders()
	m.layout()
	var updated []string
	backend.update = func(ctx context.Context, name string) error {
		updated = append(updated, name)
		return ctx.Err()
	}
	var command tea.Cmd
	m, command = update(m, special(tea.KeyEnter))
	for _, result := range providerMessages(command) {
		if _, ok := result.(providers.ReadResult); ok {
			m, _ = update(m, result)
		}
	}
	if !m.providersOpen || !hasAction(m.targets, "providers.search") {
		t.Fatal("header entry did not load and render its provider view")
	}
	m, _ = update(m, key("/"))
	for _, value := range []string{"q", "1", "2", "3"} {
		m, _ = update(m, key(value))
	}
	if input, _ := m.providers.Input(); m.quitting || m.page != "rules" || input.Value() != "q123" {
		t.Fatal("provider search input leaked into global navigation or quit")
	}
	m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m, _ = update(m, paste("inline"), special(tea.KeyEnter))
	if _, editing := m.providers.Input(); editing || m.focus != "providers.search" {
		t.Fatal("hidden Inline source changed provider search focus")
	}
	m, command = update(m, key("u"))
	if command != nil || len(updated) != 0 {
		t.Fatal("Inline shortcut started an update")
	}
	m, _ = update(m, key("/"))
	m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m, _ = update(m, special(tea.KeyEnter))
	m.layout()
	file := backend.providers[1].Name
	m, command = clickTarget(t, m, "provider.update."+file)
	for _, result := range providerMessages(command) {
		if _, ok := result.(providers.UpdateResult); ok {
			m, command = update(m, result)
		}
	}
	if !reflect.DeepEqual(updated, []string{file}) || !strings.Contains(ansi.Strip(m.screen), m.tr("providers.success")) || !m.providersOpen {
		t.Fatalf("mouse update reached the wrong provider: %#v", updated)
	}
	for _, result := range providerMessages(command) {
		if _, ok := result.(providers.ReadResult); ok {
			m, _ = update(m, result)
		}
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.providersOpen || len(m.providers.Controls()) != 0 {
		t.Fatal("provider Back did not return to the current effective rules")
	}
}

func TestRulesProvidersReturningToNavigationReleasesSearchKeys(t *testing.T) {
	for _, navigate := range []struct {
		name string
		goTo func(*Model)
	}{
		{"current page", func(m *Model) { m.browsePage("rules") }},
		{"navigation", func(m *Model) { m.returnToNavigation() }},
	} {
		t.Run(navigate.name, func(t *testing.T) {
			m, _ := ruleProvidersModel(t, 5)
			m, _ = update(m, key("/"))
			navigate.goTo(&m)
			if input, editing := m.providers.Input(); editing || input.Focused() || m.focus != "nav.rules" {
				t.Fatal("navigation retained ownership in the provider search input")
			}
			m, _ = update(m, special(tea.KeyDown))
			if m.page != "logs" || m.focus != "nav.logs" {
				t.Fatal("provider search consumed a navigation arrow after losing focus")
			}
		})
	}
}

func TestRulesProvidersTabSelectionMatchesItsFocusedRow(t *testing.T) {
	m, backend := ruleProvidersModel(t, 5)
	var updated []string
	backend.update = func(ctx context.Context, name string) error {
		updated = append(updated, name)
		return ctx.Err()
	}
	m.focus = "provider.row." + backend.providers[3].Name
	m.handleKey(special(tea.KeyEnter))
	m.focus = "providers.search"
	m.layout()
	for range len(m.focusTargets()) {
		m.cycleFocus(1)
		if !strings.HasPrefix(m.focus, "provider.row.") {
			continue
		}
		_, command := update(m, key("u"))
		providerMessages(command)
		if !reflect.DeepEqual(updated, []string{strings.TrimPrefix(m.focus, "provider.row.")}) {
			t.Fatalf("update shortcut did not target the row reached by Tab: %#v", updated)
		}
		return
	}
	t.Fatal("Tab traversal never reached the provider list")
}

func TestRulesProvidersModalSearchEscapeThenClose(t *testing.T) {
	m, _ := ruleProvidersModel(t, 5)
	m.layout()
	m, _ = update(m, key("/"), key("q"))
	if input, _ := m.providers.Input(); !m.providersOpen || input.Value() != "q" {
		t.Fatal("search q closed the provider modal")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if input, editing := m.providers.Input(); !m.providersOpen || editing || input.Focused() {
		t.Fatal("first Escape should end provider search editing")
	}
	m, _ = update(m, key("q"))
	if m.providersOpen || m.quitting || m.focus != "rules.providers" {
		t.Fatal("normal q should close the modal without quitting the application")
	}
}
