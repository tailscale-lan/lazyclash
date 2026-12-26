package tui

import (
	"errors"
	"testing"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/panels/downloads"
)

func TestInputClearMouseEditsWithoutSubmitting(t *testing.T) {
	for _, scenario := range []string{"profile-url", "generic-form", "create-name", "create-description", "create-source", "create-user-agent", "ports-mixed", "ports-controller", "wizard-local", "wizard-prefix", "inline-local", "inline-version"} {
		t.Run(scenario, func(t *testing.T) {
			m, id, writes := inputFieldsScenario(t, scenario, "en")
			input := inputForClearTest(&m, id)
			input.SetValue("中文-long-value")
			input.SetCursor(2) // Clear also removes the text after the cursor.
			form, step, job, generation := m.form, m.wizard.Step, m.job, m.id
			m.layout()
			clear := findTarget(t, m, id+".clear")
			m.mouse(tea.MouseClickMsg{X: clear.X + clear.W/2, Y: clear.Y, Button: tea.MouseLeft})
			if input.Value() != "" || !input.Focused() {
				t.Fatalf("clear value = %q, focused = %v", input.Value(), input.Focused())
			}
			if m.form != form || m.wizard.Step != step || m.job != job || m.id != generation || m.busy || writes.Load() != 0 {
				t.Fatal("clearing submitted, advanced a form, or started backend work")
			}
		})
	}
}

func TestInputClearTabAndEnter(t *testing.T) {
	for _, scenario := range []string{"profile-url", "ports-mixed", "wizard-local", "wizard-prefix", "inline-version"} {
		t.Run(scenario, func(t *testing.T) {
			m, id, writes := inputFieldsScenario(t, scenario, "en")
			inputForClearTest(&m, id).SetValue("draft")
			m.layout()
			findTarget(t, m, id+".clear")
			mod := tea.ModShift
			if scenario == "profile-url" || scenario == "inline-version" || scenario == "wizard-prefix" || scenario == "wizard-local" {
				mod = 0 // These controls follow their rendered row/column order.
			}
			m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: mod})
			focus := m.focus
			if m.network.Open {
				focus = m.network.Focus
			} else if m.wizard.Open || m.downloads.Open {
				focus = m.wizard.Focus
			}
			if focus != id+".clear" || inputForClearTest(&m, id).Value() != "draft" {
				t.Fatalf("Tab focus = %q, want clear control", focus)
			}
			m, _ = update(m, special(tea.KeyEnter))
			if inputForClearTest(&m, id).Value() != "" || !inputForClearTest(&m, id).Focused() || m.busy || writes.Load() != 0 {
				t.Fatal("Enter on clear did not return to an empty field without submission")
			}
		})
	}
}

func inputForClearTest(m *Model, id string) *textinput.Model {
	switch id {
	case "profiles.url":
		return &m.profilesUI.URL
	case "import-input":
		return &m.input
	case "profile-create.name":
		return &m.profileDialogs.fields.name
	case "profile-create.description":
		return &m.profileDialogs.fields.description
	case "profile-create.source":
		return &m.profileDialogs.fields.source
	case "profile-create.user-agent":
		return &m.profileDialogs.fields.userAgent
	case "ports.mixed":
		return &m.network.Mixed
	case "ports.address":
		return m.network.Field("ports.address")
	case "local", "setup.local":
		return &m.wizard.Local
	case "version-input", "setup.version-input":
		return &m.wizard.Version
	case "prefix":
		return &m.downloads.Prefix
	}
	panic("unknown input field " + id)
}

