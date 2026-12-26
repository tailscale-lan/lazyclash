package providers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
)

type ruleBackend struct {
	providers []controller.RuleProvider
	read      func(context.Context) (app.RuleProviderSnapshot, error)
	update    func(context.Context, string) error
}

func (b *ruleBackend) RuleProviders(ctx context.Context) (app.RuleProviderSnapshot, error) {
	if b.read != nil {
		return b.read(ctx)
	}
	return app.RuleProviderSnapshot{State: "ready", Providers: append([]controller.RuleProvider(nil), b.providers...)}, ctx.Err()
}

func (b *ruleBackend) UpdateObservedRuleProvider(ctx context.Context, name string, _ app.ConfigSource) error {
	if b.update != nil {
		return b.update(ctx, name)
	}
	return ctx.Err()
}

func rulesFrame(t *testing.T, count int) (*Frame, *ruleBackend) {
	t.Helper()
	backend := &ruleBackend{}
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
	model := New()
	m := &Frame{Model: &model, Context: t.Context(), Access: AccessFor(backend, Rules), Locale: i18n.New(i18n.English),
		Visible: true, Focus: "providers.search", Source: Source{Profile: "fixture", ListSource: corestatus.ListSource{Generation: "fixture", PID: 41}}}
	m.acceptRead(openRules(m)().(ReadResult))
	m.Focus = "provider.row." + m.selected
	t.Cleanup(m.Stop)
	return m, backend
}

