package tui

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/panels/providers"
)

// This opt-in fixture renders explicit, isolated observations in the real Tea
// program. It never runs page commands or contacts a core. n selects the next
// fixture observation; q exits. Ordinary app interactions are tested elsewhere.
func TestEmptyStatesPTYFixture(t *testing.T) {
	report := ptyReportPath(t, "EMPTY")
	backend := &emptyStatesPTYBackend{rulesPTYBackend: newRulesPTYBackend(20)}
	fixture := emptyStatesPTYModel{backend: backend, language: os.Getenv("LAZYCLASH_EMPTY_PTY_LANGUAGE"), report: report, width: 80, height: 24}
	fixture.selectCase()
	if _, err := tea.NewProgram(fixture, tea.WithoutSignalHandler()).Run(); err != nil {
		t.Fatal(err)
	}
	calls := map[string]int64{"rules_reads": backend.queries.Load(), "service_changes": backend.controls.Load(), "modes": backend.modes.Load(), "selections": backend.selections.Load()}
	writePTYReport(t, report+".calls.json", calls)
}

type emptyStatesPTYBackend struct {
	*rulesPTYBackend
	providerSnapshot app.RuleProviderSnapshot
	providerError    error
}

func (b *emptyStatesPTYBackend) RuleProviders(ctx context.Context) (app.RuleProviderSnapshot, error) {
	return b.providerSnapshot, b.providerError
}
func (b *emptyStatesPTYBackend) UpdateObservedRuleProvider(ctx context.Context, _ string, _ app.ConfigSource) error {
	return ctx.Err()
}

type emptyStatesPTYCase struct{ page, state, title string }

func emptyStatesPTYCases() []emptyStatesPTYCase {
	var cases []emptyStatesPTYCase
	for _, data := range []struct{ page, empty, filtered, failed, waiting string }{
		{"rules", "rules.empty", "rules.no_matches", "empty.rules.failed", "rules.loading"},
		{"connections", "connections.empty", "connections.no_matches", "empty.read_failed", "connections.loading"},
		{"logs", "logs.waiting", "logs.no_matches", "logs.reconnecting", "logs.opening"},
		{"proxies", "proxies.no_groups", "proxies.search_no_match", "empty.proxies.failed", "empty.loading"},
	} {
		page := data.page
		cases = append(cases,
			emptyStatesPTYCase{page: page, state: "empty", title: data.empty},
			emptyStatesPTYCase{page: page, state: "filtered", title: data.filtered},
			emptyStatesPTYCase{page: page, state: "failed", title: data.failed},
			emptyStatesPTYCase{page: page, state: "waiting", title: data.waiting},
			emptyStatesPTYCase{page: page, state: "initial-failed", title: "empty.read_failed"},
			emptyStatesPTYCase{page: page, state: "uninstalled", title: "runtime.status.not_installed"},
			emptyStatesPTYCase{page: page, state: "stopped", title: "runtime.status.stopped"},
			emptyStatesPTYCase{page: page, state: "starting", title: "runtime.status.starting"},
			emptyStatesPTYCase{page: page, state: "stopping", title: "runtime.status.stopping"},
			emptyStatesPTYCase{page: page, state: "service-failed", title: "runtime.status.failed"},
			emptyStatesPTYCase{page: page, state: "unavailable", title: "empty.service_unavailable"},
			emptyStatesPTYCase{page: page, state: "unsupported", title: "runtime.management_unavailable"},
		)
	}
	cases = append(cases,
		emptyStatesPTYCase{page: "providers", state: "empty", title: "providers.none.rules"},
		emptyStatesPTYCase{page: "providers", state: "filtered", title: "providers.no_matches.rules"},
		emptyStatesPTYCase{page: "providers", state: "stopped", title: "providers.core_idle.rules"},
		emptyStatesPTYCase{page: "providers", state: "failed", title: "empty.providers.read_failed"},
		emptyStatesPTYCase{page: "profiles", state: "empty", title: "empty.profiles.none"},
		emptyStatesPTYCase{page: "profiles", state: "failed", title: "profiles.unavailable"})
	return cases
}

type emptyStatesPTYModel struct {
	model          Model
	backend        *emptyStatesPTYBackend
	language       string
	report         string
	index          int
	width, height  int
	fixtureFailure error
}

func (f emptyStatesPTYModel) Init() tea.Cmd  { return nil }
func (f emptyStatesPTYModel) View() tea.View { return f.model.View() }
func (f emptyStatesPTYModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		f.width, f.height = msg.Width, msg.Height
		f.selectCase()
	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return f, tea.Quit
		case "n":
			f.index = (f.index + 1) % len(emptyStatesPTYCases())
			f.selectCase()
		}
	}
	if f.fixtureFailure != nil {
		return f, tea.Quit
	}
	return f, nil
}