func TestInputClearInvalidatesErrorsCompletionAndPlans(t *testing.T) {
	t.Run("profile-url", func(t *testing.T) {
		m, id, _ := inputFieldsScenario(t, "profile-url", "en")
		m.profilesUI.URL.SetValue("invalid")
		m.profilesUI.URLError, m.profilesUI.URLErrorValue = "invalid address", "invalid"
		m.clearInputField(id + ".clear")
		if m.profilesUI.URLError != "" || m.profilesUI.URLErrorValue != "" || !m.profilesUI.Editing || m.focus != id {
			t.Fatal("clear retained URL validation or lost editing focus")
		}
	})
	t.Run("path", func(t *testing.T) {
		m, id, _ := inputFieldsScenario(t, "generic-form", "en")
		m.input.SetValue("/tmp/invalid")
		m.paths.Active, m.paths.Query, m.failure = true, "/tmp/invalid", "invalid file"
		generation := m.paths.Generation
		m.clearInputField(id + ".clear")
		if m.paths.Active || m.paths.Query != "" || m.paths.Generation <= generation || m.failure != "" {
			t.Fatal("clear retained completion or validation")
		}
	})
	t.Run("create", func(t *testing.T) {
		m, id, _ := inputFieldsScenario(t, "create-source", "en")
		m.profileDialogs.fields.name.SetValue("name")
		m.profileDialogs.fields.description.SetValue("description")
		m.profileDialogs.fields.source.SetValue("/tmp/profile")
		m.profileCreateSetField(profileCreateName)
		m.failure, m.paths.Active = "invalid source", true
		m.clearInputField(id + ".clear")
		if m.profileDialogs.fields.name.Value() != "name" || m.profileDialogs.fields.description.Value() != "description" || m.profileDialogs.fields.field != profileCreateSource || m.failure != "" || m.paths.Active {
			t.Fatal("clear altered another draft field or retained stale validation")
		}
	})
	t.Run("ports", func(t *testing.T) {
		m, id, _ := inputFieldsScenario(t, "ports-controller", "en")
		m.network.Plan = app.RuntimeSettingsPlan{Changed: true}
		m.network.Field(id).Err, m.network.Problem = errors.New("invalid port"), "invalid port"
		m.clearInputField(id + ".clear")
		if m.network.Plan.Changed || m.network.Problem != "" || m.network.Field(id).Err != nil || !m.network.Reveal || m.network.Mixed.Value() != "7897" {
			t.Fatal("clear retained reviewed ports or altered the other port")
		}
	})
	t.Run("install", func(t *testing.T) {
		m, id, _ := inputFieldsScenario(t, "wizard-version", "en")
		m.wizard.Version.SetValue("v1.2.3")
		m.wizard.Release = release.Info{Asset: "stale"}
		m.wizard.Plan = app.InstallPlan{BlockedReason: "stale"}
		m.wizard.InstallRequested, m.wizard.Problem = true, "invalid release"
		m.clearInputField(id + ".clear")
		if m.wizard.Release.Asset != "" || m.wizard.Plan.BlockedReason != "" || m.wizard.InstallRequested || m.wizard.Problem != "" {
			t.Fatal("clear retained release or install plan")
		}
	})
	t.Run("network", func(t *testing.T) {
		m, id, _ := inputFieldsScenario(t, "wizard-prefix", "en")
		m.downloads.Prefix.SetValue("https://example.invalid/")
		m.downloads.Draft.Prefix = m.downloads.Prefix.Value()
		m.downloads.Version.Status, m.downloads.File.Status = downloads.Passed, downloads.Passed
		m.wizard.Problem, m.downloads.Pending = "stale check", 2
		m.clearInputField(id + ".clear")
		if m.downloads.Draft.Prefix != "" || m.wizard.Problem != "" || m.downloads.Pending != 0 || m.downloads.Version.Status != downloads.NotTested || m.downloads.File.Status != downloads.NotTested {
			t.Fatal("clear retained network draft or check results")
		}
	})
}

func TestDeleteConfirmationIgnoresStaleInputClear(t *testing.T) {
	m, _, writes := inputFieldsScenario(t, "generic-form", "en")
	m.openProfileDelete("input-fixture")
	m.profileDeleteSetFocus("profile-delete.confirm")
	m.clearInputField("import-input.clear")
	if m.form != "profile-delete" || m.name != "input-fixture" || m.profileDialogs.deleteFocus != "profile-delete.confirm" || m.input.Focused() || m.input.Value() != "" || m.failure != "" || m.busy || writes.Load() != 0 {
		t.Fatal("stale input clear changed or activated the confirmation")
	}
}

func TestInputClearCannotEditBusyOrQuittingForms(t *testing.T) {
	for _, state := range []string{"busy", "quitting"} {
		for _, scenario := range []string{"profile-url", "generic-form", "create-source", "ports-mixed", "wizard-local", "wizard-prefix", "inline-version"} {
			t.Run(state+"/"+scenario, func(t *testing.T) {
				m, id, _ := inputFieldsScenario(t, scenario, "en")
				input := inputForClearTest(&m, id)
				input.SetValue("draft")
				m.busy, m.quitting = state == "busy", state == "quitting"
				handled, cmd := m.clearInputField(id + ".clear")
				if !handled || cmd != nil || input.Value() != "draft" {
					t.Fatal("clear changed an in-flight or quitting draft")
				}
			})
		}
	}
}