func openRules(m *Frame) tea.Cmd {
	m.Open(Rules)
	m.Focus = "providers.search"
	return m.Sync()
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

func TestRulesProvidersReadCancelsAndRejectsStaleRequests(t *testing.T) {
	m, backend := rulesFrame(t, 4)
	m.Stop()
	var requests []context.Context
	backend.read = func(ctx context.Context) (app.RuleProviderSnapshot, error) {
		requests = append(requests, ctx)
		return app.RuleProviderSnapshot{State: "ready", Providers: backend.providers}, nil
	}
	first := m.Sync()
	if first == nil || !m.pending || m.Sync() != nil {
		t.Fatal("provider reader did not start exactly one request")
	}
	old := first().(ReadResult)
	second := m.reload()
	if requests[0].Err() == nil || second == nil {
		t.Fatal("explicit reload did not cancel its prior request")
	}
	m.acceptRead(old)
	if m.received || !m.pending {
		t.Fatal("old read result replaced the fresh request")
	}
	fresh := second().(ReadResult)
	if m.acceptRead(fresh) == nil || m.pending || !m.received || len(m.filtered()) != 3 {
		t.Fatal("fresh provider observation did not publish or schedule polling")
	}
	third := m.read()
	late := third().(ReadResult)
	m.Stop()
	generation := m.generation
	m.acceptRead(late)
	if m.active || m.pending || generation != m.generation {
		t.Fatal("response after leaving reactivated the provider reader")
	}
}

func TestRulesProvidersReopeningWaitsForCurrentCoreObservation(t *testing.T) {
	m, backend := rulesFrame(t, 3)
	oldName := backend.providers[0].Name
	m.search.SetValue("provider")
	m.Close()
	backend.providers = []controller.RuleProvider{{Name: "current-provider", VehicleType: "HTTP", Behavior: "Domain"}}
	command := openRules(m)
	if command == nil || m.received || len(m.filtered()) != 0 || m.batch(m.filtered()).enabled {
		t.Fatal("reopened panel exposed cached mutation targets before reading the current core")
	}
	if m.search.Value() != "provider" || m.selected != oldName {
		t.Fatal("reopening unexpectedly discarded the prior query or selection")
	}
	if m.activate("provider.update."+oldName) != nil {
		t.Fatal("cached source remained mutable before a current observation")
	}
	m.acceptRead(command().(ReadResult))
	if list := m.filtered(); len(list) != 1 || list[0].Name != "current-provider" || m.selected != "current-provider" {
		t.Fatal("fresh observation did not replace cached sources and reconcile selection")
	}
}

func TestProviderReloadDoesNotRestartOnKeyRepeat(t *testing.T) {
	for _, key := range []tea.KeyPressMsg{{Code: 'g', Text: "g"}, {Code: 'r', Mod: tea.ModCtrl}} {
		m, _ := rulesFrame(t, 3)
		read := m.Key(key)
		if read == nil {
			t.Fatalf("%s did not reload", key.String())
		}
		key.IsRepeat = true
		if m.Key(key) != nil {
			t.Fatalf("holding %s replaced the pending read", key.String())
		}
		m.acceptRead(read().(ReadResult))
		if m.pending || m.Key(key) != nil {
			t.Fatalf("holding %s reloaded again after the read finished", key.String())
		}
	}
}

func TestRulesProvidersReloadDiscardsPriorPollingTimer(t *testing.T) {
	m, _ := rulesFrame(t, 3)
	first := m.read()().(ReadResult)
	m.acceptRead(first)
	second := m.reload()().(ReadResult)
	m.acceptRead(second)
	m.Update(Poll{kind: first.kind, source: first.source, generation: first.generation, request: first.request})
	if m.pending {
		t.Fatal("a superseded read timer started another polling chain")
	}
	command := m.Update(Poll{kind: second.kind, source: second.source, generation: second.generation, request: second.request})
	if command == nil || !m.pending {
		t.Fatal("the current read timer did not continue polling")
	}
}

func TestRulesProvidersUpdateAllIsBoundedDeduplicatedAndReportsFailures(t *testing.T) {
	m, backend := rulesFrame(t, 8)
	calls := make(map[string]int)
	fail := backend.providers[1].Name
	backend.update = func(ctx context.Context, name string) error {
		calls[name]++
		if name == fail && calls[name] == 1 {
			return errors.New("fixture provider unavailable")
		}
		return ctx.Err()
	}
	command := m.activate("providers.all")
	if m.running() != 3 || len(m.queue) != 4 {
		t.Fatalf("bulk update did not reserve three slots: running=%d queued=%d", m.running(), len(m.queue))
	}
	if duplicate := m.activate("providers.all"); duplicate != nil || len(m.queue) != 4 {
		t.Fatal("duplicate Update All created more work")
	}
	messages := providerMessages(command)
	if len(messages) != 3 || len(calls) != 3 {
		t.Fatal("the initial batch exceeded its three-worker budget")
	}
	for len(messages) > 0 {
		message := messages[0]
		messages = messages[1:]
		if result, ok := message.(UpdateResult); ok {
			messages = append(messages, providerMessages(m.acceptUpdate(result))...)
		}
		if m.running() > 3 {
			t.Fatal("a completion overfilled the update worker budget")
		}
	}
	if len(calls) != 7 || calls[backend.providers[7].Name] != 0 || m.running() != 0 || len(m.queue) != 0 {
		t.Fatalf("updates omitted a source or included Inline: %#v", calls)
	}
	if m.updates[fail].state != "failed" || m.updates[backend.providers[0].Name].state != "success" {
		t.Fatal("individual failure erased another provider's success")
	}
	for _, result := range providerMessages(m.activate("provider.update." + fail)) {
		m.acceptUpdate(result.(UpdateResult))
	}
	if calls[fail] != 2 || m.updates[fail].state != "success" {
		t.Fatal("retry did not update exactly its failed source")
	}
}

func TestRulesProvidersDepartureCancelsQueueAndLateUpdates(t *testing.T) {
	m, backend := rulesFrame(t, 6)
	var contexts []context.Context
	backend.update = func(ctx context.Context, name string) error {
		contexts = append(contexts, ctx)
		return nil
	}
	results := providerMessages(m.activate("providers.all"))
	if len(contexts) != 3 {
		t.Fatal("fixture did not start a full batch")
	}
	m.Close()
	m.Visible = false
	for _, ctx := range contexts {
		if ctx.Err() == nil {
			t.Fatal("leaving provider view did not cancel a running update")
		}
	}
	for _, message := range results {
		if m.acceptUpdate(message.(UpdateResult)) != nil {
			t.Fatal("late update scheduled work after leaving")
		}
	}
	if m.running() != 0 || len(m.queue) != 0 || len(m.updates) != 0 {
		t.Fatal("departed view retained pending or successful update indicators")
	}
}

func TestRulesProvidersUnavailableDropsRowsAndQueuedUpdates(t *testing.T) {
	m, _ := rulesFrame(t, 6)
	m.activate("providers.all")
	backend := m.Access
	backend.read = func(context.Context) (snapshot, error) { return snapshot{State: "stopped"}, nil }
	m.Access = backend
	m.acceptRead(m.reload()().(ReadResult))
	if len(m.filtered()) != 0 || len(m.updates) != 0 || m.running() != 0 || len(m.queue) != 0 {
		t.Fatal("stopped core retained old provider data or queued mutations")
	}
	body := m.body(100, 13, m.filtered())
	plain := ansi.Strip(strings.Join(body.Lines, "\n"))
	if strings.Contains(plain, "provider-00") {
		t.Fatal("stopped core displayed stale provider names")
	}
}

func TestChangingSourceOrKindRejectsOldWork(t *testing.T) {
	for _, change := range []func(*Frame){
		func(m *Frame) { m.Source.Profile = "next-profile" },
		func(m *Frame) { m.Source.Generation = "next-generation" },
		func(m *Frame) { m.Source.PID++ },
		func(m *Frame) { m.Source.Started++ },
		func(m *Frame) { m.Source.Config.Installation = "other" },
		func(m *Frame) { m.Open(Proxies); m.Access = Access{} },
	} {
		m, backend := rulesFrame(t, 5)
		read := m.reload()().(ReadResult)
		names := []string{backend.providers[0].Name}
		updates := providerMessages(m.enqueue(names))
		if len(updates) != 1 {
			t.Fatal("fixture did not start one provider update")
		}
		change(m)
		if m.acceptRead(read) != nil || m.acceptUpdate(updates[0].(UpdateResult)) != nil {
			t.Fatal("old provider completion scheduled work in a new context")
		}
		if m.enqueue(names) != nil {
			t.Fatal("an old displayed row became a mutation target in a new context")
		}
		command := m.Sync()
		if m.source != m.Source || len(m.updates) != 0 || len(m.filtered()) != 0 || (command != nil) != m.Access.Available() {
			t.Fatal("new context did not replace the old observation")
		}
	}
}