func (f *emptyStatesPTYModel) selectCase() {
	c := emptyStatesPTYCases()[f.index]
	m := newTestModel(context.Background(), f.backend, f.language)
	m.snapshot, m.snapshotReady, m.busy, m.job = f.backend.snapshot, true, false, ""
	m.message, m.failure, m.notification.Items = "", "", nil
	m.width, m.height, m.page, m.focus = f.width, f.height, c.page, "content"
	m.wizard = core.New()
	m.runtime.received, m.runtime.snapshot = true, liveRuntime()
	m.rules.Active, m.rules.Received = true, true
	m.rules.Snapshot = app.RuleSnapshot{State: "ready"}
	m.runtime.active = true
	m.logs.Connected(time.Now())
	if c.page == "proxies" && c.state == "empty" {
		m.snapshot.Groups = nil
	}
	if c.state == "filtered" {
		m.rules.Snapshot.Rules = []controller.Rule{{Index: 0, Type: "Domain", Payload: "fixture.example.invalid", Proxy: "DIRECT", Size: -1}}
		m.rules.Search.SetValue("missing")
		m.runtime.snapshot.Connections.Connections = []controller.Connection{fixtureConnection("fixture", "fixture.example.invalid", 1)}
		m.connections.Search.SetValue("missing")
		m.logs.Append(controller.LogEntry{Level: "info", Message: "fixture retained event"})
		setLogQuery(&m, "missing")
		m.snapshot.Groups = []controller.Group{{Name: "Fixture group", Type: "Selector", Now: "DIRECT", All: []string{"DIRECT"}}}
	}
	switch c.state {
	case "uninstalled", "stopped":
		m.snapshot.Installed = c.state == "stopped"
		m.snapshot.Service.State, m.snapshot.Service.Active = "inactive", false
		m.runtime.snapshot.State, m.runtime.snapshot.Connections = c.state, nil
		m.rules.Snapshot.State = c.state
	case "starting", "stopping", "service-failed":
		m.snapshot.Service.State = map[string]string{"starting": "activating", "stopping": "deactivating", "service-failed": "failed"}[c.state]
		m.snapshot.Service.Active = false
	case "unavailable":
		m.snapshot.Service.State, m.snapshot.ServiceError = "unknown", "Fixture service status unreadable"
	case "unsupported":
		m.snapshot.Service.State, m.snapshot.Service.Active = "unsupported", false
		m.snapshot.Capabilities.Runtime = app.Capability{Reason: "Fixture unsupported platform"}
	case "waiting":
		m.runtime.received, m.rules.Received = false, false
		m.logs.StopFeed()
		if c.page == "proxies" {
			m.snapshotReady, m.busy, m.job = false, true, "refresh"
		}
	}
	if c.state == "failed" {
		m.rules.Snapshot.State, m.rules.Err = "unavailable", errors.New("Fixture rule source unavailable")
		m.runtime.snapshot.Connections, m.runtime.snapshot.ConnectionsError = nil, "Fixture connection source unavailable"
		m.logs.StartReconnect(errors.New("Fixture log source unavailable"))
		m.snapshot.APIError = "Fixture proxy source unavailable"
	}
	if c.state == "initial-failed" {
		m.snapshotReady, m.busy, m.failure = false, false, "Fixture initial snapshot unavailable"
		m.runtime.received, m.rules.Received, m.runtime.active = false, false, false
	}
	if c.page == "providers" {
		m.page = "rules"
		m.providersOpen = true
		m.providers.Open(providers.Rules)
		f.backend.providerSnapshot, f.backend.providerError = app.RuleProviderSnapshot{State: "ready"}, nil
		switch c.state {
		case "filtered":
			f.backend.providerSnapshot.Providers = []controller.RuleProvider{{Name: "Fixture provider", Type: "Rule", VehicleType: "HTTP"}}
		case "stopped":
			f.backend.providerSnapshot.State = "stopped"
		case "failed":
			f.backend.providerError = errors.New("Fixture provider source unavailable")
		}
		m.updateProviders(m.providerFrame().Sync()())
		if c.state == "filtered" {
			m.layout()
			m.handleKey(key("/"))
			m.forwardTextInput(tea.PasteMsg{Content: "missing"})
			m.handleKey(special(tea.KeyEnter))
		}
	}
	if c.page == "profiles" && c.state == "failed" {
		m.snapshotReady = false
	}
	if c.page != "providers" {
		m.enterContent()
	}
	if c.page == "proxies" && c.state == "filtered" {
		m.focusProxySearch()
		m.proxies.Search.SetValue("missing")
		m.proxySearchKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	m.layout()
	c.title = m.tr(c.title)
	metadata := map[string]any{"index": f.index, "total": len(emptyStatesPTYCases()), "page": c.page, "state": c.state, "title": c.title, "width": f.width, "height": f.height, "targets": m.targets}
	data, err := json.Marshal(metadata)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(f.report), 0700)
	}
	if err == nil {
		err = os.WriteFile(f.report, data, 0600)
	}
	f.model, f.fixtureFailure = m, err
}
