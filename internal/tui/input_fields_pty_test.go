package tui

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

// This opt-in fixture drives actual Model input views and Update methods. All
// backend operations use memory; the only writes are its explicit JSON report.
func TestInputFieldsPTYFixture(t *testing.T) {
	report := ptyReportPath(t, "INPUT_FIELDS")
	scenario := os.Getenv("LAZYCLASH_INPUT_FIELDS_PTY_SCENARIO")
	m, id, writes := inputFieldsScenario(t, scenario, os.Getenv("LAZYCLASH_INPUT_FIELDS_PTY_LANGUAGE"))
	fixture := inputFieldsPTY{model: m, scenario: scenario, fieldID: id, report: report, writes: writes}
	fixture.writeState()
	result, err := tea.NewProgram(fixture, tea.WithoutSignalHandler()).Run()
	testutil.NoError(t, err)
	final := result.(inputFieldsPTY)
	final.model.stopRuntime()
	final.model.rules.Stop()
	final.model.providers.Stop()
	final.writeState()
}

func inputFieldsScenario(t *testing.T, scenario, language string) (Model, string, *atomic.Int64) {
	t.Helper()
	writes := &atomic.Int64{}
	if strings.HasPrefix(scenario, "search-") {
		page := strings.TrimPrefix(scenario, "search-")
		var m Model
		var id string
		if page == "providers" {
			m, _ = ruleProvidersModel(t, 3)
			id = "providers.search"
			m, _ = update(m, key("/"))
		} else {
			m, id = searchFieldModel(t, page, 160, 45)
			m, _ = clickTarget(t, m, id)
		}
		m.locale = i18n.New(language)
		m.width, m.height = 160, 45
		m.layout()
		return m, id, writes
	}
	write := func(context.Context, string) error { writes.Add(1); return nil }
	backend := &fakeBackend{snapshot: app.Snapshot{Installed: true, ConfigReady: true, HasRun: true,
		Version: "v1.19.33", Profiles: []string{"input-fixture"}, ProfileDetails: profileFixtures("input-fixture"),
		Service: service.Status{State: "inactive"}, Capabilities: app.Capabilities{Scope: "user", Runtime: app.Capability{Supported: true}}},
		control: write, refresh: write, deleteProfile: write,
		add:           func(context.Context, string, string) error { writes.Add(1); return nil },
		createProfile: func(context.Context, app.ProfileDraft) error { writes.Add(1); return nil },
		save:          func(context.Context, download.Config) error { writes.Add(1); return nil },
		applySettings: func(context.Context, app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
			writes.Add(1)
			return app.RuntimeSettingsResult{}, nil
		}}
	m := ready(backend)
	m.locale = i18n.New(language)
	m.width, m.height, m.page, m.focus = 160, 45, "profiles", "profiles.url"
	id := ""
	switch scenario {
	case "profile-url":
		id = "profiles.url"
		m.profilesUI.Editing = true
		m.profilesUI.URL.Focus()
	case "generic-form", "masked-form":
		m.openForm()
		id = "import-input"
		if scenario == "masked-form" {
			// No current product network-password field exists. This explicit
			// harness checks EchoPassword through the real generic form view.
			m.input.EchoMode, m.input.EchoCharacter = textinput.EchoPassword, '•'
		}
	case "rename-form":
		read := m.openProfileSettings("input-fixture")
		m.acceptProfileSettings(read().(profileSettingsLoadedMsg))
		id = profileCreateFieldID(profileCreateName)
	case "create-name", "create-description", "create-source", "create-user-agent":
		m.openProfileCreate()
		field := map[string]int{"create-name": profileCreateName, "create-description": profileCreateDescription, "create-source": profileCreateSource, "create-user-agent": profileCreateUserAgent}[scenario]
		m.profileCreateSetField(field)
		id = profileCreateFieldID(field)
	case "ports-mixed", "ports-controller":
		m.page, m.focus = "settings", "runtime-settings"
		m.network = network.New()
		m.network.Open, m.network.Step = true, "edit"
		m.network.Current = app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}
		m.network.Mixed.SetValue("7897")
		m.network.Kind, id = "proxy", "ports.mixed"
		if scenario == "ports-controller" {
			m.network.Kind, id = "control", "ports.address"
		}
		m.networkEditor().InitAccess()
		m.network.Focus, m.network.Reveal = id, true
	case "wizard-local", "wizard-version", "wizard-prefix":
		m.openManagementWizard(true)
		id = "local"
		if scenario == "wizard-version" {
			m.wizard.LocalMode, m.wizard.Specific = false, true
			m.wizard.Local.Blur()
			m.wizard.Version.Focus()
			m.wizard.Focus, id = "version-input", "version-input"
		} else if scenario == "wizard-prefix" {
			m.openDownloads()
			m.downloads.Draft.Method = "accelerated"
			m.wizard.Local.Blur()
			m.downloads.Prefix.Focus()
			m.wizard.Focus, id = "prefix", "prefix"
		}
	case "inline-local", "inline-version":
		m.snapshot.Installed = false
		m.page, m.wizard.Inline, m.wizard.Open = "overview", true, false
		m.wizard.Step = core.Source
		m.wizard.LocalMode = scenario == "inline-local"
		m.wizard.Specific = !m.wizard.LocalMode
		id = "setup.local"
		m.wizard.Focus = "local"
		m.wizard.Local.Focus()
		if m.wizard.Specific {
			id, m.wizard.Focus = "setup.version-input", "version-input"
			m.wizard.Local.Blur()
			m.wizard.Version.Focus()
		}
		m.focus = id
	default:
		t.Fatalf("unknown input-fields PTY scenario %q", scenario)
	}
	m.layout()
	return m, id, writes
}

type inputFieldsPTY struct {
	model                     Model
	scenario, fieldID, report string
	writes                    *atomic.Int64
}

func (m inputFieldsPTY) Init() tea.Cmd  { return textinput.Blink }
func (m inputFieldsPTY) View() tea.View { return m.model.View() }
func (m inputFieldsPTY) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.model.Update(msg)
	m.model = next.(Model)
	m.writeState()
	return m, cmd
}

func (m *inputFieldsPTY) input() *textinput.Model {
	switch m.scenario {
	case "search-connections":
		return &m.model.connections.Search
	case "search-rules":
		return &m.model.rules.Search
	case "search-logs":
		input := m.model.logs.Input()
		return &input
	case "search-providers":
		input, _ := m.model.providers.Input()
		return &input
	case "profile-url":
		return &m.model.profilesUI.URL
	case "generic-form", "masked-form":
		return &m.model.input
	case "create-name", "rename-form":
		return &m.model.profileDialogs.fields.name
	case "create-description":
		return &m.model.profileDialogs.fields.description
	case "create-source":
		return &m.model.profileDialogs.fields.source
	case "create-user-agent":
		return &m.model.profileDialogs.fields.userAgent
	case "ports-mixed":
		return &m.model.network.Mixed
	case "ports-controller":
		return m.model.network.Field("ports.address")
	case "wizard-local", "inline-local":
		return &m.model.wizard.Local
	case "wizard-version", "inline-version":
		return &m.model.wizard.Version
	case "wizard-prefix":
		return &m.model.downloads.Prefix
	}
	panic("scenario has no input")
}

func (m inputFieldsPTY) writeState() {
	input := m.input()
	hash := sha256.Sum256([]byte(input.Value()))
	state := map[string]any{"scenario": m.scenario, "field_id": m.fieldID, "focus": m.model.focus, "hover": m.model.hover,
		"value_hash": hex.EncodeToString(hash[:]), "runes": len([]rune(input.Value())), "position": input.Position(),
		"focused": input.Focused(), "char_limit": input.CharLimit, "width": m.model.width, "height": m.model.height,
		"writes": m.writes.Load(), "targets": m.model.targets}
	clearID := searchClearID(m.fieldID)
	if m.fieldID == "providers.search" {
		clearID = "providers.clear"
	} else if clearID == "" {
		clearID = m.fieldID + ".clear"
	}
	state["clear_id"] = clearID
	if m.scenario == "search-rules" {
		state["matching"] = []bool{m.model.rules.CaseSensitive, m.model.rules.WholeWord, m.model.rules.Regex}
	}
	for _, target := range m.model.targets {
		if target.ID == m.fieldID {
			state["field"] = target
			break
		}
	}
	if cursor := m.model.View().Cursor; cursor != nil {
		state["cursor"] = map[string]int{"x": cursor.X, "y": cursor.Y, "shape": int(cursor.Shape)}
	}
	value, err := json.Marshal(state)
	if err == nil {
		err = os.WriteFile(m.report+".tmp", value, 0600)
	}
	if err == nil {
		err = os.Rename(m.report+".tmp", m.report)
	}
	if err != nil {
		panic(fmt.Sprintf("write input PTY state: %v", err))
	}
}
